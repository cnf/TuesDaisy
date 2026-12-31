package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/archive"
	"tuesdaisy/internal/model"
	"tuesdaisy/internal/store"
)

// script is a model that does what the test says, one step per request.
type script struct {
	t     *testing.T
	steps []func(model.Request) (model.Message, error)
	seen  []model.Request
}

func (s *script) Reply(_ context.Context, r model.Request) (model.Message, error) {
	s.seen = append(s.seen, r)
	if len(s.steps) == 0 {
		return model.Message{Role: "assistant", Content: "ok"}, nil
	}
	step := s.steps[0]
	s.steps = s.steps[1:]
	return step(r)
}

func (s *script) then(steps ...func(model.Request) (model.Message, error)) {
	s.steps = append(s.steps, steps...)
}

func say(text string) func(model.Request) (model.Message, error) {
	return func(model.Request) (model.Message, error) {
		return model.Message{Role: "assistant", Content: text}, nil
	}
}

func call(name string, args func(model.Request) string) func(model.Request) (model.Message, error) {
	return func(r model.Request) (model.Message, error) {
		var c model.ToolCall
		c.ID, c.Type = "1", "function"
		c.Function.Name, c.Function.Arguments = name, args(r)
		return model.Message{Role: "assistant", ToolCalls: []model.ToolCall{c}}, nil
	}
}

func args(format string, a ...any) func(model.Request) string {
	return func(model.Request) string { return fmt.Sprintf(format, a...) }
}

type fixture struct {
	*Assistant
	chat, tidy *script
	now        time.Time
	dir        string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f := &fixture{chat: &script{t: t}, tidy: &script{t: t}, now: time.Date(2027, 6, 7, 12, 0, 0, 0, time.Local), dir: dir}
	f.Assistant = &Assistant{
		Store:   db,
		Archive: &archive.Archive{Store: db, Dir: filepath.Join(dir, "backups"), Journal: filepath.Join(dir, "forget.jsonl")},
		Chat:    f.chat, Tidy: f.tidy, ContextChars: 10000,
		Now: func() time.Time { return f.now.In(f.Zone()) },
	}
	// Tests that are not about the morning go by without a brief.
	if err := db.SetSetting("brief_time", "off", "off", f.now, f.now); err != nil {
		t.Fatal(err)
	}
	return f
}

// change connects other things.
func (f *fixture) change(with func(*Connections)) {
	links := *f.Connected()
	with(&links)
	f.Connect(links)
}

func (f *fixture) send(t *testing.T, text string) Exchange {
	t.Helper()
	f.now = f.now.Add(time.Minute)
	out, err := f.Send(context.Background(), text)
	if err != nil {
		t.Fatal(err)
	}
	f.Wait()
	return out
}

func (f *fixture) notes(t *testing.T) []store.Note {
	t.Helper()
	n, err := f.Store.Active(Today(f.now))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func (f *fixture) texts(t *testing.T) string {
	t.Helper()
	all, err := f.Store.All()
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, m := range all {
		b.WriteString(m.Content + "|")
	}
	return b.String()
}

func last(r model.Request) string { return r.Messages[len(r.Messages)-1].Content }

func TestRememberReplaceDrop(t *testing.T) {
	f := setup(t)
	f.chat.then(call("remember", args(`{"text":"Works from home on Fridays.","kind":"fact"}`)), say("Noted."))
	out := f.send(t, "I work from home on Fridays")
	first := f.notes(t)
	if len(first) != 1 || first[0].Source != out.User.ID || out.Reply.Content != "Noted." {
		t.Fatalf("%+v", first)
	}
	f.chat.then(call("remember", args(`{"text":"Works from home on Thursdays.","kind":"fact","replaces":%q}`, first[0].ID)), say("Updated."))
	f.send(t, "it is Thursday now")
	if got := last(f.chat.seen[2]); !strings.Contains(got, "Fridays") || !strings.Contains(got, first[0].ID) {
		t.Fatal("note not in the prompt:", got)
	}
	second := f.notes(t)
	if len(second) != 1 || !strings.Contains(second[0].Text, "Thursdays") {
		t.Fatalf("%+v", second)
	}
	f.chat.then(call("drop_note", args(`{"id":%q,"reason":"no longer"}`, second[0].ID)), say("Dropped."))
	f.send(t, "no fixed day any more")
	if all, _ := f.Store.Notes(); len(f.notes(t)) != 0 || len(all) != 2 {
		t.Fatal("history lost or note still in view", all)
	}
}

func TestReplyKeepsTheModelThatWroteIt(t *testing.T) {
	f := setup(t)
	by := func(model_ string, step func(model.Request) (model.Message, error)) func(model.Request) (model.Message, error) {
		return func(r model.Request) (model.Message, error) {
			m, err := step(r)
			m.Model = model_
			return m, err
		}
	}
	f.chat.then(by("first", call("search_log", args(`{"query":"x"}`))), by("second", say("done")))
	f.send(t, "hi")
	all, err := f.Store.All()
	if err != nil || all[0].Model != "" || all[1].Model != "second" {
		t.Fatal(all, err)
	}
}

func TestSystemPromptHoldsStillForADay(t *testing.T) {
	f := setup(t)
	system := func() string { return f.chat.seen[len(f.chat.seen)-1].Messages[0].Content }
	newest := func() string { return last(f.chat.seen[len(f.chat.seen)-1]) }
	f.chat.then(call("remember", args(`{"text":"Likes tea.","kind":"fact"}`)), say("ok"))
	f.send(t, "I like tea")
	tea := f.notes(t)[0]

	f.now = time.Date(2027, 6, 8, 9, 0, 0, 0, time.Local)
	f.send(t, "morning")
	morning := system()
	if !strings.Contains(morning, "Likes tea.") || strings.Contains(newest(), "<context") {
		t.Fatal(morning, newest())
	}
	f.chat.then(call("remember", args(`{"text":"Likes coffee.","kind":"fact","replaces":%q}`, tea.ID)), say("ok"))
	f.send(t, "coffee now")
	f.send(t, "and")
	if system() != morning {
		t.Fatal("system prompt changed during the day:", system())
	}
	if got := newest(); !strings.Contains(got, "Likes coffee.") || !strings.Contains(got, "ignore: "+tea.ID) || !strings.HasSuffix(got, "] and") {
		t.Fatal(got)
	}
	if strings.Contains(f.texts(t), "<context") {
		t.Fatal("context block reached the log")
	}

	f.now = time.Date(2027, 6, 9, 9, 0, 0, 0, time.Local)
	f.send(t, "next day")
	if !strings.Contains(system(), "Likes coffee.") || strings.Contains(system(), "Likes tea.") || strings.Contains(newest(), "<context") {
		t.Fatal(system(), newest())
	}
}

func (f *fixture) events(t *testing.T) []store.Event {
	t.Helper()
	e, err := f.Store.LiveEvents()
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestCalendarTools(t *testing.T) {
	f := setup(t)
	f.chat.then(
		call("calendar_add", args(`{"title":"Dentist","start":"2027-06-09 09:00","end":"2027-06-09 09:30","calendar":"shared"}`)),
		call("calendar_add", args(`{"title":"Swim","start":"2027-06-07","calendar":"own","tentative":true}`)),
		say("ok"))
	f.send(t, "dentist wednesday, might swim today")
	system := f.chat.seen[0].Messages[0].Content
	events := f.events(t)
	if len(events) != 2 || events[0].Calendar != "shared" || !events[1].Tentative || events[1].End != "2027-06-07" {
		t.Fatalf("%+v", events)
	}
	dentist := events[0].UID

	f.chat.then(call("calendar_change", args(`{"id":%q,"start":"2027-06-10 11:00"}`, dentist)), say("moved"))
	f.send(t, "moved to thursday 11")
	seen := f.chat.seen[len(f.chat.seen)-2]
	if got := last(seen); !strings.Contains(got, "Wed 2027-06-09 09:00-09:30: Dentist ["+dentist+", shared]") || !strings.Contains(got, "Swim (tentative)") {
		t.Fatal("agenda:", got)
	}
	if seen.Messages[0].Content != system {
		t.Fatal("the agenda must not change the system prompt")
	}
	moved := f.events(t)[1]
	if moved.UID != dentist || moved.Calendar != "shared" || !strings.HasPrefix(moved.Start, "2027-06-10T11:00") || !strings.HasPrefix(moved.End, "2027-06-10T11:30") {
		t.Fatalf("%+v", moved)
	}
	if all, _ := f.Store.Events(); len(all) != 3 {
		t.Fatal("history lost")
	}

	f.chat.then(
		call("calendar_list", args(`{"from":"2027-06-10","to":"2027-06-10"}`)),
		call("calendar_add", args(`{"title":"Bad","start":"tomorrow","calendar":"own"}`)),
		call("calendar_cancel", args(`{"id":%q,"reason":"r"}`, events[1].UID)),
		say("done"))
	f.send(t, "what is on thursday, and no swim")
	n := len(f.chat.seen)
	if got := last(f.chat.seen[n-3]); !strings.Contains(got, "Dentist") || strings.Contains(got, "Swim") {
		t.Fatal("list:", got)
	}
	if got := last(f.chat.seen[n-2]); !strings.HasPrefix(got, "error: start:") {
		t.Fatal(got)
	}
	if len(f.events(t)) != 1 {
		t.Fatalf("%+v", f.events(t))
	}

	// Forgetting an event takes all its versions and the messages behind them.
	if _, err := f.Forget(dentist); err != nil {
		t.Fatal(err)
	}
	all, _ := f.Store.Events()
	for _, e := range all {
		if e.UID == dentist {
			t.Fatal("left behind", e)
		}
	}
	if strings.Contains(f.texts(t), "moved to thursday") {
		t.Fatal(f.texts(t))
	}
}

func TestUnknownEndIsNotInvented(t *testing.T) {
	f := setup(t)
	f.chat.then(call("calendar_add", args(`{"title":"Dentist","start":"2027-06-09 09:00","calendar":"own"}`)), say("ok"))
	f.send(t, "dentist wednesday at 9")
	id := f.events(t)[0].UID
	f.chat.then(call("calendar_change", args(`{"id":%q,"start":"2027-06-10 11:00"}`, id)), say("moved"))
	f.send(t, "moved to thursday 11")
	f.send(t, "when is it")
	if got := last(f.chat.seen[len(f.chat.seen)-1]); !strings.Contains(got, "Thu 2027-06-10 11:00 (end not known): Dentist") {
		t.Fatal(got)
	}
}

func TestCleanupKeepsDatesInTheCalendar(t *testing.T) {
	f := setup(t)
	f.chat.then(call("calendar_add", args(`{"title":"Lisbon","start":"2027-07-01","calendar":"own"}`)), say("ok"))
	f.send(t, "Lisbon in July, and Lena visits the 19th")
	trip := f.events(t)[0].UID
	f.tidy.then(say(fmt.Sprintf(`{"events":[
		{"title":"Lena visits","start":"2027-06-19","end":null,"source":"m1"},
		{"title":"lisbon","start":"2027-07-01"},
		{"title":"Vague","start":"soon"}],
		"remove":[{"id":%q,"reason":"off"}]}`, trip)))
	done, err := f.Cleanup(context.Background(), "asked")
	if err != nil || done[0].Added != 1 || done[0].Removed != 1 {
		t.Fatal(done, err)
	}
	events := f.events(t)
	if len(events) != 1 || events[0].Title != "Lena visits" || events[0].Calendar != "own" || events[0].Source == "" {
		t.Fatalf("%+v", events)
	}
	if input := f.tidy.seen[0].Messages[1].Content; !strings.Contains(input, "Lisbon ["+trip+", own]") {
		t.Fatal(input)
	}
}

func TestToolErrorsGoBackToTheModel(t *testing.T) {
	f := setup(t)
	f.chat.then(
		call("remember", args(`{"text":"x","kind":"fact","until":"August"}`)),
		call("drop_note", args(`{"id":"nope","reason":"r"}`)),
		call("nonsense", args(`{}`)),
		say("sorry"))
	f.send(t, "hi")
	for i, want := range []string{"yyyy-mm-dd", "no note", "no tool"} {
		if got := last(f.chat.seen[i+1]); !strings.HasPrefix(got, "error: ") || !strings.Contains(got, want) {
			t.Errorf("round %d: %q", i, got)
		}
	}
}

func TestTextBeforeToolCallIsNotLost(t *testing.T) {
	f := setup(t)
	f.chat.then(func(r model.Request) (model.Message, error) {
		m, _ := call("remember", args(`{"text":"Has a cat.","kind":"fact"}`))(r)
		m.Content = "Nice, a cat."
		return m, nil
	}, func(model.Request) (model.Message, error) { return model.Message{}, model.ErrEmpty })
	if out := f.send(t, "I have a cat"); out.Reply.Content != "Nice, a cat." {
		t.Fatal(out.Reply.Content)
	}
}

func TestEndlessToolCalls(t *testing.T) {
	f := setup(t)
	for range maxRounds {
		f.chat.then(call("search_log", args(`{"query":"x"}`)))
	}
	if _, err := f.Send(context.Background(), "hi"); err == nil {
		t.Fatal("no error")
	}
	if !f.chat.seen[maxRounds-1].NoTools {
		t.Fatal("tools still allowed on the last round")
	}
}

var ref = regexp.MustCompile(`\| (m\d+) \| user\]`)

func TestSearchAndForget(t *testing.T) {
	f := setup(t)
	f.send(t, "unrelated")
	f.chat.then(say("Noted the zebra."))
	secret := f.send(t, "my zebra secret")
	f.chat.then(call("remember", args(`{"text":"Has a zebra.","kind":"fact"}`)), say("ok"))
	f.send(t, "please note the striped horse")
	note := f.notes(t)[0]
	if _, err := f.Archive.Backup(f.now); err != nil {
		t.Fatal(err)
	}
	backups, _ := filepath.Glob(filepath.Join(f.dir, "backups", "backup-*.jsonl"))

	var found string
	f.chat.then(
		call("search_log", args(`{"query":"zebra secret"}`)),
		call("forget", func(r model.Request) string {
			found = last(r)
			return fmt.Sprintf(`{"items":[%q,%q]}`, ref.FindStringSubmatch(found)[1], note.ID)
		}),
		say("Done."))
	out := f.send(t, "forget that")
	if strings.Contains(found, "forget that") || !strings.Contains(found, "my zebra secret") {
		t.Fatal("search result:", found)
	}
	// The secret and its reply, the note and the exchange it came from.
	if out.Forgot.Messages != 4 || out.Forgot.Notes != 1 {
		t.Fatalf("%+v", out.Forgot)
	}
	if got := f.texts(t); got != "unrelated|ok|forget that|Done.|" {
		t.Fatal(got)
	}

	// An older backup must not bring any of it back.
	g := setup(t)
	g.Archive.Journal = f.Archive.Journal
	snap, err := g.Archive.Restore(backups[0])
	if err != nil || len(snap.Notes) != 0 || len(snap.Messages) != 2 {
		t.Fatal(snap, err)
	}
	if _, err := g.Archive.RestoreOne(backups[0], secret.User.ID); !errors.Is(err, archive.ErrForgotten) {
		t.Fatal(err)
	}
}

func TestForgetIsCapped(t *testing.T) {
	f := setup(t)
	items, _ := json.Marshal(make([]string, maxForget+1))
	f.chat.then(call("forget", args(`{"items":%s}`, items)), say("no"))
	f.send(t, "forget everything")
	if !strings.Contains(last(f.chat.seen[1]), "at most") {
		t.Fatal(last(f.chat.seen[1]))
	}
}

func TestForgetNoteTakesAllVersions(t *testing.T) {
	f := setup(t)
	f.chat.then(call("remember", args(`{"text":"Likes tea.","kind":"fact"}`)), say("ok"))
	f.send(t, "I like tea")
	old := f.notes(t)[0]
	f.chat.then(call("remember", args(`{"text":"Likes green tea.","kind":"fact","replaces":%q}`, old.ID)), say("ok"))
	f.send(t, "green tea that is")
	if _, err := f.Forget(f.notes(t)[0].ID); err != nil {
		t.Fatal(err)
	}
	if all, _ := f.Store.Notes(); len(all) != 0 || f.texts(t) != "" {
		t.Fatal(all, f.texts(t))
	}
}

func TestCleanup(t *testing.T) {
	f := setup(t)
	f.chat.then(call("remember", args(`{"text":"Planning Lisbon.","kind":"open","until":"2027-06-30"}`)), say("ok"))
	lisbon := f.send(t, "planning Lisbon")
	trip := f.notes(t)[0]
	knee := f.send(t, "my knee hurts")
	f.tidy.then(say("```json\n" + fmt.Sprintf(`{"add":[
		{"kind":"fact","text":"Sore knee.","until":"2027-06-28","source":"m2","reason":"health"},
		{"kind":"fact","text":"Bad date.","until":"soon","source":"m9"}],
		"remove":[{"id":%q,"reason":"called off"},{"id":"unknown"}]}`, trip.ID) + "\n```"))
	done, err := f.Cleanup(context.Background(), "asked")
	if err != nil || len(done) != 1 || done[0].Added != 2 || done[0].Removed != 1 {
		t.Fatal(done, err)
	}
	notes := f.notes(t)
	if len(notes) != 2 || notes[0].Source != knee.User.ID || notes[0].Source == lisbon.User.ID || notes[1].Until != "" {
		t.Fatalf("%+v", notes)
	}
	if input := f.tidy.seen[0].Messages[1].Content; !strings.Contains(input, "[m2 | ") || !strings.Contains(input, trip.ID) {
		t.Fatal(input)
	}
	if files, _ := os.ReadDir(filepath.Join(f.dir, "backups")); len(files) == 0 {
		t.Fatal("no backup before cleanup")
	}

	// Only the last tidied exchange is carried over.
	f.send(t, "good morning")
	seen := f.chat.seen[len(f.chat.seen)-1].Messages
	if len(seen) != 4 || !strings.HasSuffix(seen[1].Content, "my knee hurts") {
		t.Fatalf("%+v", seen)
	}

	// Lifetime only, then a new text.
	f.tidy.then(say(fmt.Sprintf(`{"change":[{"id":%q,"until":"2027-07-15"},{"id":%q,"text":"Better date.","until":null}]}`, notes[0].ID, notes[1].ID)))
	if _, err := f.Cleanup(context.Background(), "asked"); err != nil {
		t.Fatal(err)
	}
	after := f.notes(t)
	if len(after) != 2 || after[0].Text != notes[0].Text || after[0].Until != "2027-07-15" || after[1].Text != "Better date." {
		t.Fatalf("%+v", after)
	}
}

func TestBadCleanupReplyChangesNothing(t *testing.T) {
	for _, reply := range []string{"I can't do that", `{"error":"busy"}`, `{"add":[}`} {
		f := setup(t)
		f.send(t, "keep me pending")
		f.tidy.then(say(reply))
		if _, err := f.Cleanup(context.Background(), "asked"); err == nil {
			t.Fatal("accepted", reply)
		}
		if p, _ := f.pending(); len(p) != 2 {
			t.Fatal(reply, "log marked as tidied")
		}
	}
}

func TestSizeCleanup(t *testing.T) {
	f := setup(t)
	f.ContextChars = 400
	f.tidy.then(say(`{"add":[]}`))
	for i := range 3 {
		f.send(t, fmt.Sprintf("%d %s", i, strings.Repeat("x", 150)))
	}
	done, _ := f.Store.Cleanups()
	if len(done) != 1 || done[0].Cause != "size" {
		t.Fatalf("%+v", done)
	}
	if p, _ := f.pending(); size(p) > 400/4+200 || len(p) == 6 {
		t.Fatal("left pending:", len(p), size(p))
	}

	// A failing cleanup is not retried on every message.
	f.tidy.then(say("broken"))
	before := len(f.tidy.seen)
	for range 6 {
		f.send(t, strings.Repeat("y", 150))
	}
	if len(f.tidy.seen) != before+1 {
		t.Fatal("cleanup calls:", len(f.tidy.seen)-before)
	}
}

func TestExpiry(t *testing.T) {
	f := setup(t)
	f.chat.then(call("remember", args(`{"text":"Swim today.","kind":"open","until":"2027-06-07"}`)), say("ok"))
	f.send(t, "might swim")
	f.now = time.Date(2027, 6, 8, 2, 0, 0, 0, time.Local) // still the same day
	if len(f.notes(t)) != 1 {
		t.Fatal("expired before the night was over")
	}
	f.now = time.Date(2027, 6, 8, 9, 0, 0, 0, time.Local)
	if len(f.notes(t)) != 0 {
		t.Fatal("still in view")
	}
}

func TestUsualNight(t *testing.T) {
	at := func(day, hour, minute int) time.Time { return time.Date(2027, 6, day, hour, minute, 0, 0, time.Local) }
	if got := usualNight(nil); got != defaultNight {
		t.Fatal(got)
	}
	late := usualNight([]time.Time{
		at(1, 23, 50), at(2, 9, 0), at(2, 14, 0), at(2, 23, 0), // a daytime gap is not a night
		at(3, 9, 30), at(4, 1, 30), at(4, 10, 0),
	})
	if clock(late.start) != "23:50" || !late.contains(at(9, 3, 0)) || late.contains(at(9, 15, 0)) {
		t.Fatal(clock(late.start), late.length)
	}
}

func TestNightTick(t *testing.T) {
	f := setup(t)
	f.now = time.Date(2027, 6, 7, 22, 0, 0, 0, time.Local)
	f.send(t, "good night")
	ran := func(hour, minute int) bool {
		f.now = time.Date(2027, 6, 7, hour, minute, 0, 0, time.Local)
		due, err := f.nightDue()
		if err != nil {
			t.Fatal(err)
		}
		return due
	}
	if ran(22, 30) || ran(22, 59) || !ran(23, 30) {
		t.Fatal("wrong time")
	}
	f.tidy.then(say(`{"add":[]}`))
	f.Tick(context.Background())
	if ran(23, 40) {
		t.Fatal("nothing left to tidy")
	}
}

func TestSecretsAreNotLogged(t *testing.T) {
	f := setup(t)
	f.send(t, "my password: hunter22")
	if got := f.texts(t); strings.Contains(got, "hunter22") || !strings.Contains(got, "<password censored>") {
		t.Fatal(got)
	}
}
