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
	maxLead     = 4 * 7 * 24 * 60 // minutes a reminder can come ahead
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
	links := a.Connected()
	out := links.Calendars.Events(from, to)
	for _, o := range links.Outside {
		out = o.Without(out)
	}
	for _, o := range links.Outside {
		for _, e := range o.Events(from, to) {
			e.ReadOnly = o.ReadOnly
			out = append(out, e)
		}
	}
	for _, s := range stored {
		found, err := calendar.Occurrences(s, from, to)
		if err != nil {
			return nil, fmt.Errorf("event %s: %w", s.ID, err)
		}
		out = append(out, found...)
	}
	calendar.Sort(out)
	return out, nil
}

// calendarProblems tells the model what may be missing.
func (a *Assistant) calendarProblems(now, from, to time.Time) (out string) {
	links := a.Connected()
	problems := []string{links.Calendars.Problem(now)}
	for _, o := range links.Outside {
		problems = append(problems, o.Problem(now, from, to))
	}
	for _, problem := range problems {
		if problem != "" {
			out += problem + "\n"
		}
	}
	return out
}

// describe gives an event's time, title, place and whether it is certain.
func describe(e calendar.Event) string {
	const day = "Mon 2006-01-02"
	text := e.Start.Format(day)
	if e.AllDay {
		if last := e.End.AddDate(0, 0, -1); last.After(e.Start) {
			text += " to " + last.Format(day)
		}
		text += ", all day"
	} else {
		text += e.Start.Format(" 15:04")
		switch {
		case e.End.Format(time.DateOnly) != e.Start.Format(time.DateOnly):
			text += " to " + e.End.Format(day+" 15:04")
		case e.End.After(e.Start):
			text += "-" + e.End.Format("15:04")
		default:
			text += " (end not known)"
		}
	}
	text += ": " + e.Title
	if e.Location != "" {
		text += " @ " + e.Location
	}
	if e.Tentative {
		text += " (tentative)"
	}
	return text
}

func eventLine(b *strings.Builder, e calendar.Event) {
	b.WriteString("- " + describe(e))
	if e.Flight.Number != "" {
		b.WriteString(" (" + e.Flight.String() + ")")
	}
	if e.ID == "" {
		b.WriteString(" (" + strings.TrimSpace("user's calendar "+e.Feed) + ", read-only)\n")
		return
	}
	fmt.Fprintf(b, " [%s, %s", e.ID, e.Calendar)
	if e.Repeat != "" {
		b.WriteString(", repeats " + e.Repeat)
	}
	if e.Remind {
		fmt.Fprintf(b, ", reminder %d min before", e.Lead)
	}
	if e.ReadOnly {
		b.WriteString(", read-only")
	}
	b.WriteString("]\n")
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
	to := from.AddDate(0, 0, agendaDays)
	events, err := a.calendarEvents(from, to)
	if err != nil {
		return "", err
	}
	if links := a.Connected(); len(events) == 0 && links.Calendars == nil && len(links.Outside) == 0 {
		return "", nil
	}
	lines := eventLines(events, agendaLines)
	if lines == "" {
		lines = "nothing\n"
	}
	return "Calendar, today and the next week:\n" + lines + a.calendarProblems(now, from, to), nil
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
		return e, checkRepeat(&e, from.In(loc), allDay)
	}
	end, to, endAllDay, err := when(e.End, loc)
	if err != nil {
		return e, fmt.Errorf("end: %w", err)
	}
	if endAllDay != allDay || to.Before(from) {
		return e, errors.New("end must be of the same form as start, and not before it")
	}
	e.End = end
	return e, checkRepeat(&e, from.In(loc), allDay)
}

func checkRepeat(e *store.Event, start time.Time, allDay bool) (err error) {
	if e.Remind && allDay {
		return errors.New("a reminder needs an event with a start time")
	}
	if !allDay {
		start = start.In(calendar.ZoneOf(*e))
	}
	if e.Repeat != "" {
		e.Repeat, err = calendar.CleanRule(e.Repeat, start)
	}
	return err
}

// setReminder applies what a model asked for: minutes ahead, or below 0 for none.
func setReminder(e *store.Event, minutes *int) error {
	if minutes == nil {
		return nil
	}
	if *minutes > maxLead {
		return fmt.Errorf("a reminder comes at most %d minutes ahead", maxLead)
	}
	e.Remind, e.Lead = *minutes >= 0, max(*minutes, 0)
	return nil
}

// tooLate refuses a reminder that was asked for but would never come.
func tooLate(e store.Event, in input, now time.Time) error {
	if in.RemindBefore == nil || !e.Remind || e.Repeat != "" {
		return nil
	}
	_, start, _, err := when(e.Start, now.Location())
	if err != nil {
		return err
	}
	if at := start.Add(-time.Duration(e.Lead) * time.Minute); !at.After(now) {
		return fmt.Errorf("that reminder would be at %s, which has passed; it is now %s", at.Format(stamp), now.Format(stamp))
	}
	return nil
}

// without splits one date off a repeating event: the event that leaves it out,
// and that occurrence as an event of its own.
func without(old store.Event, date string, now time.Time) (series, one store.Event, err error) {
	if old.Repeat == "" {
		return series, one, errors.New("that event does not repeat; leave occurrence out")
	}
	day, err := time.ParseInLocation(time.DateOnly, date, now.Location())
	if err != nil {
		return series, one, errors.New("occurrence must be yyyy-mm-dd")
	}
	found, err := calendar.Occurrences(old, day, day.AddDate(0, 0, 1))
	if err != nil {
		return series, one, err
	}
	i := slices.IndexFunc(found, func(e calendar.Event) bool { return e.Start.Format(time.DateOnly) == date })
	if i < 0 {
		return series, one, fmt.Errorf("it does not take place on %s", date)
	}
	series, one = old, old
	series.ID, series.Created = store.NewID("e"), now.UTC().Truncate(time.Millisecond)
	skip := date
	if !found[i].AllDay {
		skip = found[i].Start.In(calendar.ZoneOf(old)).Format(time.DateOnly)
	}
	series.Skip = strings.TrimPrefix(old.Skip+","+skip, ",")
	one.Repeat, one.Skip = "", ""
	if found[i].AllDay {
		one.Start, one.End = date, found[i].End.AddDate(0, 0, -1).Format(time.DateOnly)
	} else {
		one.Start, one.End = found[i].Start.Format(time.RFC3339), found[i].End.Format(time.RFC3339)
	}
	return series, one, nil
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

func (a *Assistant) addEvent(t *turn, in input) (alteration, error) {
	now := a.Now()
	if in.Repeat == "none" {
		in.Repeat = ""
	}
	wanted := store.Event{Calendar: in.Calendar, Title: in.Title, Location: in.Location, Start: in.Start, End: in.End,
		Tentative: in.Tentative != nil && *in.Tentative, Repeat: in.Repeat}
	if err := setReminder(&wanted, in.RemindBefore); err != nil {
		return alteration{}, err
	}
	wanted.Zone = zoneName(now.Location())
	e, err := checkEvent(wanted, now.Location())
	if err != nil {
		return alteration{}, err
	}
	if err := tooLate(e, in, now); err != nil {
		return alteration{}, err
	}
	e.ID = store.NewID("e")
	e.UID, e.Created, e.Source = e.ID, now.UTC().Truncate(time.Millisecond), t.current
	return alteration{change: store.Change{AddEvents: []store.Event{e}}, done: fmt.Sprintf("added to the %s calendar as %s", e.Calendar, e.UID),
		text: "Add: " + eventDetail(e, now.Location())}, nil
}

// edited applies what a model wants different about an event.
func edited(old store.Event, in input, loc *time.Location) (store.Event, error) {
	e := old
	e.Zone = zoneAfter(old, in, loc)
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
			was, err := calendar.FromStored(old, loc)
			if err != nil {
				return e, err
			}
			if _, at, allDay, err := when(in.Start, loc); err == nil && allDay == was.AllDay {
				if allDay {
					days := int((was.End.Sub(was.Start) + 12*time.Hour) / (24 * time.Hour))
					e.End = at.AddDate(0, 0, days-1).Format(time.DateOnly)
				} else {
					e.End = at.Add(was.End.Sub(was.Start)).Format(time.RFC3339)
				}
			}
		}
	}
	return checkEvent(e, loc)
}

func (a *Assistant) changeEvent(t *turn, in input) (alteration, error) {
	now := a.Now()
	old, err := a.liveEvent(in.ID)
	if err != nil {
		return alteration{}, err
	}
	base := old
	var series store.Event
	if in.Occurrence != "" {
		if in.Repeat != "" {
			return alteration{}, errors.New("one occurrence cannot repeat")
		}
		if series, base, err = without(old, in.Occurrence, now); err != nil {
			return alteration{}, err
		}
	}
	e := base
	switch in.Repeat {
	case "":
	case "none":
		e.Repeat, e.Skip = "", ""
	default:
		e.Repeat = in.Repeat
	}
	if err := setReminder(&e, in.RemindBefore); err != nil {
		return alteration{}, err
	}
	if e, err = edited(e, in, now.Location()); err != nil {
		return alteration{}, err
	}
	if err := tooLate(e, in, now); err != nil {
		return alteration{}, err
	}
	e.ID, e.Created, e.Source, e.Reason = store.NewID("e"), now.UTC().Truncate(time.Millisecond), t.current, ""
	add, done := []store.Event{e}, "changed"
	if in.Occurrence != "" {
		add[0].UID = old.UID + "-" + strings.ReplaceAll(in.Occurrence, "-", "")
		add, done = append(add, series), "changed that one only; it is now "+add[0].UID
	}
	return alteration{change: store.Change{RetireEvents: []store.Retirement{{ID: old.ID, Reason: "changed"}}, AddEvents: add}, done: done,
		text: changeText(in.Occurrence, base, e, now.Location())}, nil
}

func (a *Assistant) cancelEvent(in input) (out alteration, err error) {
	now := a.Now()
	old, err := a.liveEvent(in.ID)
	if err != nil {
		return out, err
	}
	out = alteration{done: "cancelled", text: "Remove: " + eventDetail(old, now.Location())}
	out.change.RetireEvents = []store.Retirement{{ID: old.ID, Reason: in.Reason}}
	if in.Occurrence != "" {
		series, one, err := without(old, in.Occurrence, now)
		if err != nil {
			return out, err
		}
		out.change.AddEvents, out.done = []store.Event{series}, "cancelled on that date only"
		out.text = "Remove on that date only: " + eventDetail(one, now.Location())
	}
	return out, nil
}

// withTimerHint reminds the model of timers that may have been set for an event.
func (a *Assistant) withTimerHint(done string, err error) (string, error) {
	if err != nil {
		return "", err
	}
	waiting, err := a.Store.Waiting()
	if len(waiting) > 0 {
		done += "; if any of the timers were set for it, cancel or replace those too"
	}
	return done, err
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
	return out + a.calendarProblems(a.Now(), from, to), nil
}
