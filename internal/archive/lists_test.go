package archive

import (
	"path/filepath"
	"testing"
	"time"

	"tuesdaisy/internal/store"
)

// A shared list comes back with who did what, also one with nothing on it.
func TestSharedListsAreBackedUp(t *testing.T) {
	at := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	fresh := func() *Archive {
		dir := t.TempDir()
		db, err := store.Open(filepath.Join(dir, "data.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return &Archive{Store: db, Dir: filepath.Join(dir, "backups"), Journal: filepath.Join(dir, "forget.jsonl")}
	}
	a := fresh()
	if added, err := a.Store.PutList(store.List{Name: "Groceries", By: "Anna", Created: at}); err != nil || !added {
		t.Fatal(added, err)
	}
	if added, err := a.Store.PutList(store.List{Name: "groceries", By: "Ben", Created: at}); err != nil || added {
		t.Fatal("two lists with one name:", added, err)
	}
	empty, err := a.Backup(at)
	if err != nil || empty == "" {
		t.Fatal(empty, err)
	}
	if _, err := a.Store.PutTodo(store.Todo{ID: "i1", List: "Groceries", Text: "milk", Created: at, Done: at, By: "Anna", ClosedBy: "Ben"}); err != nil {
		t.Fatal(err)
	}
	full, err := a.Backup(at.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	for path, items := range map[string]int{empty: 0, full: 1} {
		b := fresh()
		if _, err := b.Restore(path); err != nil {
			t.Fatal(err)
		}
		got, err := b.Store.Snapshot()
		if err != nil || len(got.Lists) != 1 || got.Lists[0].By != "Anna" || len(got.Todos) != items {
			t.Fatal(got.Lists, got.Todos, err)
		}
		if items == 1 && (got.Todos[0].By != "Anna" || got.Todos[0].ClosedBy != "Ben") {
			t.Fatal(got.Todos)
		}
	}
}
