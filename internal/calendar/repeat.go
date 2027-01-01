package calendar

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/teambition/rrule-go"

	"tuesdaisy/internal/store"
)

// parseRule reads an RRULE as repeating events use it.
func parseRule(rule string, start time.Time) (*rrule.RRule, error) {
	untilDate := false
	for part := range strings.SplitSeq(rule, ";") {
		key, value, _ := strings.Cut(part, "=")
		if !slices.Contains([]string{"FREQ", "INTERVAL", "COUNT", "UNTIL", "BYDAY", "BYMONTHDAY", "BYMONTH", "BYSETPOS", "WKST"}, key) {
			return nil, fmt.Errorf("%q cannot be used in a repeat rule", key)
		}
		untilDate = untilDate || (key == "UNTIL" && len(value) == len(dateValue))
	}
	option, err := rrule.StrToROptionInLocation(rule, start.Location())
	if err != nil {
		return nil, err
	}
	if option.Freq > rrule.DAILY {
		return nil, errors.New("an event repeats daily at most")
	}
	if untilDate {
		option.Until = option.Until.AddDate(0, 0, 1).Add(-time.Second) // the last day counts
	}
	option.Dtstart = start
	return rrule.NewRRule(*option)
}

// CleanRule checks a repeat rule for an event that starts at start.
func CleanRule(rule string, start time.Time) (string, error) {
	rule = strings.TrimPrefix(strings.ToUpper(strings.Join(strings.Fields(rule), "")), "RRULE:")
	parsed, err := parseRule(rule, start)
	if err != nil {
		return "", fmt.Errorf("repeat: %w", err)
	}
	if first := parsed.After(start, true); !first.Equal(start) {
		return "", errors.New("repeat: start must be the first date the rule gives")
	}
	return rule, nil
}

// ZoneOf is the time zone in which an event of ours repeats.
func ZoneOf(s store.Event) *time.Location {
	if s.Zone != "" {
		if loc, err := time.LoadLocation(s.Zone); err == nil {
			return loc
		}
	}
	return time.Local
}

// Occurrences lists when one of our own events takes place within [from, to).
func Occurrences(s store.Event, from, to time.Time) ([]Event, error) {
	loc := from.Location()
	e, err := FromStored(s, loc)
	if err != nil {
		return nil, err
	}
	if s.Repeat == "" {
		if e.Overlaps(from, to) {
			return []Event{e}, nil
		}
		return nil, nil
	}
	zone := loc // a whole day is one wherever the user is
	if !e.AllDay {
		zone = ZoneOf(s)
	}
	rule, err := parseRule(s.Repeat, e.Start.In(zone))
	if err != nil {
		return nil, err
	}
	length := e.End.Sub(e.Start)
	days := int((length + 12*time.Hour) / (24 * time.Hour))
	skip := strings.Split(s.Skip, ",")
	var out []Event
	for _, at := range rule.Between(from.Add(-length-48*time.Hour), to, true) {
		one := e
		one.Start, one.End = at.In(loc), at.Add(length).In(loc)
		if e.AllDay {
			one.End = one.Start.AddDate(0, 0, days)
		}
		if one.Overlaps(from, to) && !slices.Contains(skip, at.In(zone).Format(time.DateOnly)) {
			out = append(out, one)
		}
	}
	return out, nil
}
