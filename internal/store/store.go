// Package store keeps the conversation log in SQLite with full-text search.
package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite" // database driver
)

// Message is one entry in the log. At has millisecond precision, in UTC.
type Message struct {
	ID      string    `json:"id"`
	Role    string    `json:"role"`
	Content string    `json:"content"`
	At      time.Time `json:"at"`
}

const schema = `
CREATE TABLE IF NOT EXISTS messages (
	n       INTEGER PRIMARY KEY,
	id      TEXT NOT NULL UNIQUE,
	role    TEXT NOT NULL CHECK (role IN ('user', 'assistant')),
	content TEXT NOT NULL,
	at      INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS messages_at ON messages (at, id);
CREATE VIRTUAL TABLE IF NOT EXISTS messages_fts USING fts5 (
	content, content = 'messages', content_rowid = 'n', tokenize = 'unicode61 remove_diacritics 2'
);
CREATE TRIGGER IF NOT EXISTS messages_ai AFTER INSERT ON messages BEGIN
	INSERT INTO messages_fts (rowid, content) VALUES (new.n, new.content);
END;
CREATE TRIGGER IF NOT EXISTS messages_ad AFTER DELETE ON messages BEGIN
	INSERT INTO messages_fts (messages_fts, rowid, content) VALUES ('delete', old.n, old.content);
END;
INSERT INTO messages_fts (messages_fts, rank) VALUES ('secure-delete', 1);
PRAGMA user_version = 1;
`

const columns = "m.id, m.role, m.content, m.at"

// Store is the log database.
type Store struct {
	db   *sql.DB
	mu   sync.Mutex
	last int64 // newest timestamp handed out, so log order stays strict
}

// Open opens or creates the database. The path ":memory:" gives a throwaway one.
func Open(path string) (*Store, error) {
	dsn := path
	if path != ":memory:" {
		q := url.Values{"_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", "synchronous(FULL)", "secure_delete(1)"}}
		dsn = (&url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}).String()
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if _, err := db.Exec(schema); err != nil {
		return nil, errors.Join(fmt.Errorf("open %s: %w", path, err), db.Close())
	}
	if err := db.QueryRow("SELECT COALESCE(MAX(at), 0) FROM messages").Scan(&s.last); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Append adds a new message at time now.
func (s *Store) Append(role, content string, now time.Time) (Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ms := max(now.UnixMilli(), s.last+1)
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return Message{}, err
	}
	// Random IDs are never reused, so a forget journal entry cannot hit a
	// later message after a restore.
	m := Message{ID: fmt.Sprintf("%012x%s", ms, hex.EncodeToString(random[:])), Role: role, Content: content, At: time.UnixMilli(ms).UTC()}
	if _, err := s.put(m); err != nil {
		return Message{}, err
	}
	s.last = ms
	return m, nil
}

// PutAll inserts messages into an empty log, all or none (full restore).
func (s *Store) PutAll(messages []Message) (err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	var n int
	if err := tx.QueryRow("SELECT COUNT(*) FROM messages").Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("the log already holds %d messages; a full restore needs an empty one", n)
	}
	newest := s.last
	for _, m := range messages {
		if _, err := tx.Exec("INSERT INTO messages (id, role, content, at) VALUES (?, ?, ?, ?)", m.ID, m.Role, m.Content, m.At.UnixMilli()); err != nil {
			return fmt.Errorf("message %s: %w", m.ID, err)
		}
		newest = max(newest, m.At.UnixMilli())
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.last = newest
	return nil
}

// Put inserts an existing message (restore). It reports false if the ID is
// already present.
func (s *Store) Put(m Message) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	added, err := s.put(m)
	if err == nil {
		s.last = max(s.last, m.At.UnixMilli())
	}
	return added, err
}

func (s *Store) put(m Message) (bool, error) {
	res, err := s.db.Exec("INSERT INTO messages (id, role, content, at) VALUES (?, ?, ?, ?) ON CONFLICT (id) DO NOTHING",
		m.ID, m.Role, m.Content, m.At.UnixMilli())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// Recent returns up to limit messages, oldest first: the newest ones, or those
// just before the message with ID before.
func (s *Store) Recent(before string, limit int) ([]Message, error) {
	where, args := "", []any{}
	if before != "" {
		where, args = "WHERE (m.at, m.id) < (SELECT at, id FROM messages WHERE id = ?)", []any{before}
	}
	out, err := s.query("SELECT "+columns+" FROM messages m "+where+" ORDER BY m.at DESC, m.id DESC LIMIT ?", append(args, limit)...)
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, err
}

// All returns the whole log, oldest first.
func (s *Store) All() ([]Message, error) {
	return s.query("SELECT " + columns + " FROM messages m ORDER BY m.at, m.id")
}

// Search returns messages containing every word of q (prefix match), newest first.
func (s *Store) Search(q string, limit int) ([]Message, error) {
	var terms []string
	for _, w := range strings.Fields(q) {
		// Quoting keeps user input from being read as FTS5 query syntax.
		terms = append(terms, `"`+strings.ReplaceAll(w, `"`, `""`)+`"*`)
	}
	if len(terms) == 0 {
		return []Message{}, nil
	}
	return s.query("SELECT "+columns+" FROM messages_fts f JOIN messages m ON m.n = f.rowid WHERE messages_fts MATCH ? ORDER BY m.at DESC, m.id DESC LIMIT ?",
		strings.Join(terms, " "), limit)
}

// Has reports whether a message with this ID exists.
func (s *Store) Has(id string) (bool, error) {
	var n int
	err := s.db.QueryRow("SELECT COUNT(*) FROM messages WHERE id = ?", id).Scan(&n)
	return n > 0, err
}

// Count returns the number of messages.
func (s *Store) Count() (int, error) {
	var n int
	err := s.db.QueryRow("SELECT COUNT(*) FROM messages").Scan(&n)
	return n, err
}

// Delete removes a message and scrubs it from the database files.
func (s *Store) Delete(id string) error {
	res, err := s.db.Exec("DELETE FROM messages WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	// The write-ahead log still holds the old pages until truncated.
	_, err = s.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	return err
}

func (s *Store) query(q string, args ...any) (out []Message, err error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	out = []Message{}
	for rows.Next() {
		var m Message
		var ms int64
		if err := rows.Scan(&m.ID, &m.Role, &m.Content, &ms); err != nil {
			return nil, err
		}
		m.At = time.UnixMilli(ms).UTC()
		out = append(out, m)
	}
	return out, rows.Err()
}
