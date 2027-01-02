// Package store keeps the conversation log (with full-text search), the notes
// the assistant holds in view, and a record of its cleanups, in SQLite.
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
	ID       string    `json:"id"`
	Role     string    `json:"role"`
	Content  string    `json:"content"`
	At       time.Time `json:"at"`
	Model    string    `json:"model,omitempty"`    // who wrote a reply, as reported
	List     string    `json:"list,omitempty"`     // results shown with a reply, as JSON
	Reaction string    `json:"reaction,omitempty"` // the user's emoji on a reply
}

const schema = `
CREATE TABLE IF NOT EXISTS messages (
	n       INTEGER PRIMARY KEY,
	id      TEXT NOT NULL UNIQUE,
	role    TEXT NOT NULL CHECK (role IN ('user', 'assistant')),
	content TEXT NOT NULL,
	at      INTEGER NOT NULL,
	model   TEXT NOT NULL DEFAULT '',
	list    TEXT NOT NULL DEFAULT '',
	reaction TEXT NOT NULL DEFAULT ''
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
CREATE TABLE IF NOT EXISTS notes (
	n             INTEGER PRIMARY KEY,
	id            TEXT NOT NULL UNIQUE,
	kind          TEXT NOT NULL CHECK (kind IN ('fact', 'open')),
	text          TEXT NOT NULL,
	created       INTEGER NOT NULL,
	until         TEXT NOT NULL DEFAULT '',
	source        TEXT NOT NULL DEFAULT '',
	reason        TEXT NOT NULL DEFAULT '',
	retired       INTEGER NOT NULL DEFAULT 0,
	replaced_by   TEXT NOT NULL DEFAULT '',
	retire_reason TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS events (
	n             INTEGER PRIMARY KEY,
	id            TEXT NOT NULL UNIQUE,
	uid           TEXT NOT NULL,
	calendar      TEXT NOT NULL CHECK (calendar IN ('own', 'shared')),
	title         TEXT NOT NULL,
	location      TEXT NOT NULL DEFAULT '',
	starts        TEXT NOT NULL,
	ends          TEXT NOT NULL,
	tentative     INTEGER NOT NULL DEFAULT 0,
	created       INTEGER NOT NULL,
	source        TEXT NOT NULL DEFAULT '',
	reason        TEXT NOT NULL DEFAULT '',
	retired       INTEGER NOT NULL DEFAULT 0,
	retire_reason TEXT NOT NULL DEFAULT '',
	repeats       TEXT NOT NULL DEFAULT '',
	skips         TEXT NOT NULL DEFAULT '',
	remind        INTEGER NOT NULL DEFAULT 0,
	lead          INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS fetches (
	n       INTEGER PRIMARY KEY,
	id      TEXT NOT NULL UNIQUE,
	message TEXT NOT NULL,
	url     TEXT NOT NULL,
	title   TEXT NOT NULL DEFAULT '',
	at      INTEGER NOT NULL,
	error   TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS triggers (
	n        INTEGER PRIMARY KEY,
	id       TEXT NOT NULL UNIQUE,
	kind     TEXT NOT NULL CHECK (kind IN ('remind', 'check')),
	text     TEXT NOT NULL,
	at       INTEGER NOT NULL,
	created  INTEGER NOT NULL,
	source   TEXT NOT NULL DEFAULT '',
	depth    INTEGER NOT NULL DEFAULT 0,
	status   TEXT NOT NULL CHECK (status IN ('pending', 'done', 'cancelled', 'failed')),
	finished INTEGER NOT NULL DEFAULT 0,
	result   TEXT NOT NULL DEFAULT '',
	attempts INTEGER NOT NULL DEFAULT 0,
	event    TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS todos (
	n       INTEGER PRIMARY KEY,
	id      TEXT NOT NULL UNIQUE,
	list    TEXT NOT NULL,
	text    TEXT NOT NULL,
	due     TEXT NOT NULL,
	created INTEGER NOT NULL,
	source  TEXT NOT NULL,
	done    INTEGER NOT NULL,
	removed INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS lists (
	n       INTEGER PRIMARY KEY,
	name    TEXT NOT NULL UNIQUE COLLATE NOCASE,
	author  TEXT NOT NULL,
	created INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS places (
	n       INTEGER PRIMARY KEY,
	id      TEXT NOT NULL UNIQUE,
	name    TEXT NOT NULL,
	kind    TEXT NOT NULL,
	address TEXT NOT NULL,
	area    TEXT NOT NULL,
	country TEXT NOT NULL,
	lat     REAL NOT NULL,
	lon     REAL NOT NULL,
	tags    TEXT NOT NULL,
	notes   TEXT NOT NULL,
	link    TEXT NOT NULL,
	visited TEXT NOT NULL,
	created INTEGER NOT NULL,
	source  TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS parcels (
	n         INTEGER PRIMARY KEY,
	id        TEXT NOT NULL UNIQUE,
	number    TEXT NOT NULL,
	name      TEXT NOT NULL,
	postcode  TEXT NOT NULL,
	country   TEXT NOT NULL,
	created   INTEGER NOT NULL,
	source    TEXT NOT NULL,
	tracker   TEXT NOT NULL,
	phase     TEXT NOT NULL,
	courier   TEXT NOT NULL,
	due_from  TEXT NOT NULL,
	due_to    TEXT NOT NULL,
	last      TEXT NOT NULL,
	last_time TEXT NOT NULL,
	problem   TEXT NOT NULL,
	checked   INTEGER NOT NULL,
	done      INTEGER NOT NULL,
	link      TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS subscriptions (
	endpoint TEXT PRIMARY KEY,
	p256dh   TEXT NOT NULL,
	auth     TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS cards (
	n       INTEGER PRIMARY KEY,
	id      TEXT NOT NULL UNIQUE,
	title   TEXT NOT NULL,
	text    TEXT NOT NULL,
	url     TEXT NOT NULL,
	event   TEXT NOT NULL,
	at      INTEGER NOT NULL,
	created INTEGER NOT NULL,
	expires INTEGER NOT NULL,
	source  TEXT NOT NULL,
	sky     TEXT NOT NULL DEFAULT '',
	temp    INTEGER NOT NULL DEFAULT 0,
	high    INTEGER NOT NULL DEFAULT 0,
	low     INTEGER NOT NULL DEFAULT 0,
	trip    TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS settings (
	key     TEXT PRIMARY KEY,
	value   TEXT NOT NULL,
	changed INTEGER NOT NULL,
	before  TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS wakings (
	n      INTEGER PRIMARY KEY,
	id     TEXT NOT NULL UNIQUE,
	at     INTEGER NOT NULL,
	status TEXT NOT NULL,
	source TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS signals (
	n      INTEGER PRIMARY KEY,
	id     TEXT NOT NULL UNIQUE,
	at     INTEGER NOT NULL,
	name   TEXT NOT NULL,
	source TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS signals_at ON signals (at);
CREATE TABLE IF NOT EXISTS proposals (
	n       INTEGER PRIMARY KEY,
	id      TEXT NOT NULL UNIQUE,
	created INTEGER NOT NULL,
	expires INTEGER NOT NULL,
	source  TEXT NOT NULL,
	text    TEXT NOT NULL,
	change  TEXT NOT NULL,
	status  TEXT NOT NULL,
	decided INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS state (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS request_days (
	service  TEXT NOT NULL,
	day      TEXT NOT NULL,
	requests INTEGER NOT NULL,
	failed   INTEGER NOT NULL,
	PRIMARY KEY (service, day)
);
CREATE TABLE IF NOT EXISTS request_last (
	service TEXT PRIMARY KEY,
	ok      INTEGER NOT NULL DEFAULT 0,
	bad     INTEGER NOT NULL DEFAULT 0,
	problem TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS choices (
	id      TEXT PRIMARY KEY,
	source  TEXT NOT NULL,
	data    TEXT NOT NULL,
	created INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS hidden_cards (
	id    TEXT PRIMARY KEY,
	until INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS cleanups (
	n       INTEGER PRIMARY KEY,
	id      TEXT NOT NULL UNIQUE,
	at      INTEGER NOT NULL,
	cause   TEXT NOT NULL,
	through INTEGER NOT NULL,
	added   INTEGER NOT NULL,
	changed INTEGER NOT NULL,
	removed INTEGER NOT NULL
);
`

const columns = "m.id, m.role, m.content, m.at, m.model, m.list, m.reaction"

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
	if err := migrate(db); err != nil {
		return nil, errors.Join(fmt.Errorf("upgrade %s: %w", path, err), db.Close())
	}
	if err := db.QueryRow("SELECT COALESCE(MAX(at), 0) FROM messages").Scan(&s.last); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return s, nil
}

// migrate adds what older databases lack.
func migrate(db *sql.DB) error {
	for _, c := range []struct{ table, column, definition string }{
		{"messages", "model", "TEXT NOT NULL DEFAULT ''"},
		{"messages", "list", "TEXT NOT NULL DEFAULT ''"},
		{"messages", "reaction", "TEXT NOT NULL DEFAULT ''"},
		{"events", "repeats", "TEXT NOT NULL DEFAULT ''"},
		{"events", "skips", "TEXT NOT NULL DEFAULT ''"},
		{"events", "remind", "INTEGER NOT NULL DEFAULT 0"},
		{"events", "lead", "INTEGER NOT NULL DEFAULT 0"},
		{"events", "zone", "TEXT NOT NULL DEFAULT ''"},
		{"triggers", "event", "TEXT NOT NULL DEFAULT ''"},
		{"todos", "author", "TEXT NOT NULL DEFAULT ''"},
		{"todos", "closer", "TEXT NOT NULL DEFAULT ''"},
		{"cards", "sky", "TEXT NOT NULL DEFAULT ''"},
		{"cards", "temp", "INTEGER NOT NULL DEFAULT 0"},
		{"cards", "high", "INTEGER NOT NULL DEFAULT 0"},
		{"cards", "low", "INTEGER NOT NULL DEFAULT 0"},
		{"cards", "trip", "TEXT NOT NULL DEFAULT ''"},
		{"parcels", "link", "TEXT NOT NULL DEFAULT ''"},
	} {
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?", c.table, c.column).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		if _, err := db.Exec("ALTER TABLE " + c.table + " ADD COLUMN " + c.column + " " + c.definition); err != nil {
			return err
		}
	}
	_, err := db.Exec("PRAGMA user_version = 14")
	return err
}

// Unused reports an error if any process has the database at path open.
func Unused(path string) (err error) {
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path}).String())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	// Leaving WAL mode needs the database to itself. Open turns it on again.
	_, err = db.Exec("PRAGMA journal_mode = DELETE")
	return err
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Append adds a new message at time now.
func (s *Store) Append(role, content string, now time.Time) (Message, error) {
	return s.append(Message{Role: role, Content: content}, now)
}

// AppendReply adds the assistant's answer and the model that gave it.
func (s *Store) AppendReply(content, model string, now time.Time) (Message, error) {
	return s.append(Message{Role: "assistant", Content: content, Model: model}, now)
}

// AppendList is AppendReply for one with a list of results.
func (s *Store) AppendList(content, model, list string, now time.Time) (Message, error) {
	return s.append(Message{Role: "assistant", Content: content, Model: model, List: list}, now)
}

func (s *Store) append(m Message, now time.Time) (Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ms := max(now.UnixMilli(), s.last+1)
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return Message{}, err
	}
	// Random IDs are never reused, so a forget journal entry cannot hit a
	// later message after a restore.
	m.ID, m.At = fmt.Sprintf("%012x%s", ms, hex.EncodeToString(random[:])), time.UnixMilli(ms).UTC()
	if _, err := s.put(m); err != nil {
		return Message{}, err
	}
	s.last = ms
	return m, nil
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

func (s *Store) put(m Message) (bool, error) { return putMessage(s.db, m) }

type execer interface {
	Exec(string, ...any) (sql.Result, error)
}

func inserted(res sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func putMessage(x execer, m Message) (bool, error) {
	return inserted(x.Exec("INSERT INTO messages (id, role, content, at, model, list, reaction) VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING",
		m.ID, m.Role, m.Content, m.At.UnixMilli(), m.Model, m.List, m.Reaction))
}

// React sets the user's reaction on a reply, or takes it off with "". It reports
// false if there is no reply with that ID.
func (s *Store) React(id, emoji string) (bool, error) {
	return inserted(s.db.Exec("UPDATE messages SET reaction = ? WHERE id = ? AND role = 'assistant'", emoji, id))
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

// Since returns the messages after t, oldest first.
func (s *Store) Since(t time.Time) ([]Message, error) {
	return s.query("SELECT "+columns+" FROM messages m WHERE m.at > ? ORDER BY m.at, m.id", millis(t))
}

// Next returns the message following the one with this ID, if any. Messages sent
// by timers are skipped, as they answer nothing.
func (s *Store) Next(id string) ([]Message, error) {
	return s.query("SELECT "+columns+" FROM messages m WHERE (m.at, m.id) > (SELECT at, id FROM messages WHERE id = ?) AND m.id NOT IN (SELECT result FROM triggers) ORDER BY m.at, m.id LIMIT 1", id)
}

// Count returns the number of messages.
func (s *Store) Count() (int, error) {
	var n int
	err := s.db.QueryRow("SELECT COUNT(*) FROM messages").Scan(&n)
	return n, err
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
		if err := rows.Scan(&m.ID, &m.Role, &m.Content, &ms, &m.Model, &m.List, &m.Reaction); err != nil {
			return nil, err
		}
		m.At = time.UnixMilli(ms).UTC()
		out = append(out, m)
	}
	return out, rows.Err()
}
