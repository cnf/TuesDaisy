package store

import (
	"errors"
	"time"
)

// Fetch is one web page the assistant asked for.
type Fetch struct {
	ID        string    `json:"id"`
	MessageID string    `json:"message_id"` // the message that led to it
	URL       string    `json:"url"`
	Title     string    `json:"title,omitempty"`
	At        time.Time `json:"at"`
	Error     string    `json:"error,omitempty"`
}

// LoggedFetch is a Fetch with the text of the message that led to it.
type LoggedFetch struct {
	Fetch
	Message string `json:"message"`
}

const fetchColumns = "f.id, f.message, f.url, f.title, f.at, f.error"

func putFetch(x execer, f Fetch) (bool, error) {
	return inserted(x.Exec("INSERT INTO fetches (id, message, url, title, at, error) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING",
		f.ID, f.MessageID, f.URL, f.Title, millis(f.At), f.Error))
}

// PutFetch adds a fetch to the list (or restores one). It reports false if present.
func (s *Store) PutFetch(f Fetch) (bool, error) { return putFetch(s.db, f) }

func (s *Store) fetches(query string, args ...any) (out []LoggedFetch, err error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	out = []LoggedFetch{}
	for rows.Next() {
		var f LoggedFetch
		var at int64
		if err := rows.Scan(&f.ID, &f.MessageID, &f.URL, &f.Title, &at, &f.Error, &f.Message); err != nil {
			return nil, err
		}
		f.At = fromMillis(at)
		out = append(out, f)
	}
	return out, rows.Err()
}

// Fetches returns every fetch, oldest first.
func (s *Store) Fetches() ([]Fetch, error) {
	logged, err := s.fetches("SELECT " + fetchColumns + ", '' FROM fetches f ORDER BY f.at, f.n")
	out := []Fetch{}
	for _, f := range logged {
		out = append(out, f.Fetch)
	}
	return out, err
}

// FetchLog returns the newest fetches, newest first.
func (s *Store) FetchLog(limit int) ([]LoggedFetch, error) {
	return s.fetches("SELECT "+fetchColumns+", COALESCE(m.content, '') FROM fetches f LEFT JOIN messages m ON m.id = f.message ORDER BY f.at DESC, f.n DESC LIMIT ?", limit)
}

// UserTexts returns the user's messages that may hold a web address.
func (s *Store) UserTexts() ([]string, error) {
	messages, err := s.query("SELECT " + columns + " FROM messages m WHERE m.role = 'user' AND m.content LIKE '%.%'")
	out := make([]string, len(messages))
	for i, m := range messages {
		out[i] = m.Content
	}
	return out, err
}
