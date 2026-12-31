package assistant

import (
	"errors"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/calendar"
)

func (f *fixture) travel(t *testing.T, zone string) {
	t.Helper()
	if err := f.SetZone(zone); err != nil {
		t.Fatal(err)
	}
}

func TestZone(t *testing.T) {
	f := setup(t)
	for _, bad := range []string{"", "Local", "Mars/Base", "../etc/passwd"} {
		if err := f.SetZone(bad); !errors.Is(err, ErrZone) {
			t.Error(bad, err)
		}
	}
	f.now = time.Date(2027, 6, 7, 10, 0, 0, 0, time.UTC)
	f.travel(t, "Asia/Tokyo")
	f.send(t, "hi")
	if got := last(f.chat.seen[0]); !strings.Contains(got, "2027-06-07 19:01") || !strings.Contains(got, "Asia/Tokyo") {
		t.Fatal(got)
	}
	again := &Assistant{Store: f.Store}
	if err := again.LoadZone(); err != nil || again.Zone().String() != "Asia/Tokyo" {
		t.Fatal(again.Zone(), err)
	}
}

// A weekly event stays at the clock of where it was made, also when summer time
// begins at another date there, and one date of it can still be taken out.
func TestRepeatingEventWhileTravelling(t *testing.T) {
	f := setup(t)
	f.now = time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	f.travel(t, "Europe/Brussels")
	f.do(t, "calendar_add", `{"title":"Call","start":"2027-03-01 23:30","calendar":"own","repeat":"FREQ=WEEKLY;BYDAY=MO"}`)
	f.travel(t, "America/New_York")
	starts := func() (out []string) {
		from := time.Date(2027, 3, 8, 0, 0, 0, 0, f.Zone())
		all, err := calendar.Occurrences(f.events(t)[0], from, from.AddDate(0, 0, 28))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range all {
			out = append(out, e.Start.Format("01-02 15:04"))
		}
		return out
	}
	// New York changes on March 14, Brussels on March 28.
	if got := strings.Join(starts(), " "); got != "03-08 17:30 03-15 18:30 03-22 18:30 03-29 17:30" {
		t.Fatal(got)
	}
	f.travel(t, "Asia/Tokyo") // where it is on Tuesday
	id := f.events(t)[0].UID
	if got := f.do(t, "calendar_cancel", `{"id":"`+id+`","occurrence":"2027-03-16","reason":"off"}`); !strings.Contains(got, "that date only") {
		t.Fatal(got)
	}
	if got := strings.Join(starts(), " "); got != "03-09 07:30 03-23 07:30 03-30 06:30" {
		t.Fatal(got)
	}
	f.do(t, "calendar_change", `{"id":"`+id+`","title":"Late call"}`)
	if e := f.events(t)[0]; e.Title != "Late call" || e.Zone != "Europe/Brussels" {
		t.Fatal(e)
	}
}

func TestBriefFollowsTheUser(t *testing.T) {
	f := withBrief(t)
	f.travel(t, "America/New_York")
	next, err := f.NextBrief()
	if err != nil || next.In(f.Zone()).Format("15:04") != "10:00" {
		t.Fatal(next, err)
	}
}
