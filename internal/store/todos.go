package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Todo is something on one of the user's lists. One that is done or removed is
// kept, until it is forgotten.
type Todo struct {
	ID      string    `json:"id"`
	List    string    `json:"list"`
	Text    string    `json:"text"`
	Due     string    `json:"due,omitempty"` // yyyy-mm-dd
	Created time.Time `json:"created_at"`
	Source  string    `json:"source,omitempty"` // message ID it came from; none if added on the page
	Done    time.Time `json:"done_at,omitzero"`
	Removed time.Time `json:"removed_at,omitzero"`

	// On a shared list: who added it, and who ticked it off or removed it.
	By       string `json:"by,omitempty"`
	ClosedBy string `json:"closed_by,omitempty"`
}

// Open reports whether it is still to be done.
func (t Todo) Open() bool { return t.Done.IsZero() && t.Removed.IsZero() }

// TodoEdit replaces an item, if it is still as it was.
type TodoEdit struct{ Was, Now Todo }

// ErrTodoChanged is returned for an edit of an item that is no longer as it was.
var ErrTodoChanged = errors.New("that item has changed since")

const todoColumns = "id, list, text, due, created, source, done, removed, author, closer"

func putTodo(x execer, t Todo) (bool, error) {
	return inserted(x.Exec("INSERT INTO todos ("+todoColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING",
		t.ID, t.List, t.Text, t.Due, millis(t.Created), t.Source, millis(t.Done), millis(t.Removed), t.By, t.ClosedBy))
}

// PutTodo inserts an existing item (restore). It reports false if present.
func (s *Store) PutTodo(t Todo) (bool, error) { return putTodo(s.db, t) }

type queryer interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

func readTodos(q queryer, where string, args ...any) (out []Todo, err error) {
	rows, err := q.Query("SELECT "+todoColumns+" FROM todos "+where+" ORDER BY created, n", args...)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var t Todo
		var created, done, removed int64
		if err := rows.Scan(&t.ID, &t.List, &t.Text, &t.Due, &created, &t.Source, &done, &removed, &t.By, &t.ClosedBy); err != nil {
			return nil, err
		}
		t.Created, t.Done, t.Removed = fromMillis(created), fromMillis(done), fromMillis(removed)
		out = append(out, t)
	}
	return out, rows.Err()
}

// Todos returns the items of all lists, done and removed ones too, oldest first.
func (s *Store) Todos() ([]Todo, error) { return readTodos(s.db, "") }

// asItWas reports whether an item is still the same.
func asItWas(tx *sql.Tx, was Todo) (bool, error) {
	now, err := readTodos(tx, "WHERE id = ?", was.ID)
	return err == nil && len(now) == 1 && now[0] == was, err
}

func applyTodos(tx *sql.Tx, c Change) error {
	for _, l := range c.AddLists {
		if _, err := putList(tx, l); err != nil {
			return err
		}
	}
	for _, t := range c.DropTodos {
		if ok, err := asItWas(tx, t); err != nil {
			return err
		} else if !ok {
			return ErrTodoChanged
		}
		if _, err := tx.Exec("DELETE FROM todos WHERE id = ?", t.ID); err != nil {
			return err
		}
	}
	for _, t := range c.AddTodos {
		if _, err := putTodo(tx, t); err != nil {
			return err
		}
	}
	for _, e := range c.EditTodos {
		if ok, err := asItWas(tx, e.Was); err != nil {
			return err
		} else if !ok {
			return ErrTodoChanged
		}
		if _, err := tx.Exec("UPDATE todos SET list = ?, text = ?, due = ?, done = ?, removed = ?, closer = ? WHERE id = ?",
			e.Now.List, e.Now.Text, e.Now.Due, millis(e.Now.Done), millis(e.Now.Removed), e.Now.ClosedBy, e.Was.ID); err != nil {
			return err
		}
	}
	return nil
}

func fillTodos(tx *sql.Tx, snap Snapshot) error {
	for _, t := range snap.Todos {
		if _, err := putTodo(tx, t); err != nil {
			return fmt.Errorf("list item %s: %w", t.ID, err)
		}
	}
	return nil
}

// tied is something that forgetting can reach. Versions of one thing are a group.
type tied struct{ id, source, group string }

// single returns what has only one version.
func single(triggers []Trigger, cards []Card, wakings []Waking, todos []Todo, places []Place) (out []tied) {
	for _, t := range triggers {
		out = append(out, tied{t.ID, t.Source, t.ID})
	}
	for _, c := range cards {
		out = append(out, tied{c.ID, c.Source, c.ID})
	}
	for _, w := range wakings {
		out = append(out, tied{w.ID, w.Source, w.ID})
	}
	for _, t := range todos {
		out = append(out, tied{t.ID, t.Source, t.ID})
	}
	for _, p := range places {
		out = append(out, tied{p.ID, p.Source, p.ID})
	}
	return out
}
