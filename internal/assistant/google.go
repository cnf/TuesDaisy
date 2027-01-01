package assistant

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/google"
	"tuesdaisy/internal/store"
)

const decideTimeout = 40 * time.Second

// Writable is a calendar on some service.
type Writable interface {
	Refresh(ctx context.Context, now time.Time) error
	Events(from, to time.Time) []calendar.Event
	Event(id string, loc *time.Location) (calendar.Event, bool)
	Without(events []calendar.Event) []calendar.Event
	Problem(now, from, to time.Time) string
	Get(ctx context.Context, id string, loc *time.Location) (calendar.Entry, error)
	Write(ctx context.Context, r store.Remote) error
	Use(t http.RoundTripper)
}

// Outside is a calendar of the user's on some service.
type Outside struct {
	Name string
	Writable
	For string // what belongs in it, in the user's words; may be empty if ReadOnly
	// ReadOnly has it never written to, not even with a tap.
	ReadOnly bool
	// Direct has what the user asks for in the chat done without a tap, Smart
	// only if a second model agrees that they asked for exactly that.
	Direct, Smart bool
}

// ErrNotReached is returned when a change was not carried out in the calendar.
// The proposal stays open.
var ErrNotReached = errors.New("not done, try again")

// calendarRights tells the model about the user's own calendars.
func (a *Assistant) calendarRights() string {
	var written strings.Builder
	links := a.Connected()
	read := links.Calendars.Uses()
	for _, o := range links.Outside {
		rule := "Each change waits for their approval."
		switch {
		case o.ReadOnly && o.For != "":
			read[o.Name] = o.For
			continue
		case o.ReadOnly:
			continue
		case o.Direct:
			rule = "What they ask for is done at once; change nothing there unasked."
		case o.Smart:
			rule = "A change is done at once if a check finds that they asked for exactly that, else it waits for their approval. Change nothing there unasked."
		}
		fmt.Fprintf(&written, "- '%s': %q. %s\n", o.Name, o.For, rule)
	}
	out := "\nWhen the user asks for something in their calendar, that is 'shared'."
	if written.Len() > 0 {
		out = "\nThese calendars of the user's can be written to, each with what it is for in their words:\n" + written.String() +
			"When they want something in their calendar, pick one of these by what it is for, or 'shared' for information. If it is not clear which, ask. " +
			"Of an entry that repeats there only the date given is changed. Entries there cannot get a repeat or a reminder from you; their calendar app reminds them."
	}
	if len(read) > 0 {
		out += "\nWhat is in some of their calendars that you can only read, in their words:"
		for _, name := range slices.Sorted(maps.Keys(read)) {
			out += fmt.Sprintf("\n- '%s': %q", name, read[name])
		}
	}
	if links.Calendars == nil && len(links.Outside) == 0 {
		out += "\nYou cannot see the user's own calendars."
	}
	return out
}

func (a *Assistant) outside(name string) (Outside, bool) {
	all := a.Connected().Outside
	i := slices.IndexFunc(all, func(o Outside) bool { return o.Name == name })
	if i < 0 {
		return Outside{}, false
	}
	return all[i], true
}

// target finds the outside calendar that a tool call is about, if it is.
func (a *Assistant) target(name string, in input) (o Outside, there bool, err error) {
	if !strings.HasPrefix(name, "calendar_") {
		return o, false, nil
	}
	wanted, known := a.outside(in.Calendar)
	if !known && !slices.Contains([]string{"", "own", "shared"}, in.Calendar) {
		return o, false, fmt.Errorf("there is no calendar %q to write to", in.Calendar)
	}
	if name == "calendar_add" {
		return wanted, known, nil
	}
	all := a.Connected().Outside
	i := slices.IndexFunc(all, func(o Outside) bool { return strings.HasPrefix(in.ID, calendar.Prefix(o.Name)) })
	if i >= 0 {
		o, there = all[i], true
	}
	if in.Calendar != "" && (there != known || (there && o.Name != wanted.Name)) {
		return o, false, errors.New("an event cannot move to or from that calendar; add it there and cancel the other")
	}
	return o, there, nil
}

// alterOutside changes one of the user's calendars, or proposes to.
func (a *Assistant) alterOutside(ctx context.Context, t *turn, o Outside, name string, in input) (string, error) {
	if o.ReadOnly {
		return "", fmt.Errorf("the calendar '%s' is read-only; only the user can change it, in their calendar app", o.Name)
	}
	plan, err := a.planOutside(ctx, o, name, in)
	if err != nil {
		return "", err
	}
	// A web page or a check does not get to use the user's leave.
	if t.readWeb || (!o.Direct && (!o.Smart || !a.askedFor(ctx, t, plan, o))) {
		return a.propose(t, plan)
	}
	done, err := a.makeDirect(t, plan, "the calendar '"+o.Name+"'", func(id string) error {
		if err := a.writeOutside(id, *plan.change.Remote); err != nil {
			return err
		}
		a.reread(o.Name)
		return nil
	})
	if err != nil || name == "calendar_add" {
		return done, err
	}
	return a.withTimerHint(done, nil)
}

// makeDirect makes a change without asking. It is a proposal first, so that it is
// on record, and the user can try again if the place it is for is out of reach.
func (a *Assistant) makeDirect(t *turn, plan alteration, place string, write func(id string) error) (string, error) {
	// Nobody can tap on it meanwhile.
	a.deciding.Lock()
	defer a.deciding.Unlock()
	p, again, err := a.record(t, plan)
	if err != nil {
		return "", err
	}
	if again {
		return alreadyProposed(p.ID), nil
	}
	err = write(p.ID)
	if errors.Is(err, ErrNotReached) {
		log.Printf("%s: %v", place, err)
		t.proposed++
		return "not done, as " + place + " could not be reached. " + waits(p.ID), nil
	}
	if err != nil {
		return "", err
	}
	if err := a.Store.MarkDirect(p.ID, a.Now()); err != nil {
		return "", err
	}
	return "done in " + place, nil
}

// planOutside works out a change to one of the user's calendars.
func (a *Assistant) planOutside(ctx context.Context, o Outside, name string, in input) (alteration, error) {
	if in.Repeat != "" || in.RemindBefore != nil || in.Occurrence != "" {
		return alteration{}, errors.New("in that calendar repeat, remind_before and occurrence are not possible; each date there has an id of its own")
	}
	loc := a.Now().Location()
	if name == "calendar_add" {
		return outsideAdd(o.Name, in, loc)
	}
	old, err := o.Get(ctx, in.ID, loc)
	if err != nil {
		return alteration{}, err
	}
	r := &store.Remote{Calendar: o.Name, Op: "remove", ID: strings.TrimPrefix(in.ID, calendar.Prefix(o.Name)), ETag: old.ETag}
	once := ""
	if old.Series {
		once = " on that date only"
	}
	if name == "calendar_cancel" {
		return alteration{change: store.Change{Remote: r}, text: "Remove" + once + ": " + eventDetail(old.Event, loc)}, nil
	}
	e, err := edited(old.Event, in, loc)
	if err != nil {
		return alteration{}, err
	}
	e.Calendar = o.Name
	r.Op = "change"
	if !differs(r, old.Event, e) {
		return alteration{}, errors.New("it is like that already")
	}
	return alteration{change: store.Change{Remote: r}, text: changeText(once, old.Event, e, loc)}, nil
}

// differs puts in r what is different, and reports whether anything is. The rest
// stays out, as we may not have it word for word.
func differs(r *store.Remote, old, e store.Event) bool {
	if e.Title != old.Title {
		r.Title = &e.Title
	}
	if e.Location != old.Location {
		r.Location = &e.Location
	}
	if e.Tentative != old.Tentative {
		r.Tentative = &e.Tentative
	}
	if e.Start != old.Start || e.End != old.End {
		r.Start, r.End = e.Start, e.End
	}
	return r.Title != nil || r.Location != nil || r.Tentative != nil || r.Start != ""
}

func outsideAdd(name string, in input, loc *time.Location) (alteration, error) {
	e, err := checkEvent(store.Event{Title: in.Title, Location: in.Location, Start: in.Start, End: in.End, Tentative: in.Tentative != nil && *in.Tentative}, loc)
	if err != nil {
		return alteration{}, err
	}
	e.Calendar = name
	note := ""
	if e.End == e.Start && len(e.Start) != len(time.DateOnly) {
		// Google wants an end.
		start, err := time.Parse(time.RFC3339, e.Start)
		if err != nil {
			return alteration{}, err
		}
		e.End, note = start.In(loc).Add(time.Hour).Format(time.RFC3339), "\nNo end was given, so it gets an hour."
	}
	r := &store.Remote{Calendar: name, Op: "add", ID: store.NewID("d"), Title: &e.Title, Location: &e.Location, Start: e.Start, End: e.End, Tentative: &e.Tentative}
	return alteration{change: store.Change{Remote: r}, text: "Add: " + eventDetail(e, loc) + note}, nil
}

// writeOutside carries out a change in the calendar it is for. What became of the
// proposal is up to the caller, unless it is outdated.
func (a *Assistant) writeOutside(id string, r store.Remote) error {
	o, ok := a.outside(remoteName(r))
	if !ok {
		return fmt.Errorf("%w: the calendar %q is not set up", ErrNotReached, remoteName(r))
	}
	if o.ReadOnly {
		// It was proposed before the user changed that.
		return fmt.Errorf("%w: the calendar %q is read-only now", ErrNotReached, o.Name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), decideTimeout)
	defer cancel()
	switch err := o.Write(ctx, r); {
	case errors.Is(err, calendar.ErrChanged):
		return errors.Join(ErrOutdated, a.Store.Outdate(id, a.Now()))
	case err != nil:
		return fmt.Errorf("%w: %w", ErrNotReached, err)
	}
	return nil
}

func remoteName(r store.Remote) string {
	if r.Calendar == "" {
		return google.Name
	}
	return r.Calendar
}

// reread fetches a calendar after a change.
func (a *Assistant) reread(name string) {
	ctx, cancel := context.WithTimeout(context.Background(), decideTimeout)
	defer cancel()
	if o, ok := a.outside(name); ok {
		if err := o.Refresh(ctx, a.Now()); err != nil {
			log.Print(err)
		}
	}
}

// approveOutside carries out a change that the user has approved.
func (a *Assistant) approveOutside(id string, r store.Remote) error {
	if err := a.writeOutside(id, r); err != nil {
		return err
	}
	if _, err := a.Store.Approve(id, store.Change{}, a.Now()); err != nil {
		return err
	}
	a.reread(remoteName(r))
	return nil
}

// refreshOutside reads all of them. One that fails does not keep the others.
func (a *Assistant) refreshOutside(ctx context.Context) error {
	var failed []error
	for _, o := range a.Connected().Outside {
		failed = append(failed, o.Refresh(ctx, a.Now()))
	}
	return errors.Join(failed...)
}
