package caldav

import (
	"errors"
	"strconv"
	"time"

	"github.com/emersion/go-ical"

	"tuesdaisy/internal/store"
)

var errRepeats = errors.New("that event repeats, so only the user can change it, in their calendar app")

// single finds the event in an object, if it is one that may be changed.
func single(cal *ical.Calendar) (*ical.Event, error) {
	events := cal.Events()
	if len(events) == 0 {
		return nil, errors.New("that is not an event")
	}
	if repeats(cal) {
		return nil, errRepeats
	}
	// The server could write to them by itself.
	if events[0].Props.Get(ical.PropAttendee) != nil || events[0].Props.Get(ical.PropOrganizer) != nil {
		return nil, errors.New("that event has guests, so only the user can change it, in their calendar app")
	}
	return &events[0], nil
}

// fresh makes a new event.
func fresh(r store.Remote) (*ical.Calendar, error) {
	event := ical.NewEvent()
	event.Props.SetText(ical.PropUID, r.ID)
	event.Props.SetDateTime(ical.PropCreated, time.Now().UTC())
	if err := apply(event, r); err != nil {
		return nil, err
	}
	cal := ical.NewCalendar()
	cal.Props.SetText(ical.PropVersion, "2.0")
	cal.Props.SetText(ical.PropProductID, "-//Tuesdaisy//EN")
	cal.Children = append(cal.Children, event.Component)
	return cal, nil
}

// apply makes a change to an event and leaves the rest of it as it is, such as
// alarms and notes.
func apply(event *ical.Event, r store.Remote) error {
	if r.Title != nil {
		event.Props.SetText(ical.PropSummary, *r.Title)
	}
	if r.Location != nil {
		event.Props.Del("X-APPLE-STRUCTURED-LOCATION") // the old place, on a map
		event.Props.Del(ical.PropLocation)
		if *r.Location != "" {
			event.Props.SetText(ical.PropLocation, *r.Location)
		}
	}
	if r.Tentative != nil {
		event.SetStatus(ical.EventConfirmed)
		if *r.Tentative {
			event.SetStatus(ical.EventTentative)
		}
	}
	if r.Start != "" {
		if err := move(event, r.Start, r.End); err != nil {
			return err
		}
	}
	now := time.Now().UTC()
	event.Props.SetDateTime(ical.PropDateTimeStamp, now)
	event.Props.SetDateTime(ical.PropLastModified, now)
	if old := event.Props.Get(ical.PropSequence); old != nil {
		if n, err := old.Int(); err == nil {
			old.Value = strconv.Itoa(n + 1)
		}
	}
	return nil
}

func move(event *ical.Event, from, until string) error {
	allDay, layout := len(from) == len(time.DateOnly), time.RFC3339
	if allDay {
		layout = time.DateOnly
	}
	start, err := time.Parse(layout, from)
	if err != nil {
		return err
	}
	end, err := time.Parse(layout, until)
	if err != nil {
		return err
	}
	if allDay {
		end = end.AddDate(0, 0, 1)
	}
	zone := zoneOf(event)
	set := func(name string, t time.Time) {
		p := ical.NewProp(name)
		if allDay {
			p.SetDate(t)
		} else {
			p.SetDateTime(t.In(zone))
		}
		event.Props.Set(p)
	}
	event.Props.Del(ical.PropDuration)
	event.Props.Del(ical.PropDateTimeEnd)
	set(ical.PropDateTimeStart, start)
	if end.After(start) {
		set(ical.PropDateTimeEnd, end)
	}
	return nil
}

// zoneOf is the time zone an event is written in, as far as we know it.
func zoneOf(event *ical.Event) *time.Location {
	if p := event.Props.Get(ical.PropDateTimeStart); p != nil {
		if name := p.Params.Get(ical.PropTimezoneID); name != "" {
			if zone, err := time.LoadLocation(name); err == nil {
				return zone
			}
		}
	}
	return time.UTC
}

// like reports whether an event is as a change wants it.
func like(cal *ical.Calendar, r store.Remote) bool {
	event, err := single(cal)
	if err != nil {
		return false
	}
	text := func(name string, want *string) bool {
		got, err := event.Props.Text(name)
		return want == nil || (err == nil && got == *want)
	}
	e, ok := whole(cal, time.UTC)
	if !ok || !text(ical.PropSummary, r.Title) || !text(ical.PropLocation, r.Location) || (r.Tentative != nil && *r.Tentative != e.Tentative) {
		return false
	}
	if r.Start == "" {
		return true
	}
	start, end := stored(e)
	return sameTime(start, r.Start) && sameTime(end, r.End)
}

func sameTime(a, b string) bool {
	if a == b {
		return true
	}
	x, err := time.Parse(time.RFC3339, a)
	y, err2 := time.Parse(time.RFC3339, b)
	return err == nil && err2 == nil && x.Equal(y)
}
