package assistant

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/store"
)

const (
	agendaDays  = 8 // today and a week
	agendaLines = 60
	listDays    = 400 // longest span calendar_list takes
	maxTitle    = 200
)

// midnight is the start of the date of the user's current day.
func midnight(now time.Time) time.Time {
	y, m, d := now.Add(-4 * time.Hour).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, now.Location())
}

// calendarEvents returns everything in any calendar within [from, to).
func (a *Assistant) calendarEvents(from, to time.Time) ([]calendar.Event, error) {
	stored, err := a.Store.LiveEvents()
	if err != nil {
		return nil, err
	}
	out := a.Calendars.Events(from, to)
	for _, s := range stored {
		e, err := calendar.FromStored(s, from.Location())
		if err != nil {
			return nil, fmt.Errorf("event %s: %w", s.ID, err)
		}
		if e.Overlaps(from, to) {
			out = append(out, e)
		}
	}
	calendar.Sort(out)
	return out, nil
}

func eventLine(b *strings.Builder, e calendar.Event) {
	const day = "Mon 2006-01-02"
	if e.AllDay {
		b.WriteString("- " + e.Start.Format(day))
		if last := e.End.AddDate(0, 0, -1); last.After(e.Start) {
			b.WriteString(" to " + last.Format(day))
		}
		b.WriteString(", all day: ")
	} else {
		b.WriteString("- " + e.Start.Format(day+" 15:04"))
		switch {
		case e.End.Format(time.DateOnly) != e.Start.Format(time.DateOnly):
			b.WriteString(" to " + e.End.Format(day+" 15:04"))
		case e.End.After(e.Start):
			b.WriteString("-" + e.End.Format("15:04"))
		default:
			b.WriteString(" (end not known)")
		}
		b.WriteString(": ")
	}
	b.WriteString(e.Title)
	if e.Location != "" {
		b.WriteString(" @ " + e.Location)
	}
	if e.Tentative {
		b.WriteString(" (tentative)")
	}
	if e.ID == "" {
		b.WriteString(" (user's calendar, read-only)\n")
	} else {
		fmt.Fprintf(b, " [%s, %s]\n", e.ID, e.Calendar)
	}
}

func eventLines(events []calendar.Event, limit int) string {
	var b strings.Builder
	for i, e := range events {
		if i == limit {
			fmt.Fprintf(&b, "(%d more not shown)\n", len(events)-limit)
			break
		}
		eventLine(&b, e)
	}
	return b.String()
}

// agenda is the coming week, or "" when there is nothing to say about it.
func (a *Assistant) agenda(now time.Time) (string, error) {
	from := midnight(now)
	events, err := a.calendarEvents(from, from.AddDate(0, 0, agendaDays))
	if err != nil {
		return "", err
	}
	if len(events) == 0 && a.Calendars == nil {
		return "", nil
	}
	lines := eventLines(events, agendaLines)
	if lines == "" {
		lines = "nothing\n"
	}
	if problem := a.Calendars.Problem(now); problem != "" {
		lines += problem + "\n"
	}
	return "Calendar, today and the next week:\n" + lines, nil
}

// when reads a date or time as a model writes it, in the form events store.
func when(value string, loc *time.Location) (stored string, at time.Time, allDay bool, err error) {
	if at, err = time.ParseInLocation(time.DateOnly, value, loc); err == nil {
		return value, at, true, nil
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02T15:04:05", time.RFC3339} {
		if at, err = time.ParseInLocation(layout, value, loc); err == nil {
			return at.In(loc).Format(time.RFC3339), at, false, nil
		}
	}
	return "", at, false, fmt.Errorf("use yyyy-mm-dd or yyyy-mm-dd HH:MM, not %q", value)
}

// checkEvent normalises an event a model wants in a calendar.
func checkEvent(e store.Event, loc *time.Location) (store.Event, error) {
	e.Title = strings.Join(strings.Fields(e.Title), " ")
	e.Location = strings.Join(strings.Fields(e.Location), " ")
	if e.Title == "" || len([]rune(e.Title)) > maxTitle || len([]rune(e.Location)) > maxTitle {
		return e, errors.New("an event needs a short title")
	}
	if e.Calendar != "shared" {
		e.Calendar = "own"
	}
	start, from, allDay, err := when(e.Start, loc)
	if err != nil {
		return e, fmt.Errorf("start: %w", err)
	}
	e.Start = start
	if e.End == "" || e.End == "null" {
		// For a timed event, ending at its start means the end is not known.
		e.End = start
		return e, nil
	}
	end, to, endAllDay, err := when(e.End, loc)
	if err != nil {
		return e, fmt.Errorf("end: %w", err)
	}
	if endAllDay != allDay || to.Before(from) {
		return e, errors.New("end must be of the same form as start, and not before it")
	}
	e.End = end
	return e, nil
}

func (a *Assistant) liveEvent(uid string) (store.Event, error) {
	events, err := a.Store.LiveEvents()
	if err != nil {
		return store.Event{}, err
	}
	i := slices.IndexFunc(events, func(e store.Event) bool { return e.UID == uid })
	if i < 0 {
		return store.Event{}, fmt.Errorf("no event %q; only your own and shared entries can be changed", uid)
	}
	return events[i], nil
}

func (a *Assistant) addEvent(t *turn, in input) (string, error) {
	now := a.Now()
	e, err := checkEvent(store.Event{Calendar: in.Calendar, Title: in.Title, Location: in.Location, Start: in.Start, End: in.End,
		Tentative: in.Tentative != nil && *in.Tentative}, now.Location())
	if err != nil {
		return "", err
	}
	// What a web page suggests stays out of the calendar the user relies on.
	if t.readWeb && e.Calendar == "shared" {
		return "", errors.New("in a check or after reading the web only your own calendar can be added to; offer to add it to theirs in their next message")
	}
	e.ID = store.NewID("e")
	e.UID, e.Created, e.Source = e.ID, now.UTC().Truncate(time.Millisecond), t.current
	return fmt.Sprintf("added to the %s calendar as %s", e.Calendar, e.UID), a.Store.Apply(store.Change{AddEvents: []store.Event{e}}, now)
}

func (a *Assistant) changeEvent(t *turn, in input) (string, error) {
	now := a.Now()
	old, err := a.liveEvent(in.ID)
	if err != nil {
		return "", err
	}
	e := old
	if in.Title != "" {
		e.Title = in.Title
	}
	if in.Location != "" {
		e.Location = in.Location
	}
	if in.Calendar != "" {
		e.Calendar = in.Calendar
	}
	if in.Tentative != nil {
		e.Tentative = *in.Tentative
	}
	if in.End != "" {
		e.End = in.End
	}
	if in.Start != "" {
		e.Start = in.Start
		if in.End == "" {
			// Moving an event keeps its length.
			e.End = ""
			was, err := calendar.FromStored(old, now.Location())
			if err != nil {
				return "", err
			}
			if _, at, allDay, err := when(in.Start, now.Location()); err == nil && allDay == was.AllDay {
				if allDay {
					days := int((was.End.Sub(was.Start) + 12*time.Hour) / (24 * time.Hour))
					e.End = at.AddDate(0, 0, days-1).Format(time.DateOnly)
				} else {
					e.End = at.Add(was.End.Sub(was.Start)).Format(time.RFC3339)
				}
			}
		}
	}
	if e, err = checkEvent(e, now.Location()); err != nil {
		return "", err
	}
	e.ID, e.Created, e.Source, e.Reason = store.NewID("e"), now.UTC().Truncate(time.Millisecond), t.current, ""
	return "changed", a.Store.Apply(store.Change{
		RetireEvents: []store.Retirement{{ID: old.ID, Reason: "changed"}},
		AddEvents:    []store.Event{e},
	}, now)
}

func (a *Assistant) cancelEvent(in input) (string, error) {
	old, err := a.liveEvent(in.ID)
	if err != nil {
		return "", err
	}
	return "cancelled", a.Store.Apply(store.Change{RetireEvents: []store.Retirement{{ID: old.ID, Reason: in.Reason}}}, a.Now())
}

func (a *Assistant) listEvents(in input) (string, error) {
	loc := a.Now().Location()
	_, from, _, err := when(in.From, loc)
	if err != nil {
		return "", fmt.Errorf("from: %w", err)
	}
	_, to, _, err := when(in.To, loc)
	if err != nil {
		return "", fmt.Errorf("to: %w", err)
	}
	to = to.AddDate(0, 0, 1) // the last day counts
	if !to.After(from) || to.Sub(from) > listDays*24*time.Hour {
		return "", fmt.Errorf("pick a span of at most %d days", listDays)
	}
	events, err := a.calendarEvents(from, to)
	if err != nil {
		return "", err
	}
	out := eventLines(events, 3*agendaLines)
	if out == "" {
		out = "nothing\n"
	}
	if problem := a.Calendars.Problem(a.Now()); problem != "" {
		out += problem + "\n"
	}
	return out, nil
}
