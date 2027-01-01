package assistant

import (
	"fmt"
	"slices"
	"time"
)

const (
	day        = 24 * 60 // minutes
	nightAge   = 14 * 24 * time.Hour
	shortNight = 4 * time.Hour
	longNight  = 16 * time.Hour
	minNights  = 3
	asleepHour = 4 // a gap counts as a night if it spans this hour
)

// night is the usual quiet stretch, in minutes after local midnight.
type night struct{ start, length int }

var defaultNight = night{start: 23 * 60, length: 8 * 60}

func minuteOf(t time.Time) int { return t.Hour()*60 + t.Minute() }

func clock(minute int) string { return fmt.Sprintf("%02d:%02d", minute/60%24, minute%60) }

func (n night) contains(t time.Time) bool { return (minuteOf(t)-n.start+day)%day < n.length }

// usualNight takes the typical start and length of the nights seen in the times
// of the user's messages (oldest first), on their clock.
func usualNight(times []time.Time) night {
	var starts, lengths []int
	for i := 1; i < len(times); i++ {
		from, to := times[i-1], times[i]
		gap := to.Sub(from)
		if gap < shortNight || gap > longNight {
			continue
		}
		four := time.Date(from.Year(), from.Month(), from.Day(), asleepHour, 0, 0, 0, from.Location())
		if !four.After(from) {
			four = four.AddDate(0, 0, 1)
		}
		if !four.Before(to) {
			continue
		}
		// Counted from noon, so that evening and early hours sort in order.
		starts = append(starts, (minuteOf(from)+day/2)%day)
		lengths = append(lengths, int(gap/time.Minute))
	}
	if len(starts) < minNights {
		return defaultNight
	}
	slices.Sort(starts)
	slices.Sort(lengths)
	return night{start: (starts[len(starts)/2] + day/2) % day, length: lengths[len(lengths)/2]}
}

func (a *Assistant) night(now time.Time) (night, error) {
	messages, err := a.Store.Since(now.Add(-nightAge))
	if err != nil {
		return defaultNight, err
	}
	var times []time.Time
	for _, m := range messages {
		if m.Role == "user" && !m.At.After(now) {
			times = append(times, m.At.In(now.Location()))
		}
	}
	return usualNight(times), nil
}
