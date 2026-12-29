package assistant

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/store"
)

const (
	// remindedKey is the time up to which reminders of events have been sent.
	remindedKey = "reminded"
	searchAhead = 400 // days in which a next reminder is looked for
)

// Reminder is a reminder of an event in the own or shared calendar.
type Reminder struct {
	Event    string    `json:"event"` // UID
	Title    string    `json:"title"`
	At       time.Time `json:"at"`
	Start    time.Time `json:"start"`
	Repeats  bool      `json:"repeats,omitempty"`
	location string
}

// remindersOf lists an event's reminders after from, up to and including to.
func remindersOf(s store.Event, from, to time.Time) ([]Reminder, error) {
	if !s.Remind {
		return nil, nil
	}
	lead := time.Duration(s.Lead) * time.Minute
	found, err := calendar.Occurrences(s, from.Add(lead), to.Add(lead+time.Second))
	if err != nil {
		return nil, fmt.Errorf("event %s: %w", s.ID, err)
	}
	var out []Reminder
	for _, e := range found {
		if at := e.Start.Add(-lead); at.After(from) && !at.After(to) {
			out = append(out, Reminder{Event: s.UID, Title: e.Title, At: at, Start: e.Start, Repeats: s.Repeat != "", location: e.Location})
		}
	}
	return out, nil
}

// Reminders returns the next reminder of each event, soonest first.
func (a *Assistant) Reminders() ([]Reminder, error) {
	events, err := a.Store.LiveEvents()
	if err != nil {
		return nil, err
	}
	now := a.Now()
	out := []Reminder{}
	for _, e := range events {
		next, err := remindersOf(e, now, now.AddDate(0, 0, searchAhead))
		if err != nil {
			return nil, err
		}
		if len(next) > 0 {
			out = append(out, next[0])
		}
	}
	slices.SortStableFunc(out, func(x, y Reminder) int { return x.At.Compare(y.At) })
	return out, nil
}

func (r Reminder) text(now time.Time) string {
	text := timerMark + "Reminder"
	if now.Sub(r.At) > lateAfter {
		text += " (was due " + r.At.Format(stamp) + ")"
	}
	text += ": " + r.Title
	switch {
	case r.At.Equal(r.Start):
	case r.At.Format(time.DateOnly) == r.Start.Format(time.DateOnly):
		text += ", at " + r.Start.Format("15:04")
	default:
		text += ", " + r.Start.Format(stamp)
	}
	if r.location != "" {
		text += " @ " + r.location
	}
	return text
}

// remind sends the reminders of events that have come due since the last time.
// No model is involved.
func (a *Assistant) remind(ctx context.Context) error {
	sent, err := a.dueReminders()
	for _, text := range sent {
		if a.Notify != nil {
			a.Notify(ctx, text)
		}
	}
	return err
}

func (a *Assistant) dueReminders() (sent []string, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.Now()
	kept, err := a.Store.State(remindedKey)
	if err != nil {
		return nil, err
	}
	from := now // the first time there is nothing to catch up on
	if ms, err := strconv.ParseInt(kept, 10, 64); err == nil {
		from = time.UnixMilli(ms).In(now.Location())
	}
	if kept != "" && !now.After(from) {
		return nil, nil
	}
	events, err := a.Store.LiveEvents()
	if err != nil {
		return nil, err
	}
	var due []Reminder
	for _, e := range events {
		found, err := remindersOf(e, from, now)
		if err != nil {
			return nil, err
		}
		// Of those missed while not running, the latest will do.
		if len(found) > 0 {
			due = append(due, found[len(found)-1])
		}
	}
	slices.SortStableFunc(due, func(x, y Reminder) int { return x.At.Compare(y.At) })
	// First, so that a failure below cannot send the same ones over and over.
	if err := a.Store.SetState(remindedKey, strconv.FormatInt(now.UnixMilli(), 10)); err != nil {
		return nil, err
	}
	for _, r := range due {
		m, err := a.Store.AppendReply(r.text(now), "", now)
		if err != nil {
			return sent, err
		}
		sent = append(sent, m.Content)
		at := r.At.UTC().Truncate(time.Millisecond)
		// The record ties the message to its event, for forgetting.
		if _, err := a.Store.PutTrigger(store.Trigger{ID: store.NewID("t"), Kind: "remind", Text: r.Title, At: at, Created: at,
			Status: store.Done, Finished: m.At, Result: m.ID, Event: r.Event}); err != nil {
			return sent, err
		}
	}
	return sent, nil
}
