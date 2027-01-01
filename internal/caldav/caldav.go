// Package caldav reads and writes one calendar on a CalDAV server, such as
// iCloud.
package caldav

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-ical"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/store"
)

const occurrence = "20060102T150405Z" // what tells the dates of a series apart

// Client is one calendar.
type Client struct {
	ReadOnly bool // nothing will be written, so the account need not be allowed to

	name, title    string // what it is called here, and there
	user, password string
	root           *url.URL
	http           http.Client

	mu      sync.Mutex
	home    *url.URL // the calendar itself, once found
	items   []object // last good copy
	unread  int      // entries that made no sense
	seen    calendar.Copy
	removed map[string]bool // UIDs of what was removed here
}

// object is what the server keeps as one: an event, or a series.
type object struct {
	id  string // its name there, escaped
	cal *ical.Calendar
}

// New takes the name for here, the address of the server, how to sign in, and
// what the calendar is called there.
func New(name, address, user, password, title string) (*Client, error) {
	root, err := url.Parse(address)
	if err != nil || root.Host == "" || root.User != nil {
		return nil, errors.New("url must be the address of the server, without a name or password in it")
	}
	if root.Scheme != "https" && (root.Scheme != "http" || !loopback(root)) {
		return nil, errors.New("url must start with https://, or the password could be read on the way")
	}
	return &Client{name: name, title: strings.TrimSpace(title), user: user, password: password, root: root, removed: map[string]bool{},
		http: http.Client{Timeout: timeout,
			// Redirects are looked at first, as the password goes along.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// Use has another transport carry the requests.
func (c *Client) Use(t http.RoundTripper) { c.http.Transport = t }

// Unread is how many entries made no sense, when all the others were read.
type Unread int

func (u Unread) Error() string { return fmt.Sprintf("%d entries could not be read", int(u)) }

// Refresh reads the calendar. If that fails the last good copy stays.
func (c *Client) Refresh(ctx context.Context, now time.Time) error {
	span := calendar.NewCopy(now)
	items, unread, err := c.read(ctx, span)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.home = nil // it may have moved
		return fmt.Errorf("calendar %s: %w", c.name, err)
	}
	c.items, c.unread, c.seen = items, unread, span
	if unread > 0 {
		return fmt.Errorf("calendar %s: %w", c.name, Unread(unread))
	}
	return nil
}

func (c *Client) read(ctx context.Context, span calendar.Copy) (out []object, unread int, err error) {
	home, err := c.find(ctx)
	if err != nil {
		return nil, 0, err
	}
	query := fmt.Sprintf(askEvents, span.From.UTC().Format(occurrence), span.To.UTC().Format(occurrence))
	found, at, err := c.ask(ctx, "REPORT", home, "1", query)
	if err != nil {
		return nil, 0, err
	}
	for _, r := range found {
		id, ok := idOf(home, at, r.Href)
		if !ok {
			continue // the calendar itself
		}
		cal, err := ical.NewDecoder(strings.NewReader(r.found().Data)).Decode()
		if err != nil {
			unread++
			continue
		}
		out = append(out, object{id, cal})
	}
	return out, unread, nil
}

// idOf is the escaped name of something directly in the calendar.
func idOf(home, at *url.URL, href string) (string, bool) {
	u, err := at.Parse(strings.TrimSpace(href))
	if err != nil {
		return "", false
	}
	path := u.EscapedPath()
	i := strings.LastIndex(path, "/") + 1
	dir, err := url.PathUnescape(path[:i])
	name, err2 := url.PathUnescape(path[i:])
	id := url.PathEscape(name)
	return id, err == nil && err2 == nil && dir == home.Path && validID(id)
}

func validID(id string) bool {
	name, err := url.PathUnescape(id)
	return err == nil && id != "" && id != "." && id != ".." && url.PathEscape(name) == id
}

// repeats reports whether an object is a series, or part of one.
func repeats(cal *ical.Calendar) bool {
	events := cal.Events()
	return len(events) > 1 || slices.ContainsFunc(events, func(e ical.Event) bool {
		return e.Props.Get(ical.PropRecurrenceRule) != nil || e.Props.Get(ical.PropRecurrenceDates) != nil || e.Props.Get(ical.PropRecurrenceID) != nil
	})
}

func (c *Client) events(o object, from, to time.Time) []calendar.Event {
	out := calendar.Expand(o.cal, from, to)
	series := repeats(o.cal)
	for i := range out {
		out[i].ID, out[i].Calendar = calendar.Prefix(c.name)+o.id, c.name
		if series {
			at := out[i].Start.UTC()
			if out[i].AllDay {
				// The date counts, whatever the time zone.
				y, m, d := out[i].Start.Date()
				at = time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
			}
			out[i].ID += "#" + at.Format(occurrence)
		}
	}
	return out
}

// Events returns what takes place within [from, to), in from's time zone.
func (c *Client) Events(from, to time.Time) (out []calendar.Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, o := range c.items {
		out = append(out, c.events(o, from, to)...)
	}
	return out
}

// Event finds one by its ID, with the prefix.
func (c *Client) Event(id string, loc *time.Location) (calendar.Event, bool) {
	name, date, series := strings.Cut(strings.TrimPrefix(id, calendar.Prefix(c.name)), "#")
	from, to := always(loc)
	if series {
		at, err := time.Parse(occurrence, date)
		if err != nil {
			return calendar.Event{}, false
		}
		from, to = at.In(loc).AddDate(0, 0, -2), at.In(loc).AddDate(0, 0, 2)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, o := range c.items {
		if o.id != name {
			continue
		}
		for _, e := range c.events(o, from, to) {
			if e.ID == id {
				return e, true
			}
		}
	}
	return calendar.Event{}, false
}

// always is a span that holds any single event.
func always(loc *time.Location) (from, to time.Time) {
	return time.Date(1, 1, 1, 0, 0, 0, 0, loc), time.Date(9999, 1, 1, 0, 0, 0, 0, loc)
}

// Without leaves out of a feed's events those that are also here. The feed may
// lag behind.
func (c *Client) Without(events []calendar.Event) []calendar.Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	here := map[string]bool{}
	for uid := range c.removed {
		here[uid] = true
	}
	for _, o := range c.items {
		here[uidOf(o.cal)] = true
	}
	return c.seen.Without(events, here)
}

func uidOf(cal *ical.Calendar) string {
	for _, e := range cal.Events() {
		if text, err := e.Props.Text(ical.PropUID); err == nil {
			return calendar.Plain(text)
		}
	}
	return ""
}

// Problem says why the copy cannot be trusted for the time up to to, or "".
func (c *Client) Problem(now, from, to time.Time) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if problem := c.seen.Problem(c.name, now, from, to); problem != "" {
		return problem
	}
	if c.unread > 0 {
		return fmt.Sprintf("%d entries in the user's calendar '%s' could not be read, so it may show too little.", c.unread, c.name)
	}
	return ""
}

// Get asks the server for an event, by its ID with the prefix. It refuses those
// that repeat or are not the user's alone.
func (c *Client) Get(ctx context.Context, id string, loc *time.Location) (calendar.Entry, error) {
	name, _, series := strings.Cut(strings.TrimPrefix(id, calendar.Prefix(c.name)), "#")
	if series {
		return calendar.Entry{}, errRepeats
	}
	cal, etag, err := c.get(ctx, name)
	if gone(err) {
		return calendar.Entry{}, errors.New("no such event there")
	}
	if err != nil {
		return calendar.Entry{}, err
	}
	if _, err := single(cal); err != nil {
		return calendar.Entry{}, err
	}
	e, ok := whole(cal, loc)
	switch {
	case !ok:
		return calendar.Entry{}, errors.New("that event was cancelled, or makes no sense")
	case etag == "":
		return calendar.Entry{}, errors.New("the server does not tell versions apart, so changing it is not safe")
	case e.Title == "":
		e.Title = "(no title)"
	}
	out := calendar.Entry{ETag: etag, Event: store.Event{UID: id, Calendar: c.name, Title: e.Title, Location: e.Location, Tentative: e.Tentative}}
	out.Start, out.End = stored(e)
	return out, nil
}

// stored gives the start and end in the form of a store.Event.
func stored(e calendar.Event) (start, end string) {
	if e.AllDay {
		return e.Start.Format(time.DateOnly), e.End.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	return e.Start.Format(time.RFC3339), e.End.Format(time.RFC3339)
}

// whole is the event in an object that does not repeat.
func whole(cal *ical.Calendar, loc *time.Location) (calendar.Event, bool) {
	from, to := always(loc)
	found := calendar.Expand(cal, from, to)
	if len(found) != 1 {
		return calendar.Event{}, false
	}
	return found[0], true
}

// Write carries out a change. Doing it again after it went through is harmless.
// It returns calendar.ErrChanged if the event is not as it was.
func (c *Client) Write(ctx context.Context, r store.Remote) error {
	switch r.Op {
	case "add":
		return c.add(ctx, r)
	case "change":
		return c.change(ctx, r)
	case "remove":
		return c.remove(ctx, r)
	}
	return fmt.Errorf("cannot %q an event", r.Op)
}

func (c *Client) add(ctx context.Context, r store.Remote) error {
	cal, err := fresh(r)
	if err != nil {
		return err
	}
	id := r.ID + ".ics"
	err = c.put(ctx, id, cal, "If-None-Match", "*")
	if status(err) == http.StatusPreconditionFailed {
		// It is there if an earlier try got through.
		_, _, err = c.get(ctx, id)
	}
	return err
}

func (c *Client) change(ctx context.Context, r store.Remote) error {
	cal, etag, err := c.get(ctx, r.ID)
	if gone(err) {
		return calendar.ErrChanged
	}
	if err != nil {
		return err
	}
	if etag != r.ETag {
		if like(cal, r) {
			return nil // an earlier try got through
		}
		return calendar.ErrChanged
	}
	event, err := single(cal)
	if err != nil {
		return err
	}
	if err := apply(event, r); err != nil {
		return err
	}
	err = c.put(ctx, r.ID, cal, "If-Match", etag)
	if gone(err) || status(err) == http.StatusPreconditionFailed {
		return calendar.ErrChanged
	}
	return err
}

func (c *Client) remove(ctx context.Context, r store.Remote) error {
	to, err := c.place(ctx, r.ID)
	if err != nil {
		return err
	}
	_, err = c.do(ctx, http.MethodDelete, to, map[string]string{"If-Match": r.ETag}, nil)
	if status(err) == http.StatusPreconditionFailed {
		return calendar.ErrChanged
	}
	if err != nil && !gone(err) { // gone is what was asked for
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, o := range c.items {
		if uid := uidOf(o.cal); o.id == r.ID && uid != "" {
			c.removed[uid] = true
		}
	}
	return nil
}

// ICloud reports whether the calendar is one of Apple's.
func (c *Client) ICloud() bool {
	host := c.root.Hostname()
	return host == "icloud.com" || strings.HasSuffix(host, ".icloud.com")
}
