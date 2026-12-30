package assistant

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/model"
	"tuesdaisy/internal/store"
)

func (f *fixture) timers(t *testing.T) []store.Trigger {
	t.Helper()
	all, err := f.Store.Triggers()
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// run lets time pass and runs what is due, returning what was sent.
func (f *fixture) run(d time.Duration) []string {
	var sent []string
	f.Notify = func(_ context.Context, text string) { sent = append(sent, text) }
	f.now = f.now.Add(d)
	f.RunDue(context.Background())
	return sent
}

func TestReminder(t *testing.T) {
	f := setup(t)
	f.chat.then(
		call("schedule", args(`{"kind":"remind","text":"Call Lena","in_minutes":30}`)),
		call("schedule", args(`{"kind":"remind","text":"past","at":"2027-06-07 09:00"}`)),
		call("schedule", args(`{"kind":"remind","text":"both","at":"2027-06-08 09:00","in_minutes":5}`)),
		say("set"))
	f.send(t, "remind me to call Lena in half an hour")
	all := f.timers(t)
	if len(all) != 1 || all[0].Status != store.Pending {
		t.Fatalf("%+v", all)
	}
	for i, want := range []string{"has passed", "either"} {
		if got := last(f.chat.seen[i+2]); !strings.Contains(got, want) {
			t.Error(got)
		}
	}
	asked := len(f.chat.seen)
	if got := f.run(29 * time.Minute); len(got) != 0 {
		t.Fatal("early:", got)
	}
	got := f.run(time.Minute)
	if len(got) != 1 || got[0] != "⏰ Reminder: Call Lena" || len(f.chat.seen) != asked {
		t.Fatal(got)
	}
	if done := f.timers(t)[0]; done.Status != store.Done || done.Result == "" {
		t.Fatalf("%+v", done)
	}
	if got := f.run(time.Hour); len(got) != 0 {
		t.Fatal("twice:", got)
	}
	// The model sees what was sent, and a later one says it is late.
	f.send(t, "ok")
	if m := f.chat.seen[len(f.chat.seen)-1].Messages; !strings.Contains(m[len(m)-2].Content, "Reminder: Call Lena") {
		t.Fatalf("%+v", m)
	}
	f.chat.then(call("schedule", args(`{"kind":"remind","text":"x","in_minutes":1}`)), say("set"))
	f.send(t, "again")
	if got := f.run(time.Hour); len(got) != 1 || !strings.Contains(got[0], "(was due ") {
		t.Fatal(got)
	}
}

func TestCheck(t *testing.T) {
	f := setup(t)
	f.chat.then(call("schedule", args(`{"kind":"check","text":"Did the plumber come?","in_minutes":10}`)), say("will do"))
	f.send(t, "check on the plumber")
	system := f.chat.seen[0].Messages[0].Content

	f.chat.then(
		call("remember", args(`{"text":"x","kind":"fact"}`)),
		call("calendar_add", args(`{"title":"a","start":"2027-06-09","calendar":"shared"}`)),
		call("schedule", args(`{"kind":"check","text":"Ask again","in_minutes":10}`)),
		call("schedule", args(`{"kind":"remind","text":"second","in_minutes":10}`)),
		say("Not yet."))
	asked := len(f.chat.seen)
	got := f.run(10 * time.Minute)
	if len(got) != 1 || got[0] != "⏰ Check: Did the plumber come?\n\nNot yet.\n\n1 proposal waits for your tap." {
		t.Fatal(got)
	}
	first := f.chat.seen[asked]
	if first.Messages[0].Content != system {
		t.Fatal("a check must use the day's system prompt")
	}
	if l := last(first); !strings.Contains(l, "A check you set is due: Did the plumber come?") {
		t.Fatal(l)
	}
	for i, want := range []string{"Proposed as", "added to the shared calendar", "set for", "one follow-up"} {
		if l := last(f.chat.seen[asked+i+1]); !strings.Contains(l, want) {
			t.Errorf("tool %d: %s", i, l)
		}
	}
	all := f.timers(t)
	if len(f.notes(t)) != 0 || len(all) != 2 || all[1].Depth != 1 || all[1].Source != all[0].Source {
		t.Fatalf("%+v", all)
	}
}

func TestFollowUpsEnd(t *testing.T) {
	f := setup(t)
	f.chat.then(call("schedule", args(`{"kind":"check","text":"loop","in_minutes":1}`)), say("ok"))
	f.send(t, "keep checking")
	for range 10 {
		f.chat.then(call("schedule", args(`{"kind":"check","text":"loop","in_minutes":1}`)), say("still"))
		f.run(time.Minute)
		f.chat.steps = nil
	}
	if all := f.timers(t); len(all) != maxDepth+1 {
		t.Fatal(len(all))
	}
}

func TestFailingCheckIsRetriedThenReported(t *testing.T) {
	f := setup(t)
	f.chat.then(call("schedule", args(`{"kind":"check","text":"x","in_minutes":1}`)), say("ok"))
	f.send(t, "check")
	down := func(model.Request) (model.Message, error) { return model.Message{}, errors.New("down") }
	f.chat.then(down, down, down)
	if got := f.run(time.Minute); len(got) != 0 {
		t.Fatal(got)
	}
	if got := f.run(time.Minute); len(got) != 0 || f.timers(t)[0].Attempts != 1 {
		t.Fatal("retried at once:", f.timers(t))
	}
	f.run(5 * time.Minute)
	got := f.run(10 * time.Minute)
	if len(got) != 1 || !strings.Contains(got[0], "could not run") || f.timers(t)[0].Status != store.Failed {
		t.Fatal(got, f.timers(t))
	}
}

func TestRetriedCheckSetsItsFollowUpOnce(t *testing.T) {
	f := setup(t)
	f.chat.then(call("schedule", args(`{"kind":"check","text":"x","in_minutes":1}`)), say("ok"))
	f.send(t, "check")
	follow := call("schedule", args(`{"kind":"check","text":"again","in_minutes":60}`))
	f.chat.then(follow, func(model.Request) (model.Message, error) { return model.Message{}, errors.New("down") })
	f.run(time.Minute)
	if l := last(f.chat.seen[len(f.chat.seen)-2]); strings.Contains(l, "- ["+f.timers(t)[0].ID) {
		t.Fatal("the running check is listed as to come:", l)
	}
	f.chat.then(follow, say("done"))
	if got := f.run(5 * time.Minute); len(got) != 1 || len(f.timers(t)) != 2 {
		t.Fatal(got, f.timers(t))
	}
}

func TestCancelAndForget(t *testing.T) {
	f := setup(t)
	f.chat.then(call("schedule", args(`{"kind":"remind","text":"zebra one","in_minutes":5}`)), say("ok"))
	f.send(t, "one")
	first := f.timers(t)[0].ID
	f.chat.then(call("cancel_timer", args(`{"id":%q}`, first)), say("ok"))
	f.send(t, "never mind")
	if f.timers(t)[0].Status != store.Cancelled || len(f.run(time.Hour)) != 0 {
		t.Fatal(f.timers(t))
	}
	if err := f.Cancel(first); !errors.Is(err, ErrNoTimer) {
		t.Fatal(err)
	}

	// Cancelled while the check runs: nothing is sent.
	f.chat.then(call("schedule", args(`{"kind":"check","text":"y","in_minutes":5}`)), say("ok"))
	f.send(t, "two")
	f.chat.then(func(model.Request) (model.Message, error) {
		return model.Message{Role: "assistant", Content: "late"}, f.Cancel(f.timers(t)[1].ID)
	})
	if got := f.run(time.Hour); len(got) != 0 {
		t.Fatal(got)
	}

	// Forgetting what a timer sent takes the timer with it.
	f.chat.then(call("schedule", args(`{"kind":"remind","text":"zebra two","in_minutes":5}`)), say("ok"))
	f.send(t, "zebra three")
	f.run(time.Hour)
	sent := f.timers(t)[2].Result
	if _, err := f.Forget(sent); err != nil {
		t.Fatal(err)
	}
	if got := f.texts(t); strings.Contains(got, "zebra two") || len(f.timers(t)) != 2 {
		t.Fatal(got, f.timers(t))
	}
	if _, err := f.Forget(first); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(f.texts(t), "one|") || len(f.timers(t)) != 1 {
		t.Fatal(f.texts(t), f.timers(t))
	}
}
