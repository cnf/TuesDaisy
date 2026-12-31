package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Place is somewhere the user wants to go, or has been.
type Place struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Kind    string    `json:"kind,omitempty"`
	Address string    `json:"address,omitempty"`
	Area    string    `json:"area,omitempty"` // the town
	Country string    `json:"country,omitempty"`
	Lat     float64   `json:"lat"` // both are 0 if the position is not known
	Lon     float64   `json:"lon"`
	Tags    string    `json:"tags,omitempty"` // with commas
	Notes   string    `json:"notes,omitempty"`
	Link    string    `json:"link,omitempty"`
	Visited string    `json:"visited,omitempty"` // yyyy-mm-dd
	Created time.Time `json:"created_at"`
	Source  string    `json:"source,omitempty"` // message ID it came from; none if added on the page
}

const placeColumns = "id, name, kind, address, area, country, lat, lon, tags, notes, link, visited, created, source"

func putPlace(x execer, p Place) (bool, error) {
	return inserted(x.Exec("INSERT INTO places ("+placeColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING",
		p.ID, p.Name, p.Kind, p.Address, p.Area, p.Country, p.Lat, p.Lon, p.Tags, p.Notes, p.Link, p.Visited, millis(p.Created), p.Source))
}

// PutPlace adds a place. It reports false if present.
func (s *Store) PutPlace(p Place) (bool, error) { return putPlace(s.db, p) }

// ChangePlace replaces what is known of a place, but not when and from what it
// was made. It reports false if it is not there.
func (s *Store) ChangePlace(p Place) (bool, error) {
	return inserted(s.db.Exec("UPDATE places SET name = ?, kind = ?, address = ?, area = ?, country = ?, lat = ?, lon = ?, tags = ?, notes = ?, link = ?, visited = ? WHERE id = ?",
		p.Name, p.Kind, p.Address, p.Area, p.Country, p.Lat, p.Lon, p.Tags, p.Notes, p.Link, p.Visited, p.ID))
}

// Places returns all of them, oldest first.
func (s *Store) Places() (out []Place, err error) {
	rows, err := s.db.Query("SELECT " + placeColumns + " FROM places ORDER BY created, n")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var p Place
		var created int64
		if err := rows.Scan(&p.ID, &p.Name, &p.Kind, &p.Address, &p.Area, &p.Country, &p.Lat, &p.Lon, &p.Tags, &p.Notes, &p.Link, &p.Visited, &created, &p.Source); err != nil {
			return nil, err
		}
		p.Created = fromMillis(created)
		out = append(out, p)
	}
	return out, rows.Err()
}

func fillPlaces(tx *sql.Tx, snap Snapshot) error {
	for _, p := range snap.Places {
		if _, err := putPlace(tx, p); err != nil {
			return fmt.Errorf("place %s: %w", p.ID, err)
		}
	}
	return nil
}
