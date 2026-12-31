// Package calendar reads iCalendar feeds and writes one.
package calendar

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-ical"
	"github.com/teambition/rrule-go"

	"tuesdaisy/internal/store"
)

const (
	maxFeed     = 20 << 20
	fetchLimit  = 30 * time.Second
	staleAfter  = 2 * time.Hour
	maxTitle    = 200
	dateValue   = "20060102"
	emptyOutput = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//assistant//EN\r\nX-WR-CALNAME:Assistant\r\nEND:VCALENDAR\r\n"
)

// Event is one occurrence. End is exclusive.
type Event struct {
	ID        string // empty for entries from a feed, which are read-only
	UID       string // as the calendar it comes from has it; not for our own
	Calendar  string // "own", "shared", "google", or "" for a feed
	Feed      string // name of the feed it is from, if that has one
	Title     string
	Location  string
	Start     time.Time
	End       time.Time
	AllDay    bool
	Tentative bool
	Repeat    string // rule it comes from; our own events only
	Remind    bool   // our own events only
	Lead      int    // minutes before the start
	Flight    Flight // empty unless a feed says it is one
	ReadOnly  bool   // in a calendar outside that we may not write to
}

// Overlaps reports whether the event falls partly within [from, to).
func (e Event) Overlaps(from, to time.Time) bool {
	return e.Start.Before(to) && (e.End.After(from) || !e.Start.Before(from))
}

// Sort orders events by start.
func Sort(events []Event) {
	slices.SortStableFunc(events, func(a, b Event) int { return a.Start.Compare(b.Start) })
}

// FromStored converts one of our own events.
func FromStored(s store.Event, loc *time.Location) (Event, error) {
	e := Event{ID: s.UID, Calendar: s.Calendar, Title: s.Title, Location: s.Location, Tentative: s.Tentative, Repeat: s.Repeat, Remind: s.Remind, Lead: s.Lead, AllDay: len(s.Start) == len(time.DateOnly)}
	layout := time.RFC3339
	if e.AllDay {
		layout = time.DateOnly
	}
	start, err := time.ParseInLocation(layout, s.Start, loc)
	if err != nil {
		return e, err
	}
	end, err := time.ParseInLocation(layout, s.End, loc)
	if err != nil {
		return e, err
	}
	if e.AllDay {
		end = end.AddDate(0, 0, 1)
	}
	e.Start, e.End = start.In(loc), end.In(loc)
	return e, nil
}

// Encode writes events as an iCalendar file that others can subscribe to.
func Encode(events []Event, now time.Time) ([]byte, error) {
	// The library refuses a calendar without events.
	if len(events) == 0 {
		return []byte(emptyOutput), nil
	}
	cal := ical.NewCalendar()
	cal.Props.SetText(ical.PropVersion, "2.0")
	cal.Props.SetText(ical.PropProductID, "-//assistant//EN")
	cal.Props.SetText("X-WR-CALNAME", "Assistant")
	for _, e := range events {
		out := ical.NewEvent()
		uid := e.ID
		if e.Repeat != "" {
			// Each occurrence is written out, so that no reader has to know our
			// time zone.
			uid += "-" + e.Start.Format(dateValue)
		}
		out.Props.SetText(ical.PropUID, uid+"@assistant")
		out.Props.SetDateTime(ical.PropDateTimeStamp, now.UTC())
		if e.AllDay {
			for name, t := range map[string]time.Time{ical.PropDateTimeStart: e.Start, ical.PropDateTimeEnd: e.End} {
				prop := ical.NewProp(name)
				prop.SetValueType(ical.ValueDate)
				prop.Value = t.Format(dateValue)
				out.Props.Set(prop)
			}
		} else {
			out.Props.SetDateTime(ical.PropDateTimeStart, e.Start.UTC())
			end := e.End
			if !end.After(e.Start) {
				// End not known; an hour keeps it visible in calendar apps.
				end = e.Start.Add(time.Hour)
			}
			out.Props.SetDateTime(ical.PropDateTimeEnd, end.UTC())
		}
		out.Props.SetText(ical.PropSummary, e.Title)
		if e.Location != "" {
			out.Props.SetText(ical.PropLocation, e.Location)
		}
		if e.Tentative {
			out.SetStatus(ical.EventTentative)
		}
		cal.Children = append(cal.Children, out.Component)
	}
	var buf bytes.Buffer
	err := ical.NewEncoder(&buf).Encode(cal)
	return buf.Bytes(), err
}

type feed struct {
	name string // may be empty
	nth  int    // in the list it came from, to call it by without a name
	use  string // what is in it, in the user's words; may be empty
	url  string
	http http.Client

	mu   sync.Mutex
	cal  *ical.Calendar // last good copy
	read time.Time
}

// copy is the last good one, and when it was read.
func (f *feed) copy() (*ical.Calendar, time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cal, f.read
}

func (f *feed) called() string { return cmp.Or(f.name, strconv.Itoa(f.nth)) }

// label is the name to put after "calendar", or nothing.
func (f *feed) label() string {
	if f.name == "" {
		return ""
	}
	return " " + f.name
}

// Feeds are the user's calendars, read through private links. The links are
// secrets and never appear in errors. A nil Feeds has none. The list never changes.
type Feeds struct{ feeds []*feed }

var named = regexp.MustCompile(`^([\p{L}\p{N}_-]+)=(.+)$`)

// NewFeeds takes links separated by commas or spaces, each as LINK or NAME=LINK.
// It returns nil for none.
func NewFeeds(links string) *Feeds {
	f := &Feeds{}
	for _, link := range strings.Fields(strings.ReplaceAll(links, ",", " ")) {
		name := ""
		if m := named.FindStringSubmatch(link); m != nil {
			name, link = m[1], m[2]
		}
		f.feeds = append(f.feeds, &feed{name: name, nth: len(f.feeds) + 1, url: overHTTPS(link)})
	}
	if len(f.feeds) == 0 {
		return nil
	}
	return f
}

func overHTTPS(link string) string {
	if rest, ok := strings.CutPrefix(link, "webcal://"); ok {
		return "https://" + rest
	}
	return link
}

// Add returns the feeds with one more, which has a name and may say what is in
// it. It works on a nil Feeds. No error repeats the link.
func (f *Feeds) Add(name, link, use string) (*Feeds, error) {
	link = overHTTPS(strings.TrimSpace(link))
	u, err := url.Parse(link)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return f, errors.New("that is not a link to a calendar")
	}
	var before []*feed
	if f != nil {
		before = f.feeds
	}
	for _, one := range before {
		if one.name == name || one.url == link {
			return f, errors.New("that name or link is there already")
		}
	}
	return &Feeds{append(slices.Clone(before), &feed{name: name, nth: len(before) + 1, use: use, url: link})}, nil
}

// Join puts lists together. They keep sharing the copies of their calendars.
func Join(lists ...*Feeds) *Feeds {
	var out Feeds
	for _, f := range lists {
		if f != nil {
			out.feeds = append(out.feeds, f.feeds...)
		}
	}
	if len(out.feeds) == 0 {
		return nil
	}
	return &out
}

// Drop returns the feeds without those of the given names, as Names has them.
func (f *Feeds) Drop(names ...string) *Feeds {
	if f == nil {
		return nil
	}
	return Join(&Feeds{slices.DeleteFunc(slices.Clone(f.feeds), func(one *feed) bool { return slices.Contains(names, one.called()) })})
}

// Link is where a feed is read. The address is a secret.
type Link struct{ Name, URL string }

// Links returns them, by the names that Names has.
func (f *Feeds) Links() (out []Link) {
	if f != nil {
		for _, one := range f.feeds {
			out = append(out, Link{one.called(), one.url})
		}
	}
	return out
}

// SameLink reports whether two links lead to the same calendar.
func SameLink(a, b string) bool {
	return overHTTPS(strings.TrimSpace(a)) == overHTTPS(strings.TrimSpace(b))
}

// Uses returns what is in each feed that says so, by its name.
func (f *Feeds) Uses() map[string]string {
	out := map[string]string{}
	if f != nil {
		for _, one := range f.feeds {
			if one.use != "" {
				out[one.name] = one.use
			}
		}
	}
	return out
}

// Names returns what each feed is called: its name, or its place in the list.
func (f *Feeds) Names() (out []string) {
	if f == nil {
		return nil
	}
	for _, one := range f.feeds {
		out = append(out, one.called())
	}
	return out
}

// Use has another transport carry the requests of each feed, by its name.
func (f *Feeds) Use(via func(name string) http.RoundTripper) {
	for i, name := range f.Names() {
		f.feeds[i].http.Transport = via(name)
	}
}

// Refresh reads every feed. A feed that fails keeps its last good copy.
func (f *Feeds) Refresh(ctx context.Context, now time.Time) error {
	if f == nil {
		return nil
	}
	var failed []error
	for _, one := range f.feeds {
		cal, err := fetch(ctx, &one.http, one.url)
		if err != nil {
			failed = append(failed, fmt.Errorf("calendar %s: %w", one.called(), err))
			continue
		}
		one.mu.Lock()
		one.cal, one.read = cal, now
		one.mu.Unlock()
	}
	return errors.Join(failed...)
}

func fetch(ctx context.Context, client *http.Client, link string) (cal *ical.Calendar, err error) {
	ctx, cancel := context.WithTimeout(ctx, fetchLimit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, errors.New("not a valid link")
	}
	res, err := client.Do(req)
	if err != nil {
		// A url.Error repeats the link.
		var withURL *url.Error
		if errors.As(err, &withURL) {
			err = withURL.Err
		}
		return nil, err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("server answered %s", res.Status)
	}
	return ical.NewDecoder(io.LimitReader(res.Body, maxFeed)).Decode()
}

// Problem says why the feeds cannot be trusted right now, or "".
func (f *Feeds) Problem(now time.Time) string {
	if f == nil {
		return ""
	}
	for _, one := range f.feeds {
		cal, read := one.copy()
		if cal == nil {
			return "The user's calendar" + one.label() + " could not be read, so do not assume they are free."
		}
		if now.Sub(read) > staleAfter {
			return "The user's calendar" + one.label() + " was last read " + read.Local().Format("2006-01-02 15:04") + " and may be out of date."
		}
	}
	return ""
}

// Events returns the occurrences within [from, to), in from's time zone.
func (f *Feeds) Events(from, to time.Time) []Event {
	if f == nil {
		return nil
	}
	var out []Event
	for _, one := range f.feeds {
		if cal, _ := one.copy(); cal != nil {
			for _, e := range Expand(cal, from, to) {
				e.Feed = one.name
				out = append(out, e)
			}
		}
	}
	Sort(out)
	return out
}

// parseTime reads a date or time property. Unknown zone names count as local.
func parseTime(prop ical.Prop, value string, loc *time.Location) (time.Time, error) {
	prop.Value = value
	if zone := prop.Params.Get(ical.PropTimezoneID); zone != "" {
		if _, err := time.LoadLocation(zone); err != nil {
			params := ical.Params{}
			for name, v := range prop.Params {
				if name != ical.PropTimezoneID {
					params[name] = v
				}
			}
			prop.Params = params
		}
	}
	return prop.DateTime(loc)
}

// plain keeps text from outside to one short line that cannot pose as markup.
func plain(event ical.Event, name string) string {
	text, err := event.Props.Text(name)
	if err != nil {
		return ""
	}
	return Plain(text)
}

// Plain does that for any text.
func Plain(text string) string {
	text = strings.Join(strings.Fields(strings.NewReplacer("<", "(", ">", ")").Replace(text)), " ")
	if runes := []rune(text); len(runes) > maxTitle {
		text = string(runes[:maxTitle])
	}
	return text
}

// Expand lists the occurrences in a feed within [from, to).
func Expand(cal *ical.Calendar, from, to time.Time) []Event {
	loc := from.Location()
	// Occurrences that were moved or edited are listed separately.
	replaced := map[string]bool{}
	key := func(uid string, t time.Time) string { return fmt.Sprintf("%s@%d", uid, t.Unix()) }
	events := cal.Events()
	for _, event := range events {
		if prop := event.Props.Get(ical.PropRecurrenceID); prop != nil {
			if t, err := parseTime(*prop, prop.Value, loc); err == nil {
				replaced[key(plain(event, ical.PropUID), t)] = true
			}
		}
	}
	var out []Event
	for _, event := range events {
		startProp := event.Props.Get(ical.PropDateTimeStart)
		if startProp == nil {
			continue
		}
		if status, err := event.Status(); err == nil && status == ical.EventCancelled {
			continue
		}
		start, err := parseTime(*startProp, startProp.Value, loc)
		if err != nil {
			continue
		}
		e := Event{
			UID: plain(event, ical.PropUID), Title: plain(event, ical.PropSummary), Location: plain(event, ical.PropLocation),
			AllDay: len(startProp.Value) == len(dateValue), Flight: flightOf(event),
		}
		status, _ := event.Status()
		e.Tentative = status == ical.EventTentative

		var length time.Duration
		if prop := event.Props.Get(ical.PropDateTimeEnd); prop != nil {
			if end, err := parseTime(*prop, prop.Value, loc); err == nil {
				length = end.Sub(start)
			}
		} else if prop := event.Props.Get(ical.PropDuration); prop != nil {
			length, _ = prop.Duration()
		}
		// Whole days are counted as dates, as a day can last 23 or 25 hours.
		days := max(1, int((length+12*time.Hour)/(24*time.Hour)))
		add := func(at time.Time) {
			one := e
			one.Start, one.End = at.In(loc), at.Add(max(length, 0)).In(loc)
			if one.AllDay {
				one.End = one.Start.AddDate(0, 0, days)
			}
			if one.Overlaps(from, to) {
				out = append(out, one)
			}
		}

		rule, err := event.Props.RecurrenceRule()
		if err != nil || rule == nil || event.Props.Get(ical.PropRecurrenceID) != nil || rule.Freq > rrule.HOURLY {
			add(start)
			continue
		}
		rule.Dtstart = start
		repeat, err := rrule.NewRRule(*rule)
		if err != nil {
			add(start)
			continue
		}
		skip := map[int64]bool{}
		for _, prop := range event.Props[ical.PropExceptionDates] {
			for value := range strings.SplitSeq(prop.Value, ",") {
				if t, err := parseTime(prop, value, loc); err == nil {
					skip[t.Unix()] = true
				}
			}
		}
		uid := plain(event, ical.PropUID)
		for _, at := range repeat.Between(from.Add(-max(length, 0)-48*time.Hour), to, true) {
			if !skip[at.Unix()] && !replaced[key(uid, at)] {
				add(at)
			}
		}
	}
	return out
}
