package store

import (
	"errors"
	"time"
)

// HideCard keeps a card off the screen until its own end. Only its ID is kept,
// and backups leave it out. Hiding a card clears out the ones that have ended.
func (s *Store) HideCard(id string, until, now time.Time) error {
	if _, err := s.db.Exec("DELETE FROM hidden_cards WHERE until <= ?", millis(now)); err != nil {
		return err
	}
	_, err := s.db.Exec("INSERT INTO hidden_cards (id, until) VALUES (?, ?) ON CONFLICT (id) DO UPDATE SET until = excluded.until", id, millis(until))
	return err
}

// HiddenCards returns the IDs of the cards hidden at now.
func (s *Store) HiddenCards(now time.Time) (out map[string]bool, err error) {
	rows, err := s.db.Query("SELECT id FROM hidden_cards WHERE until > ?", millis(now))
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	out = map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}
