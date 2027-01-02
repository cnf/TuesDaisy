package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// States of a Proposal, besides Pending.
const (
	Approved = "approved"
	Rejected = "rejected"
	Outdated = "outdated" // approved, but what it was about had changed
	Direct   = "direct"   // done at once, as the user has allowed for that calendar
)

// Proposal is a change that waits for the user's word. It stays on record.
type Proposal struct {
	ID      string    `json:"id"`
	Created time.Time `json:"created_at"`
	Expires time.Time `json:"expires_at"`
	Source  string    `json:"source,omitempty"` // message it came from
	Text    string    `json:"text"`             // what the user is shown
	Change  string    `json:"change"`           // a Change, as JSON
	Status  string    `json:"status"`
	Decided time.Time `json:"decided_at,omitzero"`
}

// Content decodes the change.
func (p Proposal) Content() (c Change, err error) {
	if err := json.Unmarshal([]byte(p.Change), &c); err != nil {
		return c, fmt.Errorf("proposal %s: %w", p.ID, err)
	}
	return c, nil
}

// touches lists the notes, events, list items, places and parcels that the change is about.
func (c Change) touches() (ids []string) {
	for _, n := range c.Add {
		ids = append(ids, n.ID)
	}
	for _, e := range c.AddEvents {
		ids = append(ids, e.ID)
	}
	for _, r := range slices.Concat(c.Retire, c.RetireEvents) {
		ids = append(ids, r.ID)
	}
	for _, t := range c.AddTodos {
		ids = append(ids, t.ID)
	}
	for _, e := range c.EditTodos {
		ids = append(ids, e.Was.ID)
	}
	for _, p := range c.AddPlaces {
		ids = append(ids, p.ID)
	}
	for _, e := range c.EditPlaces {
		ids = append(ids, e.Was.ID)
	}
	for _, p := range c.AddParcels {
		ids = append(ids, p.ID)
	}
	ids = append(ids, c.StopParcels...)
	for _, t := range c.DropTodos {
		ids = append(ids, t.ID)
	}
	if c.Shared != nil {
		ids = append(ids, c.Shared.touches()...)
	}
	return ids
}

func putProposal(x execer, p Proposal) (bool, error) {
	return inserted(x.Exec("INSERT INTO proposals (id, created, expires, source, text, change, status, decided) VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING",
		p.ID, millis(p.Created), millis(p.Expires), p.Source, p.Text, p.Change, p.Status, millis(p.Decided)))
}

// PutProposal adds a proposal. It reports false if present.
func (s *Store) PutProposal(p Proposal) (bool, error) { return putProposal(s.db, p) }

// Proposals returns all of them, oldest first.
func (s *Store) Proposals() (out []Proposal, err error) {
	rows, err := s.db.Query("SELECT id, created, expires, source, text, change, status, decided FROM proposals ORDER BY created, n")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var p Proposal
		var created, expires, decided int64
		if err := rows.Scan(&p.ID, &created, &expires, &p.Source, &p.Text, &p.Change, &p.Status, &decided); err != nil {
			return nil, err
		}
		p.Created, p.Expires, p.Decided = fromMillis(created), fromMillis(expires), fromMillis(decided)
		out = append(out, p)
	}
	return out, rows.Err()
}

func decide(x execer, id, status string, now time.Time) (bool, error) {
	return inserted(x.Exec("UPDATE proposals SET status = ?, decided = ? WHERE id = ? AND status = 'pending'", status, millis(now), id))
}

// Reject closes a pending proposal. It reports false if it was not pending.
func (s *Store) Reject(id string, now time.Time) (bool, error) {
	return decide(s.db, id, Rejected, now)
}

// Outdate closes a pending proposal that can no longer be carried out.
func (s *Store) Outdate(id string, now time.Time) error {
	_, err := decide(s.db, id, Outdated, now)
	return err
}

// MarkDirect records that a change was made without asking.
func (s *Store) MarkDirect(id string, now time.Time) error {
	_, err := decide(s.db, id, Direct, now)
	return err
}

// Approve carries out a pending proposal, all or nothing, and returns its new
// state: Approved, Outdated if a note or event it was to replace is no longer
// there as it was, or "" if it was not pending.
func (s *Store) Approve(id string, c Change, now time.Time) (status string, err error) {
	err = s.transaction(func(tx *sql.Tx) error {
		current, err := unchanged(tx, c)
		if err != nil {
			return err
		}
		status = Outdated
		if current {
			status = Approved
		}
		if ok, err := decide(tx, id, status, now); err != nil {
			return err
		} else if !ok {
			status = ""
		}
		if status != Approved {
			return nil
		}
		return apply(tx, c, now)
	})
	return status, err
}

// unchanged reports whether everything that a change retires is still in force, and
// every list item and place it edits as it was.
func unchanged(tx *sql.Tx, c Change) (bool, error) {
	for query, list := range map[string][]Retirement{
		"SELECT COUNT(*) FROM notes WHERE id = ? AND retired = 0":  c.Retire,
		"SELECT COUNT(*) FROM events WHERE id = ? AND retired = 0": c.RetireEvents,
	} {
		for _, r := range list {
			var n int
			if err := tx.QueryRow(query, r.ID).Scan(&n); err != nil || n == 0 {
				return false, err
			}
		}
	}
	for _, e := range c.EditTodos {
		if ok, err := asItWas(tx, e.Was); err != nil || !ok {
			return false, err
		}
	}
	return placesAsWere(tx, c)
}
