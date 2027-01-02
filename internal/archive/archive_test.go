package archive

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/store"
)

var start = time.Date(2027, 6, 7, 12, 0, 0, 0, time.Local)

func open(t *testing.T, dir string) *Archive {
	t.Helper()
	db, err := store.Open(filepath.Join(dir, "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return &Archive{Store: db, Dir: filepath.Join(dir, "backups"), Journal: filepath.Join(dir, "forget.jsonl")}
}

func add(t *testing.T, a *Archive, content string) store.Message {
	t.Helper()
	m, err := a.Store.Append("user", content, start)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func all(t *testing.T, a *Archive) []store.Message {
	t.Helper()
	out, err := a.Store.All()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func backup(t *testing.T, a *Archive, at time.Time) string {
	t.Helper()
	path, err := a.Backup(at)
	if err != nil || path == "" {
		t.Fatalf("backup: %q %v", path, err)
	}
	return path
}

func TestRestoreRoundTrip(t *testing.T) {
	a := open(t, t.TempDir())
	add(t, a, "line one\nline two <&> \u2028 é")
	add(t, a, strings.Repeat("long ", 50000))
	path := backup(t, a, start)

	b := open(t, t.TempDir())
	if s, err := b.Restore(path); err != nil || len(s.Messages) != 2 {
		t.Fatalf("restore: %v %v", s, err)
	}
	if !slices.Equal(all(t, a), all(t, b)) {
		t.Fatal("restored log differs")
	}
	if _, err := b.Restore(path); err == nil {
		t.Fatal("full restore into a non-empty log must be refused")
	}
}

func TestForgottenStaysForgotten(t *testing.T) {
	dir := t.TempDir()
	a := open(t, dir)
	secret := add(t, a, "zebracrossing secret")
	kept := add(t, a, "keep me")
	path := backup(t, a, start)
	if _, warn, err := a.Forget([]string{secret.ID}, start); err != nil || warn != nil {
		t.Fatal(warn, err)
	}
	if hits, _ := a.Store.Search("zebracrossing", 10); len(hits) != 0 {
		t.Fatal("still searchable")
	}
	for _, name := range []string{"data.db", "data.db-wal", "forget.jsonl", "backups/forget.jsonl"} {
		data, _ := os.ReadFile(filepath.Join(dir, name))
		if strings.Contains(string(data), "zebracrossing") {
			t.Errorf("%s still holds the forgotten text", name)
		}
	}

	// The data folder is lost: only the backup folder remains.
	b := open(t, t.TempDir())
	if s, err := b.Restore(path); err != nil || len(s.Messages) != 1 {
		t.Fatalf("restore: %v %v", s, err)
	}
	if got := all(t, b); got[0].ID != kept.ID {
		t.Fatal("wrong message restored")
	}
	if _, err := b.RestoreOne(path, secret.ID); !errors.Is(err, ErrForgotten) {
		t.Fatalf("single restore of a forgotten message: %v", err)
	}
}

func TestJournalAppliedAtStart(t *testing.T) {
	a := open(t, t.TempDir())
	m := add(t, a, "interrupted forget")
	if _, _, err := a.syncJournal([]forgotten{{ID: m.ID, At: start}}); err != nil {
		t.Fatal(err)
	}
	if err := a.ApplyJournal(); err != nil {
		t.Fatal(err)
	}
	if len(all(t, a)) != 0 {
		t.Fatal("journaled message survived")
	}
}

func TestRestoreOne(t *testing.T) {
	a := open(t, t.TempDir())
	m := add(t, a, "one")
	path := backup(t, a, start)
	if added, err := a.RestoreOne(path, m.ID); err != nil || added {
		t.Fatal("present message:", added, err)
	}
	if err := a.Store.Delete(m.ID); err != nil { // lost, not forgotten
		t.Fatal(err)
	}
	if added, err := a.RestoreOne(path, m.ID); err != nil || !added {
		t.Fatal(added, err)
	}
	if _, err := a.RestoreOne(path, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestDamagedBackupRestoresNothing(t *testing.T) {
	a := open(t, t.TempDir())
	add(t, a, "one")
	add(t, a, "two")
	data, err := os.ReadFile(backup(t, a, start))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(string(data), "\n")
	for name, bad := range map[string]string{
		"no end line":    strings.Join(lines[:3], ""),
		"record missing": lines[0] + lines[1] + lines[3],
		"newer version":  strings.Replace(string(data), `"version":21`, `"version":22`, 1),
		"cut mid-line":   string(data[:len(data)-20]),
	} {
		b := open(t, t.TempDir())
		path := filepath.Join(t.TempDir(), "bad.jsonl")
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Restore(path); err == nil || len(all(t, b)) != 0 {
			t.Errorf("%s: accepted (%v)", name, err)
		}
	}
}

func TestFailedRestoreLeavesNothing(t *testing.T) {
	a := open(t, t.TempDir())
	good := store.Message{ID: "a", Role: "user", Content: "one", At: start.UTC()}
	bad := good
	bad.ID, bad.Role = "b", "nobody"
	data, err := encode(store.Snapshot{Messages: []store.Message{good, bad}}, start)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "bad.jsonl")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Restore(path); err == nil || len(all(t, a)) != 0 {
		t.Fatal("partial restore:", err, all(t, a))
	}
}

func TestRotation(t *testing.T) {
	a := open(t, t.TempDir())
	add(t, a, "one")
	for i := range 500 {
		backup(t, a, start.AddDate(0, 0, i))
	}
	got, err := a.backups(time.Local)
	if err != nil {
		t.Fatal(err)
	}
	months := map[string]bool{}
	for _, b := range got {
		months[b.at.Format("2006-01")] = true
	}
	// 7 daily, then 3 more weeks and 11 more months (the newest ones overlap).
	if len(months) != 12 || len(got) < 18 || len(got) > 23 {
		t.Fatalf("%d backups over %d months", len(got), len(months))
	}
	for i := range 7 {
		if want := start.AddDate(0, 0, 499-i); !got[i].at.Equal(want) {
			t.Fatalf("daily %d: %v, want %v", i, got[i].at, want)
		}
	}
}

func TestSameDayBackupsSurvive(t *testing.T) {
	a := open(t, t.TempDir())
	add(t, a, "one")
	first := backup(t, a, start)
	backup(t, a, start.Add(time.Hour))
	if _, err := os.Stat(first); err != nil {
		t.Fatal("pre-cleanup backup pruned:", err)
	}
}

func TestDaily(t *testing.T) {
	a := open(t, t.TempDir())
	if path, err := a.Daily(start); err != nil || path != "" {
		t.Fatal("empty log must not be backed up", path, err)
	}
	add(t, a, "one")
	for _, step := range []struct {
		hours   int
		written bool
	}{{0, true}, {23, false}, {24, true}, {25, false}} {
		path, err := a.Daily(start.Add(time.Duration(step.hours) * time.Hour))
		if err != nil || (path != "") != step.written {
			t.Fatalf("+%dh: %q %v", step.hours, path, err)
		}
	}
}

func TestNotesAndCleanupsRoundTrip(t *testing.T) {
	a := open(t, t.TempDir())
	m := add(t, a, "one")
	at := start.UTC()
	change := store.Change{
		Add:       []store.Note{{ID: "n1", Kind: "fact", Text: "old", Created: at, Source: m.ID}, {ID: "n2", Kind: "open", Text: "new", Created: at, Until: "2027-07-01"}},
		Retire:    []store.Retirement{{ID: "n1", ReplacedBy: "n2", Reason: "changed"}},
		AddEvents: []store.Event{{ID: "e1", UID: "e1", Calendar: "own", Title: "t", Start: "2027-06-19T09:00:00Z", End: "2027-06-19T09:00:00Z", Repeat: "FREQ=DAILY", Skip: "2027-06-20", Remind: true, Lead: 5, Zone: "Europe/London", Created: at}},
		AddTodos:  []store.Todo{{ID: "i1", List: "todo", Text: "milk", Due: "2027-06-20", Created: at, Source: m.ID, Done: at}, {ID: "i2", List: "Work", Text: "x", Created: at, Removed: at}},
		Cleanup:   &store.Cleanup{ID: "c1", At: at, Cause: "night", Through: m.At, Added: 2},
	}
	if err := a.Store.Apply(change, start); err != nil {
		t.Fatal(err)
	}
	for _, p := range []store.Place{{ID: "l1", Name: "Leakey's", Lat: 57.4802821, Lon: -4.2286717, Notes: "a\nb", Created: at}, {ID: "l2", Name: "x", Visited: "2027-06-01", Created: at}} {
		if _, err := a.Store.PutPlace(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []store.Parcel{{ID: "b1", Number: "ZZ12345", Name: "keyboard", Created: at, Source: m.ID}, {ID: "b2", Number: "ZZ2", Name: "x", Postcode: "1000", Country: "BE", Created: at,
		Tracker: "r", Phase: "delivered", Courier: "c", DueFrom: "2027-06-08", DueTo: "2027-06-09", Last: "l", LastTime: "2027-06-07 10:00", Problem: "p", Checked: at, Done: at, Link: "https://x.test/"}} {
		if _, err := a.Store.PutParcel(p); err != nil {
			t.Fatal(err)
		}
	}
	timer := store.Trigger{ID: "t1", Kind: "check", Text: "x", At: at, Created: at, Source: m.ID, Status: store.Pending, Depth: 1}
	if _, err := a.Store.PutTrigger(timer); err != nil {
		t.Fatal(err)
	}
	if err := a.Store.SetSetting("brief_time", "11:30", "10:00", start, start); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.PutWaking(store.Waking{ID: "w1", At: at, Status: "still_up", Source: m.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.AddSignal(store.Signal{ID: "s1", At: at, Name: store.Asleep, Source: "x"}); err != nil {
		t.Fatal(err)
	}
	b := open(t, t.TempDir())
	if _, err := b.Restore(backup(t, a, start)); err != nil {
		t.Fatal(err)
	}
	if got, _ := b.Store.Waiting(); len(got) != 1 || got[0] != timer {
		t.Fatal("timer not restored:", got)
	}
	want, _ := a.Store.Snapshot()
	got, _ := b.Store.Snapshot()
	if !slices.Equal(got.Messages, want.Messages) || !slices.Equal(got.Notes, want.Notes) || !slices.Equal(got.Events, want.Events) || len(got.Events) != 1 || !slices.Equal(got.Cleanups, want.Cleanups) || !slices.Equal(got.Settings, want.Settings) || len(got.Settings) != 1 || !slices.Equal(got.Wakings, want.Wakings) || len(got.Wakings) != 1 || !slices.Equal(got.Signals, want.Signals) || len(got.Signals) != 1 || len(got.Notes) != 2 || !slices.Equal(got.Todos, want.Todos) || len(got.Todos) != 2 || !slices.Equal(got.Places, want.Places) || len(got.Places) != 2 || !slices.Equal(got.Parcels, want.Parcels) || len(got.Parcels) != 2 {
		t.Fatalf("%+v", got)
	}
	// What was forgotten stays so, and one item can be had back.
	if _, _, err := a.Forget([]string{"i1", "l1", "b1"}, start); err != nil {
		t.Fatal(err)
	}
	if left, err := a.Store.Places(); err != nil || len(left) != 1 {
		t.Fatal(left, err)
	}
	if left, err := a.Store.Parcels(); err != nil || len(left) != 1 {
		t.Fatal(left, err)
	}
	if _, err := a.RestoreOne(backup(t, b, start), "b1"); !errors.Is(err, ErrForgotten) {
		t.Fatal(err)
	}
	if ok, err := open(t, t.TempDir()).RestoreOne(backup(t, b, start.Add(3*time.Second)), "b2"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if _, err := a.RestoreOne(backup(t, b, start), "i1"); !errors.Is(err, ErrForgotten) {
		t.Fatal(err)
	}
	if ok, err := open(t, t.TempDir()).RestoreOne(backup(t, b, start.Add(2*time.Second)), "l2"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	c := open(t, t.TempDir())
	if ok, err := c.RestoreOne(backup(t, b, start.Add(time.Second)), "i2"); err != nil || !ok {
		t.Fatal(ok, err)
	}
}

func TestVersion1BackupRestores(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v1.jsonl")
	old := `{"type":"header","format":"assistant-backup","version":1,"created_at":"2027-06-07T10:00:00Z"}
{"type":"message","id":"a","role":"user","content":"hello","at":"2027-06-07T10:00:00Z"}
{"type":"end","count":1}
`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	a := open(t, t.TempDir())
	if _, err := a.Restore(path); err != nil || all(t, a)[0].Content != "hello" {
		t.Fatal(err)
	}
}
