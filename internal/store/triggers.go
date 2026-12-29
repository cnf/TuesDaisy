package store

import (
	"errors"
	"time"
)

// States of a Trigger.
const (
	Pending   = "pending"
	Done      = "done"
	Cancelled = "cancelled"
	Failed    = "failed"
)

// Trigger is something to do later: a reminder to send, or a check the
// assistant runs itself.
type Trigger struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"` // "remind" or "check"
	Text     string    `json:"text"`
	At       time.Time `json:"at"`
	Created  time.Time `json:"created_at"`
	Source   string    `json:"source,omitempty"` // message it came from
	Depth    int       `json:"depth,omitempty"`  // checks between it and the user
	Status   string    `json:"status"`
	Finished time.Time `json:"finished_at,omitzero"`
	Result   string    `json:"result,omitempty"` // message it sent
	Attempts int       `json:"attempts,omitempty"`
	Event    string    `json:"event,omitempty"` // UID of the event it was a reminder for
}

// Subscription is a device that wants notifications.
type Subscription struct {
	Endpoint string
	P256dh   string
	Auth     string
}

const triggerColumns = "id, kind, text, at, created, source, depth, status, finished, result, attempts, event"

func putTrigger(x execer, t Trigger) (bool, error) {
	return inserted(x.Exec("INSERT INTO triggers ("+triggerColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING",
		t.ID, t.Kind, t.Text, millis(t.At), millis(t.Created), t.Source, t.Depth, t.Status, millis(t.Finished), t.Result, t.Attempts, t.Event))
}

// PutTrigger adds a trigger (or restores one). It reports false if present.
func (s *Store) PutTrigger(t Trigger) (bool, error) { return putTrigger(s.db, t) }

// UpdateTrigger saves the new time or outcome of a pending trigger. It reports
// false if it was no longer pending.
func (s *Store) UpdateTrigger(t Trigger) (bool, error) {
	return inserted(s.db.Exec("UPDATE triggers SET at = ?, status = ?, finished = ?, result = ?, attempts = ? WHERE id = ? AND status = 'pending'",
		millis(t.At), t.Status, millis(t.Finished), t.Result, t.Attempts, t.ID))
}

func (s *Store) triggers(where string, args ...any) (out []Trigger, err error) {
	rows, err := s.db.Query("SELECT "+triggerColumns+" FROM triggers "+where, args...)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	out = []Trigger{}
	for rows.Next() {
		var t Trigger
		var at, created, finished int64
		if err := rows.Scan(&t.ID, &t.Kind, &t.Text, &at, &created, &t.Source, &t.Depth, &t.Status, &finished, &t.Result, &t.Attempts, &t.Event); err != nil {
			return nil, err
		}
		t.At, t.Created, t.Finished = fromMillis(at), fromMillis(created), fromMillis(finished)
		out = append(out, t)
	}
	return out, rows.Err()
}

// Triggers returns every trigger, oldest first.
func (s *Store) Triggers() ([]Trigger, error) { return s.triggers("ORDER BY created, n") }

// Waiting returns the pending triggers, soonest first.
func (s *Store) Waiting() ([]Trigger, error) {
	return s.triggers("WHERE status = 'pending' ORDER BY at, n")
}

// Subscribe adds or renews a device.
func (s *Store) Subscribe(sub Subscription) error {
	_, err := s.db.Exec("INSERT INTO subscriptions (endpoint, p256dh, auth) VALUES (?, ?, ?) ON CONFLICT (endpoint) DO UPDATE SET p256dh = excluded.p256dh, auth = excluded.auth",
		sub.Endpoint, sub.P256dh, sub.Auth)
	return err
}

// Unsubscribe removes a device.
func (s *Store) Unsubscribe(endpoint string) error {
	_, err := s.db.Exec("DELETE FROM subscriptions WHERE endpoint = ?", endpoint)
	return err
}

// Subscriptions lists the devices.
func (s *Store) Subscriptions() (out []Subscription, err error) {
	rows, err := s.db.Query("SELECT endpoint, p256dh, auth FROM subscriptions")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var sub Subscription
		if err := rows.Scan(&sub.Endpoint, &sub.P256dh, &sub.Auth); err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}
