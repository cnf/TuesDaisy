package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func TestUpgradeAddsModelColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	// The messages table as earlier versions made it.
	for _, q := range []string{
		"CREATE TABLE messages (n INTEGER PRIMARY KEY, id TEXT NOT NULL UNIQUE, role TEXT NOT NULL CHECK (role IN ('user', 'assistant')), content TEXT NOT NULL, at INTEGER NOT NULL)",
		"INSERT INTO messages (id, role, content, at) VALUES ('a', 'user', 'old', 1000)",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second open must find nothing left to do
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.AppendReply("new", "m1", time.Now()); err != nil {
			t.Fatal(err)
		}
		all, err := s.All()
		if err != nil || all[0].Content != "old" || all[0].Model != "" || all[len(all)-1].Model != "m1" {
			t.Fatal(all, err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUpgradeKeepsEvents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	want := Event{ID: "e1", UID: "e1", Calendar: "own", Title: "x", Start: "2027-06-19", End: "2027-06-19", Created: time.UnixMilli(1000).UTC()}
	if _, err := s.PutEvent(want); err != nil {
		t.Fatal(err)
	}
	// Back to how version 6 had it.
	for _, q := range []string{"ALTER TABLE events DROP COLUMN repeats", "ALTER TABLE events DROP COLUMN skips", "ALTER TABLE events DROP COLUMN remind",
		"ALTER TABLE events DROP COLUMN lead", "ALTER TABLE triggers DROP COLUMN event",
		"ALTER TABLE cards DROP COLUMN sky", "ALTER TABLE cards DROP COLUMN temp", "ALTER TABLE cards DROP COLUMN high", "ALTER TABLE cards DROP COLUMN low", "ALTER TABLE cards DROP COLUMN trip"} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if got, err := s.Events(); err != nil || len(got) != 1 || got[0] != want {
		t.Fatal(got, err)
	}
	if _, err := s.Triggers(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Cards(); err != nil {
		t.Fatal(err)
	}
}
