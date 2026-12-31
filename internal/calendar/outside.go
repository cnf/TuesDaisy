package calendar

import (
	"errors"
	"slices"
	"time"

	"tuesdaisy/internal/store"
)

const daysBack, daysAhead = 31, 400 // what is kept in memory of a calendar outside

// ErrChanged is returned when an event is not as it was when the change was
// proposed.
var ErrChanged = errors.New("the event has changed since")

// Entry is an event outside as it is right now, ready to be changed.
type Entry struct {
	store.Event
	ETag   string
	Series bool // one date of a repeating event
}

// Prefix marks the IDs of the events in the calendar of that name.
func Prefix(name string) string {
	if name == "google" {
		return "g:" // from when there was only one
	}
	return name + ":"
}

// Copy says what a copy of a calendar covers, and when it was read.
type Copy struct{ Read, From, To time.Time }

// NewCopy is for one that is read now.
func NewCopy(now time.Time) Copy {
	return Copy{now, now.AddDate(0, 0, -daysBack), now.AddDate(0, 0, daysAhead)}
}

// Without leaves out of a feed's events those whose UID is also in the copy.
func (c Copy) Without(events []Event, here map[string]bool) []Event {
	return slices.DeleteFunc(events, func(e Event) bool {
		return e.UID != "" && here[e.UID] && e.End.After(c.From) && e.Start.Before(c.To)
	})
}

// Problem says why the copy cannot be trusted for the time up to to, or "".
func (c Copy) Problem(name string, now, from, to time.Time) string {
	which := "The user's calendar '" + name + "'"
	switch {
	case c.Read.IsZero():
		return which + " could not be read, so do not assume they are free."
	case now.Sub(c.Read) > staleAfter:
		return which + " was last read " + c.Read.In(now.Location()).Format("2006-01-02 15:04") + " and may be out of date."
	case from.Before(c.From) || to.After(c.To):
		return which + " is only known from " + c.From.Format(time.DateOnly) + " to " + c.To.Format(time.DateOnly) + "."
	}
	return ""
}
