package assistant

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"tuesdaisy/internal/model"
)

func TestLimit(t *testing.T) {
	for _, one := range []struct {
		at     float64
		window int64
		want   int
	}{
		{0, 1_000_000, 200_000}, {0, 200_000, 160_000}, {0, 0, 102_400},
		{0.5, 1_000_000, 500_000}, {1, 100_000, 80_000}, {50_000, 1_000_000, 50_000}, {900_000, 1_000_000, 800_000},
	} {
		a := &Assistant{TidyAt: one.at}
		a.window.Store(one.window)
		if got := a.limit(); got != one.want {
			t.Error(one, got)
		}
	}
	a := &Assistant{TidyAt: 10_000}
	a.measure(3000, 4000)
	if got := a.budget(); got != 4*8000 {
		t.Error(got)
	}
	a.measure(50_000, 0) // never nothing left for the log
	if got := a.budget(); got != 10_000 {
		t.Error(got)
	}
}

func TestReadWindow(t *testing.T) {
	f := setup(t)
	asked, err := 0, errors.New("down")
	f.Window = func(context.Context) (int, error) { asked++; return 300_000, err }
	f.readWindow(t.Context())
	f.readWindow(t.Context())
	if asked != 1 || f.window.Load() != 0 {
		t.Fatal(asked)
	}
	f.now, err = f.now.AddDate(0, 0, 1), nil
	f.readWindow(t.Context())
	f.readWindow(t.Context())
	if asked != 2 || f.window.Load() != 300_000 {
		t.Fatal(asked)
	}
}

func TestTooLargeForTheModel(t *testing.T) {
	f := setup(t)
	for i := range 4 {
		f.send(t, fmt.Sprintf("%d %s", i, strings.Repeat("x", 200)))
	}
	full := func(model.Request) (model.Message, error) { return model.Message{}, model.ErrWindow }
	f.tidy.then(say(`{"add":[]}`))
	f.chat.then(full, say("made it"))
	if out := f.send(t, "and now?"); out.Reply == nil || out.Reply.Content != "made it" {
		t.Fatal(out)
	}
	seen := f.chat.seen
	if a, b := len(seen[len(seen)-2].Messages), len(seen[len(seen)-1].Messages); b >= a {
		t.Fatal("nothing was left out", a, b)
	}
	if !strings.Contains(last(seen[len(seen)-1]), "and now?") {
		t.Fatal("the question is gone")
	}
	// What was done is not done again.
	f.chat.then(call("remember", args(`{"text":"Likes tea.","kind":"fact"}`)), full)
	if _, err := f.Send(t.Context(), "I like tea"); !errors.Is(err, model.ErrWindow) || len(f.notes(t)) != 1 {
		t.Fatal(err, f.notes(t))
	}
}
