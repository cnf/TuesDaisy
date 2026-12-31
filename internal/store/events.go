package store

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// Event is one version of a calendar entry. Versions share a UID; changed and
// cancelled ones are retired, not deleted.
type Event struct {
	ID       string `json:"id"`
	UID      string `json:"uid"`      // see Series
	Calendar string `json:"calendar"` // "own" (the assistant's) or "shared" (the user subscribes)
	Title    string `json:"title"`
	Location string `json:"location,omitempty"`
	// Start and End are yyyy-mm-dd for all-day events, End being the last day,
	// and RFC 3339 otherwise, End being the same as Start if it is not known.
	Start        string    `json:"start"`
	End          string    `json:"end"`
	Tentative    bool      `json:"tentative,omitempty"`
	Repeat       string    `json:"repeat,omitempty"` // RRULE; Start is the first occurrence
	Skip         string    `json:"skip,omitempty"`   // dates left out, yyyy-mm-dd, comma separated
	Remind       bool      `json:"remind,omitempty"` // send a reminder, Lead minutes before the start
	Lead         int       `json:"remind_lead,omitempty"`
	Created      time.Time `json:"created_at"`
	Source       string    `json:"source,omitempty"`
	Reason       string    `json:"reason,omitempty"`
	Retired      time.Time `json:"retired_at,omitzero"`
	RetireReason string    `json:"retire_reason,omitempty"`
	Zone         string    `json:"zone,omitempty"` // time zone it repeats in; none for that of the server
}

// Series is the UID of the repeating event that a moved occurrence came from,
// and any other event's own UID.
func Series(uid string) string {
	base, _, _ := strings.Cut(uid, "-")
	return base
}

func putEvent(x execer, e Event) (bool, error) {
	return inserted(x.Exec("INSERT INTO events (id, uid, calendar, title, location, starts, ends, tentative, created, source, reason, retired, retire_reason, repeats, skips, remind, lead, zone) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING",
		e.ID, e.UID, e.Calendar, e.Title, e.Location, e.Start, e.End, e.Tentative, millis(e.Created), e.Source, e.Reason, millis(e.Retired), e.RetireReason, e.Repeat, e.Skip, e.Remind, e.Lead, e.Zone))
}

// PutEvent inserts an existing event (restore). It reports false if present.
func (s *Store) PutEvent(e Event) (bool, error) { return putEvent(s.db, e) }

// Events returns all event versions, retired ones included, oldest first.
func (s *Store) Events() (out []Event, err error) {
	rows, err := s.db.Query("SELECT id, uid, calendar, title, location, starts, ends, tentative, created, source, reason, retired, retire_reason, repeats, skips, remind, lead, zone FROM events ORDER BY created, n")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	out = []Event{}
	for rows.Next() {
		var e Event
		var created, retired int64
		if err := rows.Scan(&e.ID, &e.UID, &e.Calendar, &e.Title, &e.Location, &e.Start, &e.End, &e.Tentative, &created, &e.Source, &e.Reason, &retired, &e.RetireReason, &e.Repeat, &e.Skip, &e.Remind, &e.Lead, &e.Zone); err != nil {
			return nil, err
		}
		e.Created, e.Retired = fromMillis(created), fromMillis(retired)
		out = append(out, e)
	}
	return out, rows.Err()
}

// LiveEvents returns the current version of each event that is not cancelled.
func (s *Store) LiveEvents() ([]Event, error) {
	all, err := s.Events()
	return slices.DeleteFunc(all, func(e Event) bool { return !e.Retired.IsZero() }), err
}
