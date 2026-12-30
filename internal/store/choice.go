package store

import (
	"database/sql"
	"errors"
	"time"
)

// Choice is what the user is picking from, as JSON. It is not in backups, and
// goes with the message it came from.
type Choice struct {
	ID, Source, Data string
	Created          time.Time
}

// SetChoice puts one in place of any other.
func (s *Store) SetChoice(c Choice) error {
	return s.transaction(func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM choices"); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO choices (id, source, data, created) VALUES (?, ?, ?, ?)", c.ID, c.Source, c.Data, millis(c.Created))
		return err
	})
}

// Choice returns the one there is. Its ID is empty if there is none.
func (s *Store) Choice() (c Choice, err error) {
	var created int64
	err = s.db.QueryRow("SELECT id, source, data, created FROM choices").Scan(&c.ID, &c.Source, &c.Data, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Choice{}, nil
	}
	c.Created = fromMillis(created)
	return c, err
}

// UpdateChoice changes the data of a choice that is still as it was read. It
// reports false if it is not.
func (s *Store) UpdateChoice(was Choice, data string) (bool, error) {
	return inserted(s.db.Exec("UPDATE choices SET data = ? WHERE id = ? AND data = ?", data, was.ID, was.Data))
}

// RemoveChoice deletes a choice.
func (s *Store) RemoveChoice(id string) error {
	_, err := s.db.Exec("DELETE FROM choices WHERE id = ?", id)
	return err
}
