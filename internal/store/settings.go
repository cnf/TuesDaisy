package store

import (
	"database/sql"
	"errors"
	"time"
)

// Setting is something the user can have changed by asking.
type Setting struct {
	Key     string    `json:"key"`
	Value   string    `json:"value"`
	Changed time.Time `json:"changed_at"`
	Before  string    `json:"before"` // the value when the day of the change began
}

func putSetting(x execer, s Setting) error {
	_, err := x.Exec("INSERT INTO settings (key, value, changed, before) VALUES (?, ?, ?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value, changed = excluded.changed, before = excluded.before",
		s.Key, s.Value, millis(s.Changed), s.Before)
	return err
}

// SetSetting changes a setting. usual is its value if it was never set, and day
// is when the current day began.
func (s *Store) SetSetting(key, value, usual string, now, day time.Time) error {
	return s.transaction(func(tx *sql.Tx) error {
		before := usual
		var old, oldBefore string
		var changed int64
		err := tx.QueryRow("SELECT value, changed, before FROM settings WHERE key = ?", key).Scan(&old, &changed, &oldBefore)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return err
		case fromMillis(changed).Before(day):
			before = old
		default:
			before = oldBefore
		}
		return putSetting(tx, Setting{Key: key, Value: value, Changed: now, Before: before})
	})
}

// Settings returns those that were ever set.
func (s *Store) Settings() (out []Setting, err error) {
	rows, err := s.db.Query("SELECT key, value, changed, before FROM settings ORDER BY key")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var one Setting
		var changed int64
		if err := rows.Scan(&one.Key, &one.Value, &changed, &one.Before); err != nil {
			return nil, err
		}
		one.Changed = fromMillis(changed)
		out = append(out, one)
	}
	return out, rows.Err()
}

// Waking is the user's word on whether they had slept at some odd hour.
type Waking struct {
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	Status string    `json:"status"`           // "still_up" or "already_up"
	Source string    `json:"source,omitempty"` // message it came from
}

func putWaking(x execer, w Waking) (bool, error) {
	return inserted(x.Exec("INSERT INTO wakings (id, at, status, source) VALUES (?, ?, ?, ?) ON CONFLICT (id) DO NOTHING", w.ID, millis(w.At), w.Status, w.Source))
}

// PutWaking adds a waking (or restores one). It reports false if present.
func (s *Store) PutWaking(w Waking) (bool, error) { return putWaking(s.db, w) }

// Wakings returns all of them, oldest first.
func (s *Store) Wakings() (out []Waking, err error) {
	rows, err := s.db.Query("SELECT id, at, status, source FROM wakings ORDER BY at, n")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var w Waking
		var at int64
		if err := rows.Scan(&w.ID, &at, &w.Status, &w.Source); err != nil {
			return nil, err
		}
		w.At = fromMillis(at)
		out = append(out, w)
	}
	return out, rows.Err()
}
