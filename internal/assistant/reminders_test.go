package assistant

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// do has the model call one tool and returns the result.
func (f *fixture) do(t *testing.T, name, arguments string) string {
	t.Helper()
	f.chat.then(call(name, args("%s", arguments)), say("ok"))
	f.send(t, "do "+name)
	all := f.results()
	return all[len(all)-1]
}

func TestRepeatingEventReminds(t *testing.T) {
	f := setup(t) // Monday 2027-06-07 12:00
	f.run(0)
	if got := f.do(t, "calendar_add", `{"title":"Stretch","start":"2027-06-07 15:00","calendar":"own","repeat":"FREQ=DAILY","remind_before":10,"location":"mat"}`); !strings.HasPrefix(got, "added") {
		t.Fatal(got)
	}
	uid := f.events(t)[0].UID
	at := func(day, hour, minute int) []string {
		f.now = time.Date(2027, 6, day, hour, minute, 0, 0, time.Local)
		return f.run(0)
	}
	if got := at(7, 14, 49); len(got) != 0 {
		t.Fatal("early:", got)
	}
	if got := at(7, 14, 50); !slices.Equal(got, []string{"⏰ Reminder: Stretch, at 15:00 @ mat"}) {
		t.Fatal(got)
	}
	if got := at(7, 14, 51); len(got) != 0 {
		t.Fatal("twice:", got)
	}
	// Off on Tuesday, and moved on Wednesday.
	if got := f.do(t, "calendar_cancel", `{"id":"`+uid+`","occurrence":"2027-06-08","reason":"r"}`); !strings.Contains(got, "that date only") {
		t.Fatal(got)
	}
	if got := f.do(t, "calendar_change", `{"id":"`+uid+`","occurrence":"2027-06-09","start":"2027-06-09 18:00"}`); !strings.Contains(got, "that one only") {
		t.Fatal(got)
	}
	if got := f.do(t, "calendar_cancel", `{"id":"`+uid+`","occurrence":"2027-06-08","reason":"r"}`); !strings.Contains(got, "does not take place") {
		t.Fatal(got)
	}
	if got := f.do(t, "calendar_list", `{"from":"2027-06-07","to":"2027-06-10"}`); strings.Count(got, "Stretch") != 3 || !strings.Contains(got, "Wed 2027-06-09 18:00") || !strings.Contains(got, "repeats FREQ=DAILY, reminder 10 min before]") {
		t.Fatal(got)
	}
	if got := at(8, 23, 0); len(got) != 0 {
		t.Fatal(got)
	}
	if got := at(9, 17, 50); len(got) != 1 {
		t.Fatal(got)
	}
	// Not running for days: one, marked late.
	if got := at(14, 9, 0); len(got) != 1 || !strings.Contains(got[0], "(was due Sun 2027-06-13 14:50)") {
		t.Fatal(got)
	}
	next, err := f.Reminders()
	if err != nil || len(next) != 1 || next[0].At.Format(stamp) != "Mon 2027-06-14 14:50" {
		t.Fatal(next, err)
	}
	// Forgetting the event takes the moved one, and what was sent about them.
	if _, err := f.Forget(uid); err != nil {
		t.Fatal(err)
	}
	if got := f.texts(t); strings.Contains(got, "Stretch") || len(f.events(t)) != 0 || len(f.timers(t)) != 0 {
		t.Fatal(got, f.events(t), f.timers(t))
	}
}

func TestEventReminderLimits(t *testing.T) {
	f := setup(t)
	withWeb(t, f)
	for arguments, want := range map[string]string{
		`{"title":"a","start":"2027-06-07 12:30","calendar":"own","remind_before":60}`:                           "has passed",
		`{"title":"a","start":"2027-06-08","calendar":"own","remind_before":0}`:                                  "start time",
		`{"title":"a","start":"2027-06-08 09:00","calendar":"own","repeat":"FREQ=HOURLY"}`:                       "daily at most",
		`{"title":"a","start":"2027-06-08 09:00","calendar":"own","repeat":"FREQ=WEEKLY;BYDAY=MO"}`:              "first date",
		`{"title":"a","start":"2027-06-08 09:00","calendar":"own","repeat":"FREQ=DAILY","remind_before":900000}`: "at most",
	} {
		if got := f.do(t, "calendar_add", arguments); !strings.HasPrefix(got, "error: ") || !strings.Contains(got, want) {
			t.Errorf("%s: %s", arguments, got)
		}
	}
	f.chat.then(call("web_search", args(`{"query":"q"}`)))
	if got := f.do(t, "calendar_add", `{"title":"a","start":"2027-06-08 09:00","calendar":"own","repeat":"FREQ=DAILY"}`); !strings.Contains(got, "cannot repeat") {
		t.Fatal(got)
	}
	if len(f.events(t)) != 0 {
		t.Fatal(f.events(t))
	}
}

func TestChangingWhatRepeats(t *testing.T) {
	f := setup(t)
	f.do(t, "calendar_add", `{"title":"Standup","start":"2027-06-14 09:00","end":"2027-06-14 09:15","calendar":"own","repeat":"FREQ=WEEKLY;BYDAY=MO"}`)
	uid := f.events(t)[0].UID
	f.show(t, `{"title":"standup","event_start":"2027-06-21 09:00","until":"2027-06-08 11:00"}`)
	f.do(t, "calendar_change", `{"id":"`+uid+`","start":"2027-06-14 10:00","remind_before":5}`)
	e := f.events(t)[0]
	if e.UID != uid || !strings.HasPrefix(e.End, "2027-06-14T10:15") || e.Repeat != "FREQ=WEEKLY;BYDAY=MO" || !e.Remind || e.Lead != 5 {
		t.Fatalf("%+v", e)
	}
	cards, err := f.Cards()
	if err != nil || len(cards) != 1 || cards[0].At.Format(stamp) != "Mon 2027-06-21 10:00" {
		t.Fatal(cards, err)
	}
	// A cleanup lists it once, and cannot drop it.
	f.tidy.then(say(`{"remove":[{"id":"` + uid + `","reason":"off"}]}`))
	if _, err := f.Cleanup(t.Context(), "asked"); err != nil {
		t.Fatal(err)
	}
	if input := f.tidy.seen[0].Messages[1].Content; strings.Count(input, "Standup") != 1 {
		t.Fatal(input)
	}
	f.do(t, "calendar_change", `{"id":"`+uid+`","repeat":"none","remind_before":-1}`)
	if e := f.events(t); len(e) != 1 || e[0].Repeat != "" || e[0].Remind {
		t.Fatalf("%+v", e)
	}
	if all, _ := f.Store.Events(); all[0].Retired.IsZero() || len(all) != 3 {
		t.Fatalf("%+v", all)
	}
}
