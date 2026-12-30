package store

import (
	"database/sql"
	"errors"
	"time"
)

// Names of a Signal.
const (
	Asleep = "asleep"
	Awake  = "awake"
	Home   = "home"
	Away   = "away"
)

// Signal is a change in how things are with the user, as some system reports it.
type Signal struct {
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	Name   string    `json:"name"`
	Source string    `json:"source"` // what reported it
}

const signalColumns = "id, at, name, source"

func putSignal(x execer, s Signal) (bool, error) {
	return inserted(x.Exec("INSERT INTO signals ("+signalColumns+") VALUES (?, ?, ?, ?) ON CONFLICT (id) DO NOTHING", s.ID, millis(s.At), s.Name, s.Source))
}

// AddSignal keeps a signal if it differs from the last one of its source, and
// reports whether it did.
func (s *Store) AddSignal(one Signal) (added bool, err error) {
	err = s.transaction(func(tx *sql.Tx) error {
		var name string
		var at int64
		err := tx.QueryRow("SELECT name, at FROM signals WHERE source = ? ORDER BY at DESC, n DESC LIMIT 1", one.Source).Scan(&name, &at)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if name == one.Name {
			return nil
		}
		// A source with a wrong clock must not put things out of order.
		one.At = fromMillis(max(millis(one.At), at+1))
		added, err = putSignal(tx, one)
		return err
	})
	return added, err
}

func (s *Store) signals(where string, args ...any) (out []Signal, err error) {
	rows, err := s.db.Query("SELECT "+signalColumns+" FROM signals "+where, args...)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	out = []Signal{}
	for rows.Next() {
		var one Signal
		var at int64
		if err := rows.Scan(&one.ID, &at, &one.Name, &one.Source); err != nil {
			return nil, err
		}
		one.At = fromMillis(at)
		out = append(out, one)
	}
	return out, rows.Err()
}

// Signals returns those from a time on, oldest first.
func (s *Store) Signals(from time.Time) ([]Signal, error) {
	return s.signals("WHERE at >= ? ORDER BY at, n", millis(from))
}

// RecentSignals returns the newest, newest first.
func (s *Store) RecentSignals(limit int) ([]Signal, error) {
	return s.signals("ORDER BY at DESC, n DESC LIMIT ?", limit)
}

// LastSignals returns the last one of each source.
func (s *Store) LastSignals() ([]Signal, error) {
	return s.signals("AS a WHERE NOT EXISTS (SELECT 1 FROM signals b WHERE b.source = a.source AND (b.at, b.n) > (a.at, a.n)) ORDER BY source")
}
