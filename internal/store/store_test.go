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
