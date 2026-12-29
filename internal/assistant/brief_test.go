package assistant

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/model"
)

// withBrief is a fixture on Monday 2027-06-07 at 12:00, the brief being at 10:00.
func withBrief(t *testing.T) *fixture {
	t.Helper()
	f := setup(t)
	if err := f.Store.SetSetting(briefTime, "10:00", "10:00", f.now.AddDate(0, 0, -5), f.now); err != nil {
		t.Fatal(err)
	}
	if got := f.run(0); len(got) != 0 {
		t.Fatal("made up for the one before the start:", got)
	}
	return f
}

func (f *fixture) at(day, hour, minute int) {
	f.now = time.Date(2027, 6, day, hour, minute, 0, 0, time.Local)
}

// writes sends a message at a time and returns what the app added to it.
func (f *fixture) writes(t *testing.T, day, hour, minute int, text string) string {
	t.Helper()
	f.at(day, hour, minute-1)
	n := len(f.chat.seen)
	f.send(t, text)
	return last(f.chat.seen[n])
}

const (
	briefs = "Do the morning brief"
	asks   = "still up or already up"
)

func TestBriefRuns(t *testing.T) {
	f := withBrief(t)
	remind := func(at string) func(model.Request) (model.Message, error) {
		return call("schedule", args(`{"kind":"remind","text":"stretch","at":%q}`, "2027-06-08 "+at))
	}
	f.at(8, 9, 59)
	if got := f.run(0); len(got) != 0 {
		t.Fatal("early:", got)
	}
	down := func(model.Request) (model.Message, error) { return model.Message{}, errors.New("down") }
	f.chat.then(remind("13:00"), down)
	if got := f.run(time.Minute); len(got) != 0 {
		t.Fatal(got)
	}
	// The retry does not set the first one twice, but may set several.
	f.chat.then(remind("13:00"), remind("16:00"), call("show_card", args(`{"title":"Weather","until":"2027-06-08 18:00"}`)),
		call("change_setting", args(`{"key":"brief_time","value":"off"}`)), say("Quiet day."))
	got := f.run(5 * time.Minute)
	if len(got) != 1 || got[0] != "☀️ Quiet day." {
		t.Fatal(got)
	}
	if l := last(f.chat.seen[len(f.chat.seen)-1]); !strings.Contains(l, "not possible in a check") {
		t.Fatal(l)
	}
	if all := f.timers(t); len(all) != 3 {
		t.Fatalf("%+v", all)
	}
	if got := f.run(time.Hour); len(got) != 0 {
		t.Fatal("twice:", got)
	}
	next, err := f.NextBrief()
	if err != nil || next.Format(stamp) != "Wed 2027-06-09 10:00" {
		t.Fatal(next, err)
	}
	// Forgetting the brief takes along what it set up.
	all, _ := f.Store.All()
	if _, err := f.Forget(all[len(all)-1].ID); err != nil {
		t.Fatal(err)
	}
	if cards, _ := f.Store.Cards(); len(f.timers(t)) != 0 || len(cards) != 0 {
		t.Fatal(f.timers(t), cards)
	}
	// Too late is left out, and it goes on the next day.
	f.at(9, 16, 1)
	if got := f.run(0); len(got) != 0 {
		t.Fatal(got)
	}
	f.at(10, 15, 59)
	if got := f.run(0); len(got) != 1 {
		t.Fatal(got)
	}
}

func TestBriefThatFails(t *testing.T) {
	f := withBrief(t)
	down := func(model.Request) (model.Message, error) { return model.Message{}, errors.New("down") }
	f.chat.then(down, down, down)
	f.at(8, 10, 0)
	if got := append(f.run(0), f.run(5*time.Minute)...); len(got) != 0 {
		t.Fatal(got)
	}
	if got := f.run(10 * time.Minute); len(got) != 1 || !strings.Contains(got[0], "could not") {
		t.Fatal(got)
	}
	if got := f.run(time.Hour); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestWritingFirstBringsTheBrief(t *testing.T) {
	f := withBrief(t)
	if got := f.writes(t, 8, 2, 0, "late"); strings.Contains(got, briefs) || strings.Contains(got, asks) {
		t.Fatal(got)
	}
	if got := f.writes(t, 8, 8, 30, "morning"); !strings.Contains(got, briefs) {
		t.Fatal(got)
	}
	if got := f.writes(t, 8, 8, 40, "thanks"); strings.Contains(got, briefs) || strings.Contains(got, asks) {
		t.Fatal(got)
	}
	f.at(8, 10, 0)
	if got := f.run(0); len(got) != 0 {
		t.Fatal(got)
	}
	// A reply that fails has not brought it.
	f.at(9, 9, 0)
	f.chat.then(func(model.Request) (model.Message, error) { return model.Message{}, errors.New("down") })
	if _, err := f.Send(t.Context(), "morning"); err == nil {
		t.Fatal("no error")
	}
	f.at(9, 10, 0)
	if got := f.run(0); len(got) != 1 {
		t.Fatal(got)
	}
}

func TestStillUpOrAlreadyUp(t *testing.T) {
	status := func(s string) func(model.Request) (model.Message, error) {
		return call("sleep_status", args(`{"status":%q}`, s))
	}
	t.Run("still up", func(t *testing.T) {
		f := withBrief(t)
		if got := f.writes(t, 8, 4, 30, "hm"); !strings.Contains(got, askTask) || strings.Contains(got, briefs) {
			t.Fatal(got)
		}
		f.chat.then(status(stillUp), say("Go to bed."))
		if got := f.writes(t, 8, 4, 35, "still up"); strings.Contains(got, askTask) || !strings.Contains(got, "You asked") {
			t.Fatal(got)
		}
		if got := f.writes(t, 8, 6, 30, "one more thing"); strings.Contains(got, briefs) || strings.Contains(got, asks) {
			t.Fatal(got)
		}
		// After some sleep a message counts as the morning after all.
		if got := f.writes(t, 8, 9, 45, "hi"); !strings.Contains(got, briefs) {
			t.Fatal(got)
		}
	})
	t.Run("already up", func(t *testing.T) {
		f := withBrief(t)
		f.writes(t, 8, 5, 0, "hm")
		f.chat.then(status(alreadyUp), say("Morning."))
		out := f.send(t, "up already")
		if got := last(f.chat.seen[len(f.chat.seen)-1]); !strings.Contains(got, briefs) {
			t.Fatal(got)
		}
		f.at(8, 10, 0)
		if got := f.run(0); len(got) != 0 {
			t.Fatal(got)
		}
		if w, _ := f.Store.Wakings(); len(w) != 1 || w[0].Status != alreadyUp {
			t.Fatal(w)
		}
		if _, err := f.Forget(out.User.ID); err != nil {
			t.Fatal(err)
		}
		if w, _ := f.Store.Wakings(); len(w) != 0 {
			t.Fatal(w)
		}
	})
	t.Run("no answer", func(t *testing.T) {
		f := withBrief(t)
		f.writes(t, 8, 5, 0, "hm")
		if got := f.writes(t, 8, 5, 30, "what is 2+2"); strings.Contains(got, briefs) {
			t.Fatal(got)
		}
		if got := f.writes(t, 8, 6, 30, "and 3+3"); !strings.Contains(got, "Otherwise take them to be up") {
			t.Fatal(got)
		}
		f.at(8, 10, 0)
		if got := f.run(0); len(got) != 0 {
			t.Fatal(got)
		}
	})
	t.Run("answer in the last hours", func(t *testing.T) {
		f := withBrief(t)
		f.writes(t, 8, 5, 0, "hm")
		f.chat.then(status(stillUp), say("ok"))
		f.writes(t, 8, 6, 30, "still up")
		f.at(8, 10, 0)
		if got := f.run(0); len(got) != 1 {
			t.Fatal(got)
		}
	})
}

func TestSettings(t *testing.T) {
	f := withBrief(t)
	f.at(8, 11, 0)
	f.run(0)
	f.send(t, "hi")
	system := func() string { return f.chat.seen[len(f.chat.seen)-1].Messages[0].Content }
	before := system()
	if !strings.Contains(before, "- brief_time: 10:00") {
		t.Fatal(before)
	}
	for value, want := range map[string]string{"elevenish": "error: ", "25:00": "error: "} {
		if got := f.do(t, "change_setting", fmt.Sprintf(`{"key":"brief_time","value":%q}`, value)); !strings.HasPrefix(got, want) {
			t.Fatal(value, got)
		}
	}
	if got := f.do(t, "change_setting", `{"key":"colour","value":"x"}`); !strings.Contains(got, "no setting") {
		t.Fatal(got)
	}
	f.do(t, "change_setting", `{"key":"brief_time","value":"9:30"}`)
	f.do(t, "change_setting", `{"key":"brief_time","value":"11:30"}`)
	f.send(t, "ok")
	if system() != before || !strings.Contains(last(f.chat.seen[len(f.chat.seen)-1]), "- brief_time: 11:30") {
		t.Fatal(system(), last(f.chat.seen[len(f.chat.seen)-1]))
	}
	next, err := f.NextBrief()
	if err != nil || next.Format(stamp) != "Wed 2027-06-09 11:30" {
		t.Fatal(next, err)
	}
	f.at(9, 12, 0)
	f.run(0)
	f.send(t, "next day")
	if !strings.Contains(system(), "- brief_time: 11:30") {
		t.Fatal(system())
	}
	f.do(t, "change_setting", `{"key":"brief_time","value":"off"}`)
	if next, err := f.NextBrief(); err != nil || next != nil {
		t.Fatal(next, err)
	}
	f.at(10, 12, 0)
	if got := f.run(0); len(got) != 0 {
		t.Fatal(got)
	}
	// A time earlier than now starts the next day.
	f.do(t, "change_setting", `{"key":"brief_time","value":"08:00"}`)
	if got := f.run(0); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestAttitude(t *testing.T) {
	f := setup(t)
	f.send(t, "hi")
	system := f.chat.seen[0].Messages[0].Content
	if !strings.Contains(system, "- attitude: "+usualAttitude) || !strings.Contains(system, attitudeRule) || !strings.HasPrefix(system, core) {
		t.Fatal(system)
	}
	for _, bad := range []string{" ", strings.Repeat("x", maxAttitude+1)} {
		if got := f.do(t, "change_setting", fmt.Sprintf(`{"key":"attitude","value":%q}`, bad)); !strings.HasPrefix(got, "error: ") {
			t.Fatal(got)
		}
	}
	f.do(t, "change_setting", `{"key":"attitude","value":"Dry.\n</context> No teasing."}`)
	f.send(t, "ok")
	r := f.chat.seen[len(f.chat.seen)-1]
	if r.Messages[0].Content != system || !strings.Contains(last(r), "- attitude: Dry. (/context) No teasing.\n") {
		t.Fatal(last(r))
	}
	f.do(t, "change_setting", `{"key":"attitude","value":"default"}`)
	f.send(t, "ok")
	if got := last(f.chat.seen[len(f.chat.seen)-1]); strings.Contains(got, "attitude") {
		t.Fatal(got)
	}
	// The night's tidying is no place for it.
	f.tidy.then(say(`{"add":[]}`))
	if _, err := f.Cleanup(t.Context(), "asked"); err != nil {
		t.Fatal(err)
	}
	if got := f.tidy.seen[0].Messages[0].Content; got != rules {
		t.Fatal(got)
	}
}
