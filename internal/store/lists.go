package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// List is a list that the household shares. It is there also with nothing on it.
// Only the household's own store has any.
type List struct {
	Name    string    `json:"name"`
	By      string    `json:"by,omitempty"` // who shared it
	Created time.Time `json:"created_at"`
}

func putList(x execer, l List) (bool, error) {
	return inserted(x.Exec("INSERT INTO lists (name, author, created) VALUES (?, ?, ?) ON CONFLICT (name) DO NOTHING", l.Name, l.By, millis(l.Created)))
}

// PutList adds a list. It reports false if there is one with that name.
func (s *Store) PutList(l List) (bool, error) { return putList(s.db, l) }

// Lists returns the shared lists, oldest first.
func (s *Store) Lists() (out []List, err error) {
	rows, err := s.db.Query("SELECT name, author, created FROM lists ORDER BY created, n")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var l List
		var created int64
		if err := rows.Scan(&l.Name, &l.By, &created); err != nil {
			return nil, err
		}
		l.Created = fromMillis(created)
		out = append(out, l)
	}
	return out, rows.Err()
}

func fillLists(tx *sql.Tx, snap Snapshot) error {
	for _, l := range snap.Lists {
		if _, err := putList(tx, l); err != nil {
			return fmt.Errorf("list %s: %w", l.Name, err)
		}
	}
	return nil
}

// DropList takes a shared list away, if nothing is open on it. It reports false if
// something is, or if there is no such list.
func (s *Store) DropList(name string) (bool, error) {
	return inserted(s.db.Exec("DELETE FROM lists WHERE name = ? AND NOT EXISTS (SELECT 1 FROM todos WHERE list = lists.name AND done = 0 AND removed = 0)", name))
}
