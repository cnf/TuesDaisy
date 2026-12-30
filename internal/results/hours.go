package results

import (
	"maps"
	"slices"
	"strings"
	"time"
)

const maxDays = 14

// Hours are those of one day, as the source writes them.
type Hours struct {
	Day   string `json:"day"`
	Hours string `json:"hours"`
}

// week reads opening hours. Providers each have a form of their own, so this
// takes the usual ones, and nothing if it is another.
func week(value any) (out []Hours) {
	add := func(day, hours string) {
		if day != "" && hours != "" && len(day) <= 20 && len(out) < maxDays {
			out = append(out, Hours{day, hours})
		}
	}
	switch v := value.(type) {
	case []any:
		for _, one := range v {
			switch one := one.(type) {
			case string: // "Monday: 9 AM to 5 PM"
				day, hours, _ := strings.Cut(clean(one), ": ")
				add(day, hours)
			case map[string]any:
				add(clean(first(one, "day", "weekday", "day_name", "date")), span(one))
			}
		}
	case map[string]any:
		days := slices.SortedFunc(maps.Keys(v), func(a, b string) int { return place(a) - place(b) })
		for _, day := range days {
			if place(day) < 7 {
				add(strings.ToUpper(day[:1])+day[1:], span(v[day]))
			}
		}
	}
	return out
}

// place is where a day comes in the week, from Monday, or 7 if it is none.
func place(day string) int {
	day = strings.ToLower(day)
	for i, name := range []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"} {
		if day == name || day == name[:3] {
			return i
		}
	}
	return 7
}

// span writes out the hours of a day.
func span(value any) string {
	switch v := value.(type) {
	case []any:
		var parts []string
		for _, one := range v {
			if part := span(one); part != "" {
				parts = append(parts, part)
			}
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		if closed, _ := v["closed"].(bool); closed {
			return "closed"
		}
		if from, to := clean(first(v, "open", "opens", "start", "from")), clean(first(v, "close", "closes", "end", "to")); from != "" && to != "" {
			return from + "-" + to
		}
		return span(first(v, "hours", "text", "ranges", "periods", "intervals", "slots", "time"))
	}
	return clean(value)
}

// on finds the hours of a day, by its date or its name, and whether it is closed then.
func on(all []Hours, day time.Time) (hours string, shut bool) {
	for _, one := range all {
		if one.Day == day.Format(time.DateOnly) || place(one.Day) == (int(day.Weekday())+6)%7 {
			return day.Format("Mon 2 Jan") + ": " + one.Hours, strings.EqualFold(one.Hours, "closed")
		}
	}
	return "", false
}
