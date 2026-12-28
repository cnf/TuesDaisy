package archive

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"funes/internal/store"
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
	if n, err := b.Restore(path); err != nil || n != 2 {
		t.Fatalf("restore: %d %v", n, err)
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
	if warn, err := a.Forget(secret.ID, start); err != nil || warn != nil {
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
	if n, err := b.Restore(path); err != nil || n != 1 {
		t.Fatalf("restore: %d %v", n, err)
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
		"newer version":  strings.Replace(string(data), `"version":1`, `"version":2`, 1),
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
	data, err := encode([]store.Message{good, bad}, start)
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

func TestNightly(t *testing.T) {
	a := open(t, t.TempDir())
	at := func(day, hour int) time.Time { return time.Date(2027, 6, day, hour, 0, 0, 0, time.Local) }
	if path, err := a.Nightly(at(7, 4)); err != nil || path != "" {
		t.Fatal("empty log must not be backed up", path, err)
	}
	add(t, a, "one")
	for _, step := range []struct {
		day, hour int
		written   bool
	}{{7, 4, true}, {7, 23, false}, {8, 2, false}, {8, 3, true}, {8, 4, false}, {10, 1, true}} {
		path, err := a.Nightly(at(step.day, step.hour))
		if err != nil || (path != "") != step.written {
			t.Fatalf("day %d %02d:00: %q %v", step.day, step.hour, path, err)
		}
	}
}
