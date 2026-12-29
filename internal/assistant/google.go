package assistant

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"tuesdaisy/internal/google"
	"tuesdaisy/internal/store"
)

const decideTimeout = 40 * time.Second

// ErrNotReached is returned when Google did not carry out an approved change.
// The proposal stays open.
var ErrNotReached = errors.New("not done, try again")

// calendarRights tells the model about the user's own calendars.
func (a *Assistant) calendarRights() string {
	if a.Google != nil {
		return "\nOne of the user's own calendars, 'google', can be written to, and each change waits for their approval. It holds their actual appointments: use it when they ask for one in their calendar, and 'shared' for information. If it is not clear which of the two something is, ask. " +
			"Of an entry that repeats there only the date given is changed. Entries there cannot get a repeat or a reminder from you; their calendar app reminds them."
	}
	const theirs = "\nWhen the user asks for something in their calendar, that is 'shared'."
	if a.Calendars == nil {
		return theirs + "\nYou cannot see the user's own calendars."
	}
	return theirs
}

// forGoogle reports whether a tool call is about the user's Google calendar.
func forGoogle(name string, in input) (bool, error) {
	if !strings.HasPrefix(name, "calendar_") {
		return false, nil
	}
	there := strings.HasPrefix(in.ID, google.Prefix)
	if name == "calendar_change" && in.Calendar != "" && there != (in.Calendar == google.Name) {
		return false, errors.New("an event cannot move to or from the google calendar; add it there and cancel the other")
	}
	return there || (name == "calendar_add" && in.Calendar == google.Name), nil
}

// planGoogle works out a change to the user's Google calendar. It is always
// proposed, never made at once.
func (a *Assistant) planGoogle(ctx context.Context, name string, in input) (alteration, error) {
	if a.Google == nil {
		return alteration{}, errors.New("no google calendar is set up")
	}
	if in.Repeat != "" || in.RemindBefore != nil || in.Occurrence != "" {
		return alteration{}, errors.New("in the google calendar repeat, remind_before and occurrence are not possible; each date there has an id of its own")
	}
	loc := a.Now().Location()
	if name == "calendar_add" {
		return googleAdd(in, loc)
	}
	old, err := a.Google.Get(ctx, in.ID, loc)
	if err != nil {
		return alteration{}, err
	}
	r := &store.Remote{Op: "remove", ID: strings.TrimPrefix(in.ID, google.Prefix), ETag: old.ETag}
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
	e.Calendar = google.Name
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

func googleAdd(in input, loc *time.Location) (alteration, error) {
	e, err := checkEvent(store.Event{Title: in.Title, Location: in.Location, Start: in.Start, End: in.End, Tentative: in.Tentative != nil && *in.Tentative}, loc)
	if err != nil {
		return alteration{}, err
	}
	e.Calendar = google.Name
	note := ""
	if e.End == e.Start && len(e.Start) != len(time.DateOnly) {
		// Google wants an end.
		start, err := time.Parse(time.RFC3339, e.Start)
		if err != nil {
			return alteration{}, err
		}
		e.End, note = start.In(loc).Add(time.Hour).Format(time.RFC3339), "\nNo end was given, so it gets an hour."
	}
	r := &store.Remote{Op: "add", ID: store.NewID("d"), Title: &e.Title, Location: &e.Location, Start: e.Start, End: e.End, Tentative: &e.Tentative}
	return alteration{change: store.Change{Remote: r}, text: "Add: " + eventDetail(e, loc) + note}, nil
}

// writeGoogle carries out an approved change.
func (a *Assistant) writeGoogle(id string, r store.Remote) error {
	if a.Google == nil {
		return fmt.Errorf("%w: no google calendar is set up", ErrNotReached)
	}
	ctx, cancel := context.WithTimeout(context.Background(), decideTimeout)
	defer cancel()
	switch err := a.Google.Write(ctx, r); {
	case errors.Is(err, google.ErrChanged):
		return errors.Join(ErrOutdated, a.Store.Outdate(id, a.Now()))
	case err != nil:
		return fmt.Errorf("%w: %w", ErrNotReached, err)
	}
	if _, err := a.Store.Approve(id, store.Change{}, a.Now()); err != nil {
		return err
	}
	if err := a.Google.Refresh(ctx, a.Now()); err != nil {
		log.Print(err)
	}
	return nil
}
