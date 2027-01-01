package assistant

import (
	"errors"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/model"
)

func down(model.Request) (model.Message, error) { return model.Message{}, errors.New("down") }

func (f *fixture) waiting(t *testing.T) Waiting {
	t.Helper()
	w, err := f.Waiting()
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestRetry(t *testing.T) {
	f := setup(t)
	f.chat.then(down, call("remember", args(`{"text":"Likes tea.","kind":"fact"}`)), down, say("Noted."))
	out, err := f.Send(t.Context(), "I like tea")
	if err == nil || out.User == nil {
		t.Fatal(out, err)
	}
	id := out.User.ID
	if w := f.waiting(t); w.Unanswered != id || w.Started || w.Answering {
		t.Fatalf("%+v", w)
	}
	if _, err := f.Retry(t.Context(), "other"); !errors.Is(err, ErrNoRetry) {
		t.Fatal(err)
	}
	// The second attempt gets halfway, and a reminder comes in between.
	if _, err := f.Retry(t.Context(), id); err == nil {
		t.Fatal("it was down")
	}
	if w := f.waiting(t); w.Unanswered != id || !w.Started {
		t.Fatalf("%+v", w)
	}
	if _, err := f.Store.AppendReply("Reminder", "", f.now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Hour)
	if out, err = f.Retry(t.Context(), id); err != nil || out.Reply == nil || out.Reply.Content != "Noted." {
		t.Fatal(out, err)
	}
	sent := f.chat.seen[len(f.chat.seen)-1].Messages
	var all strings.Builder
	for _, m := range sent {
		all.WriteString(m.Content)
	}
	if !strings.Contains(all.String(), "already used: remember") || sent[len(sent)-1].Role != "user" {
		t.Fatal(sent)
	}
	if n, _ := f.Store.Count(); n != 3 || f.waiting(t).Unanswered != "" {
		t.Fatal(n)
	}
	if _, err := f.Retry(t.Context(), id); !errors.Is(err, ErrNoRetry) {
		t.Fatal("answered twice", err)
	}
}

func TestSentTwice(t *testing.T) {
	f := setup(t)
	for range 2 {
		if out, err := f.SendOnce(t.Context(), "k1", "hello"); err != nil || out.User == nil || out.User.Content != "hello" {
			t.Fatal(out, err)
		}
	}
	if n, _ := f.Store.Count(); n != 2 || len(f.chat.seen) != 1 {
		t.Fatal(n, len(f.chat.seen))
	}
	// It arrived but got no reply: sending it again is a retry.
	f.now = f.now.Add(time.Minute)
	f.chat.then(down, say("here"))
	if _, err := f.SendOnce(t.Context(), "k2", "again"); err == nil {
		t.Fatal("it was down")
	}
	if out, err := f.SendOnce(t.Context(), "k2", "again"); err != nil || out.Reply == nil || out.Reply.Content != "here" {
		t.Fatal(out, err)
	}
	if n, _ := f.Store.Count(); n != 4 {
		t.Fatal(n)
	}
	if got := strings.Join(f.waiting(t).Received, ","); got != "k1,k2" {
		t.Fatal(got)
	}
	// What is forgotten cannot be answered.
	f.now = f.now.Add(time.Minute)
	f.chat.then(down)
	out, _ := f.Send(t.Context(), "secret plan")
	if _, err := f.Forget(out.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Retry(t.Context(), out.User.ID); !errors.Is(err, ErrNoRetry) {
		t.Fatal(err)
	}
}
