package store

import (
	"database/sql"
	"errors"
)

// State returns something the program keeps for itself, or "". It holds nothing
// of the user's and is not in backups.
func (s *Store) State(key string) (value string, err error) {
	err = s.db.QueryRow("SELECT value FROM state WHERE key = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return value, err
}

// SetState changes what State returns.
func (s *Store) SetState(key, value string) error {
	_, err := s.db.Exec("INSERT INTO state (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", key, value)
	return err
}
