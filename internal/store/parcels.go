package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Parcel is something on its way to the user. What comes after Source is what the
// tracking service last said, or why it is not followed.
type Parcel struct {
	ID       string    `json:"id"`
	Number   string    `json:"number"`
	Name     string    `json:"name"`
	Postcode string    `json:"postcode,omitempty"`
	Country  string    `json:"country,omitempty"`
	Created  time.Time `json:"created_at"`
	Source   string    `json:"source,omitempty"` // message ID it came from

	Tracker  string    `json:"tracker,omitempty"` // the service's ID; none until it was added there
	Phase    string    `json:"phase,omitempty"`
	Courier  string    `json:"courier,omitempty"`
	DueFrom  string    `json:"due_from,omitempty"` // yyyy-mm-dd, with HH:MM if known
	DueTo    string    `json:"due_to,omitempty"`
	Last     string    `json:"last,omitempty"` // the courier's words
	LastTime string    `json:"last_time,omitempty"`
	Link     string    `json:"link,omitempty"` // the courier's page, if it is not followed
	Problem  string    `json:"problem,omitempty"`
	Checked  time.Time `json:"checked_at,omitzero"`
	Done     time.Time `json:"done_at,omitzero"` // no longer followed
}

const parcelColumns = "id, number, name, postcode, country, created, source, tracker, phase, courier, due_from, due_to, last, last_time, problem, checked, done, link"

func putParcel(x execer, p Parcel) (bool, error) {
	return inserted(x.Exec("INSERT INTO parcels ("+parcelColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING",
		p.ID, p.Number, p.Name, p.Postcode, p.Country, millis(p.Created), p.Source, p.Tracker, p.Phase, p.Courier, p.DueFrom, p.DueTo, p.Last, p.LastTime, p.Problem, millis(p.Checked), millis(p.Done), p.Link))
}

// PutParcel adds a parcel. It reports false if present.
func (s *Store) PutParcel(p Parcel) (bool, error) { return putParcel(s.db, p) }

// UpdateParcel keeps what the service said. It reports false if the parcel is no
// longer there or followed.
func (s *Store) UpdateParcel(p Parcel) (bool, error) {
	return inserted(s.db.Exec("UPDATE parcels SET tracker = ?, phase = ?, courier = ?, due_from = ?, due_to = ?, last = ?, last_time = ?, problem = ?, checked = ?, done = ?, link = ? WHERE id = ? AND done = 0",
		p.Tracker, p.Phase, p.Courier, p.DueFrom, p.DueTo, p.Last, p.LastTime, p.Problem, millis(p.Checked), millis(p.Done), p.Link, p.ID))
}

// Parcels returns all of them, oldest first.
func (s *Store) Parcels() (out []Parcel, err error) {
	rows, err := s.db.Query("SELECT " + parcelColumns + " FROM parcels ORDER BY created, n")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var p Parcel
		var created, checked, done int64
		if err := rows.Scan(&p.ID, &p.Number, &p.Name, &p.Postcode, &p.Country, &created, &p.Source, &p.Tracker, &p.Phase, &p.Courier, &p.DueFrom, &p.DueTo, &p.Last, &p.LastTime, &p.Problem, &checked, &done, &p.Link); err != nil {
			return nil, err
		}
		p.Created, p.Checked, p.Done = fromMillis(created), fromMillis(checked), fromMillis(done)
		out = append(out, p)
	}
	return out, rows.Err()
}

func applyParcels(tx *sql.Tx, c Change, now time.Time) error {
	for _, p := range c.AddParcels {
		if _, err := putParcel(tx, p); err != nil {
			return err
		}
	}
	for _, id := range c.StopParcels {
		if _, err := tx.Exec("UPDATE parcels SET done = ? WHERE id = ? AND done = 0", millis(now), id); err != nil {
			return err
		}
	}
	return nil
}

func fillParcels(tx *sql.Tx, snap Snapshot) error {
	for _, p := range snap.Parcels {
		if _, err := putParcel(tx, p); err != nil {
			return fmt.Errorf("parcel %s: %w", p.ID, err)
		}
	}
	return nil
}

// belongings returns the list items, places and parcels, for forgetting.
func (s *Store) belongings() (out []tied, err error) {
	todos, err := s.Todos()
	if err != nil {
		return nil, err
	}
	places, err := s.Places()
	if err != nil {
		return nil, err
	}
	parcels, err := s.Parcels()
	for _, t := range todos {
		out = append(out, tied{t.ID, t.Source, t.ID})
	}
	for _, p := range places {
		out = append(out, tied{p.ID, p.Source, p.ID})
	}
	for _, p := range parcels {
		out = append(out, tied{p.ID, p.Source, p.ID})
	}
	return out, err
}
