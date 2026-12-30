package store

import (
	"database/sql"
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

// ShowCard takes a card out of hiding.
func (s *Store) ShowCard(id string) error {
	_, err := s.db.Exec("DELETE FROM hidden_cards WHERE id = ?", id)
	return err
}

// Weather is what a card about the weather shows besides its text. Sky is empty
// for any other card.
type Weather struct {
	Sky  string `json:"sky"`
	Temp int    `json:"temp"`
	High int    `json:"high"`
	Low  int    `json:"low"`
}

// Card is a note the assistant put on screen for a while. With Event set it
// stands for a calendar entry and holds none of its text.
type Card struct {
	ID      string    `json:"id"`
	Title   string    `json:"title,omitempty"`
	Text    string    `json:"text,omitempty"`
	URL     string    `json:"url,omitempty"`   // where the text came from
	Event   string    `json:"event,omitempty"` // UID, or the assistant's key for a feed's entry
	At      time.Time `json:"at,omitzero"`     // the time it is about, if any
	Created time.Time `json:"created_at"`
	Expires time.Time `json:"expires_at"`
	Source  string    `json:"source,omitempty"` // message it came from
	Weather Weather   `json:"weather,omitzero"`
	Trip    string    `json:"trip,omitempty"` // a train journey, as JSON
}

func putCard(x execer, c Card) (bool, error) {
	return inserted(x.Exec("INSERT INTO cards (id, title, text, url, event, at, created, expires, source, sky, temp, high, low, trip) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING",
		c.ID, c.Title, c.Text, c.URL, c.Event, millis(c.At), millis(c.Created), millis(c.Expires), c.Source,
		c.Weather.Sky, c.Weather.Temp, c.Weather.High, c.Weather.Low, c.Trip))
}

// PutCard inserts an existing card (restore). It reports false if present.
func (s *Store) PutCard(c Card) (bool, error) { return putCard(s.db, c) }

// SetCard adds a card in place of those listed, and clears out expired ones.
func (s *Store) SetCard(c Card, replaces []string, now time.Time) error {
	return s.transaction(func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM cards WHERE expires <= ?", millis(now)); err != nil {
			return err
		}
		for _, id := range replaces {
			if _, err := tx.Exec("DELETE FROM cards WHERE id = ?", id); err != nil {
				return err
			}
		}
		_, err := putCard(tx, c)
		return err
	})
}

// RemoveCard deletes a card.
func (s *Store) RemoveCard(id string) error {
	_, err := s.db.Exec("DELETE FROM cards WHERE id = ?", id)
	return err
}

// Cards returns the assistant's cards, oldest first, expired ones included.
func (s *Store) Cards() (out []Card, err error) {
	rows, err := s.db.Query("SELECT id, title, text, url, event, at, created, expires, source, sky, temp, high, low, trip FROM cards ORDER BY created, n")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	out = []Card{}
	for rows.Next() {
		var c Card
		var at, created, expires int64
		if err := rows.Scan(&c.ID, &c.Title, &c.Text, &c.URL, &c.Event, &at, &created, &expires, &c.Source,
			&c.Weather.Sky, &c.Weather.Temp, &c.Weather.High, &c.Weather.Low, &c.Trip); err != nil {
			return nil, err
		}
		c.At, c.Created, c.Expires = fromMillis(at), fromMillis(created), fromMillis(expires)
		out = append(out, c)
	}
	return out, rows.Err()
}
