// Package google reads and writes Google calendars that are shared with a service
// account.
package google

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

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/store"
)

const (
	// Name is what a calendar is called that was set up without a name.
	Name = "google"

	daysBack, daysAhead = 31, 400 // what is kept in memory
	staleAfter          = 2 * time.Hour
	maxPages            = 20
	fields              = "id,etag,status,summary,location,start,end,recurringEventId,iCalUID,attendees(self),attendeesOmitted,eventType"
)

// ErrChanged is returned when an event is not as it was when the change was
// proposed.
var ErrChanged = errors.New("the event has changed since")

// Prefix marks the IDs of the events in the calendar of that name.
func Prefix(name string) string {
	if name == Name {
		return "g:"
	}
	return name + ":"
}

// Client is one calendar. A nil Client has none.
type Client struct {
	Name string // what it is called here
	API  string // address of the API
	id   string
	auth auth
	http http.Client

	mu       sync.Mutex
	items    []item // last good copy
	read     time.Time
	from, to time.Time
	removed  map[string]bool // UIDs of what was removed here
}

// New takes a name, the JSON key of a service account and the ID of a calendar.
// It returns nil if neither of the last two is set. No error repeats the key.
func New(name, key, calendarID string) (*Client, error) {
	if key == "" && calendarID == "" {
		return nil, nil
	}
	if key == "" || calendarID == "" {
		return nil, errors.New("both the key and the calendar ID are needed")
	}
	signer, err := parseKey(key)
	if err != nil {
		return nil, err
	}
	return &Client{Name: name, API: "https://www.googleapis.com/calendar/v3", id: calendarID, auth: signer, removed: map[string]bool{},
		http: http.Client{Timeout: timeout,
			// The access token goes to Google and nowhere else.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// Use has another transport carry the requests.
func (c *Client) Use(t http.RoundTripper) {
	if c != nil {
		c.http.Transport = t
	}
}

type moment struct {
	Date     string `json:"date"`
	DateTime string `json:"dateTime"`
}

// item is an event as the API has it, as far as it is used here.
type item struct {
	ID        string `json:"id"`
	ETag      string `json:"etag"`
	Status    string `json:"status"`
	Summary   string `json:"summary"`
	Location  string `json:"location"`
	Start     moment `json:"start"`
	End       moment `json:"end"`
	Series    string `json:"recurringEventId"`
	UID       string `json:"iCalUID"`
	Type      string `json:"eventType"`
	Attendees []struct {
		Self bool `json:"self"`
	} `json:"attendees"`
	Omitted bool `json:"attendeesOmitted"`
}

func (i item) event(name string, loc *time.Location) (calendar.Event, error) {
	e := calendar.Event{ID: Prefix(name) + i.ID, UID: i.UID, Calendar: name, Title: calendar.Plain(i.Summary), Location: calendar.Plain(i.Location),
		Tentative: i.Status == "tentative", AllDay: i.Start.Date != ""}
	layout, start, end := time.RFC3339, i.Start.DateTime, i.End.DateTime
	if e.AllDay {
		layout, start, end = time.DateOnly, i.Start.Date, i.End.Date
	}
	var err, err2 error
	e.Start, err = time.ParseInLocation(layout, start, loc)
	e.End, err2 = time.ParseInLocation(layout, end, loc)
	e.Start, e.End = e.Start.In(loc), e.End.In(loc)
	return e, errors.Join(err, err2)
}

// Refresh reads the calendar. If that fails the last good copy stays.
func (c *Client) Refresh(ctx context.Context, now time.Time) error {
	if c == nil {
		return nil
	}
	from, to := now.AddDate(0, 0, -daysBack), now.AddDate(0, 0, daysAhead)
	q := url.Values{"singleEvents": {"true"}, "maxResults": {"2500"}, "timeMin": {from.Format(time.RFC3339)}, "timeMax": {to.Format(time.RFC3339)},
		"fields": {"nextPageToken,items(" + fields + ")"}}
	var all []item
	for range maxPages {
		var page struct {
			Next  string `json:"nextPageToken"`
			Items []item `json:"items"`
		}
		if err := c.call(ctx, http.MethodGet, "", q, "", nil, &page); err != nil {
			return fmt.Errorf("calendar %s: %w", c.Name, err)
		}
		all = append(all, page.Items...)
		if page.Next == "" {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.items, c.read, c.from, c.to = all, now, from, to
			return nil
		}
		q.Set("pageToken", page.Next)
	}
	return fmt.Errorf("calendar %s: too many events", c.Name)
}

// Events returns what takes place within [from, to), in from's time zone.
func (c *Client) Events(from, to time.Time) (out []calendar.Event) {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, i := range c.items {
		if e, err := i.event(c.Name, from.Location()); err == nil && i.Status != "cancelled" && e.Overlaps(from, to) {
			out = append(out, e)
		}
	}
	return out
}

// Event finds one by its ID, with the prefix.
func (c *Client) Event(id string, loc *time.Location) (calendar.Event, bool) {
	if c == nil {
		return calendar.Event{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	i := slices.IndexFunc(c.items, func(i item) bool { return Prefix(c.Name)+i.ID == id && i.Status != "cancelled" })
	if i < 0 {
		return calendar.Event{}, false
	}
	e, err := c.items[i].event(c.Name, loc)
	return e, err == nil
}

// Without leaves out of a feed's events those that are also here. The feed may
// lag behind.
func (c *Client) Without(events []calendar.Event) []calendar.Event {
	if c == nil || len(events) == 0 {
		return events
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	here := map[string]bool{}
	for _, i := range c.items {
		here[i.UID] = true
	}
	return slices.DeleteFunc(events, func(e calendar.Event) bool {
		return e.UID != "" && (here[e.UID] || c.removed[e.UID]) && e.End.After(c.from) && e.Start.Before(c.to)
	})
}

// Problem says why the copy cannot be trusted for the time up to to, or "".
func (c *Client) Problem(now, from, to time.Time) string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	which := "The user's calendar '" + c.Name + "'"
	switch {
	case c.read.IsZero():
		return which + " could not be read, so do not assume they are free."
	case now.Sub(c.read) > staleAfter:
		return which + " was last read " + c.read.Local().Format("2006-01-02 15:04") + " and may be out of date."
	case from.Before(c.from) || to.After(c.to):
		return which + " is only known from " + c.from.Format(time.DateOnly) + " to " + c.to.Format(time.DateOnly) + "."
	}
	return ""
}

// Entry is an event as it is right now, ready to be changed.
type Entry struct {
	store.Event
	ETag   string
	Series bool // one date of a repeating event
}

// Get asks Google for an event, by its ID with the prefix. It refuses those that
// are not the user's alone.
func (c *Client) Get(ctx context.Context, id string, loc *time.Location) (Entry, error) {
	i, err := c.get(ctx, strings.TrimPrefix(id, Prefix(c.Name)))
	if err != nil {
		return Entry{}, err
	}
	if i.Status == "cancelled" {
		return Entry{}, errors.New("that event was removed")
	}
	if len(i.Attendees) > 0 || i.Omitted {
		return Entry{}, errors.New("that event has guests, so only the user can change it, in Google Calendar")
	}
	if i.Type != "" && i.Type != "default" {
		return Entry{}, fmt.Errorf("that is a %s entry, which only the user can change, in Google Calendar", i.Type)
	}
	e, err := i.event(c.Name, loc)
	if err != nil {
		return Entry{}, err
	}
	if e.Title == "" {
		e.Title = "(no title)"
	}
	out := Entry{ETag: i.ETag, Series: i.Series != "", Event: store.Event{UID: id, Calendar: c.Name, Title: e.Title, Location: e.Location, Tentative: e.Tentative}}
	if e.AllDay {
		out.Start, out.End = e.Start.Format(time.DateOnly), e.End.AddDate(0, 0, -1).Format(time.DateOnly)
	} else {
		out.Start, out.End = e.Start.Format(time.RFC3339), e.End.Format(time.RFC3339)
	}
	return out, nil
}

func (c *Client) get(ctx context.Context, id string) (i item, err error) {
	err = c.call(ctx, http.MethodGet, id, url.Values{"fields": {fields}}, "", nil, &i)
	return i, err
}

// Write carries out a change that the user has approved. Doing it again after it
// went through is harmless. It returns ErrChanged if the event is not as it was.
func (c *Client) Write(ctx context.Context, r store.Remote) error {
	// Google would tell guests by default.
	quiet := url.Values{"sendUpdates": {"none"}}
	switch r.Op {
	case "add":
		body, err := body(r)
		if err != nil {
			return err
		}
		body["id"] = r.ID
		err = c.call(ctx, http.MethodPost, "", quiet, "", body, nil)
		if status(err) == http.StatusConflict {
			return nil // an earlier try got through
		}
		return err
	case "change":
		return c.change(ctx, r, quiet)
	case "remove":
		return c.remove(ctx, r, quiet)
	}
	return fmt.Errorf("cannot %q an event", r.Op)
}

func (c *Client) change(ctx context.Context, r store.Remote, q url.Values) error {
	body, err := body(r)
	if err != nil {
		return err
	}
	err = c.call(ctx, http.MethodPatch, r.ID, q, r.ETag, body, nil)
	switch status(err) {
	case http.StatusNotFound, http.StatusGone:
		return ErrChanged
	case http.StatusPreconditionFailed:
		// An earlier try may have got through without us hearing of it.
		if now, err := c.get(ctx, r.ID); err != nil {
			return err
		} else if now.like(r) {
			return nil
		}
		return ErrChanged
	}
	return err
}

func (c *Client) remove(ctx context.Context, r store.Remote, q url.Values) error {
	// Read first, for the UID that feeds know it by.
	uid := ""
	if e, ok := c.Event(Prefix(c.Name)+r.ID, time.UTC); ok {
		uid = e.UID
	}
	err := c.call(ctx, http.MethodDelete, r.ID, q, r.ETag, nil, nil)
	switch status(err) {
	case http.StatusNotFound, http.StatusGone:
		err = nil // gone is what was asked for
	case http.StatusPreconditionFailed:
		return ErrChanged
	}
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	i := slices.IndexFunc(c.items, func(i item) bool { return i.ID == r.ID })
	// The other dates of a series share its UID.
	if uid != "" && i >= 0 && c.items[i].Series == "" {
		c.removed[uid] = true
	}
	return nil
}

// like reports whether an event is as a change wants it.
func (i item) like(r store.Remote) bool {
	want, err := body(r)
	if err != nil || i.Status == "cancelled" {
		return false
	}
	same := (r.Title == nil || *r.Title == i.Summary) && (r.Location == nil || *r.Location == i.Location) &&
		(r.Tentative == nil || want["status"] == i.Status)
	return same && (r.Start == "" || (sameMoment(want["start"], i.Start) && sameMoment(want["end"], i.End)))
}

func sameMoment(want any, got moment) bool {
	m, _ := want.(map[string]any)
	if date, ok := m["date"].(string); ok {
		return date == got.Date
	}
	text, _ := m["dateTime"].(string)
	a, err := time.Parse(time.RFC3339, text)
	b, err2 := time.Parse(time.RFC3339, got.DateTime)
	return err == nil && err2 == nil && a.Equal(b)
}

// body is a change in the API's terms.
func body(r store.Remote) (map[string]any, error) {
	out := map[string]any{}
	if r.Title != nil {
		out["summary"] = *r.Title
	}
	if r.Location != nil {
		out["location"] = *r.Location
	}
	if r.Tentative != nil {
		out["status"] = "confirmed"
		if *r.Tentative {
			out["status"] = "tentative"
		}
	}
	if r.Start == "" {
		return out, nil
	}
	if len(r.Start) != len(time.DateOnly) {
		out["start"], out["end"] = map[string]any{"dateTime": r.Start}, map[string]any{"dateTime": r.End}
	} else {
		last, err := time.Parse(time.DateOnly, r.End)
		if err != nil {
			return nil, err
		}
		out["start"], out["end"] = map[string]any{"date": r.Start}, map[string]any{"date": last.AddDate(0, 0, 1).Format(time.DateOnly)}
	}
	if r.Op == "change" {
		// An event that becomes all day, or no longer is, has to lose the other form.
		for _, key := range []string{"start", "end"} {
			m := out[key].(map[string]any)
			for _, form := range []string{"date", "dateTime"} {
				if _, ok := m[form]; !ok {
					m[form] = nil
				}
			}
		}
	}
	return out, nil
}
