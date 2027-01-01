package assistant

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"tuesdaisy/internal/archive"
	"tuesdaisy/internal/store"
)

// twoPeople have an assistant each, and share lists.
func twoPeople(t *testing.T) (anna, ben *fixture) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	both := &Shared{Store: db, Archive: &archive.Archive{Store: db, Dir: filepath.Join(dir, "backups"), Journal: filepath.Join(dir, "forget.jsonl")}}
	anna, ben = setup(t), setup(t)
	anna.Shared, ben.Shared = both, both
	anna.Me, ben.Me = func() string { return "Anna" }, func() string { return "Ben" }
	return anna, ben
}

func (f *fixture) item(t *testing.T, text string) TodoItem {
	t.Helper()
	all, err := f.Todos()
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range all {
		if one.Text == text {
			return one
		}
	}
	return TodoItem{}
}

func TestSharedList(t *testing.T) {
	anna, ben := twoPeople(t)
	anna.do(t, "todo_add", `{"items":["milk"],"list":"Groceries"}`)
	anna.do(t, "todo_add", `{"items":["gift for Ben"]}`)
	from := anna.todo(t, "milk").Source
	if ben.item(t, "milk").ID != "" {
		t.Fatal("seen before it was shared")
	}
	if err := anna.ShareList("groceries"); err != nil {
		t.Fatal(err)
	}
	milk := ben.item(t, "milk")
	if !milk.Shared || milk.By != "Anna" || milk.List != "Groceries" || milk.Source != "" {
		t.Fatalf("%+v", milk)
	}
	if ben.item(t, "gift for Ben").ID != "" || strings.Contains(ben.do(t, "todo_list", `{}`), "gift") {
		t.Fatal("a private item is seen")
	}
	if anna.lists(t) != "todo/gift for Ben" {
		t.Fatal("it is still on her own list too:", anna.lists(t))
	}
	// Forgetting the message leaves what it put on a shared list.
	if _, err := anna.Forget(from); err != nil || anna.item(t, "milk").ID == "" {
		t.Fatal("gone with the message:", err)
	}
	ben.do(t, "todo_add", `{"items":["eggs"],"list":"GROCERIES"}`)
	if eggs := anna.item(t, "eggs"); eggs.By != "Ben" || !eggs.Shared {
		t.Fatalf("%+v", eggs)
	}
	ben.do(t, "todo_change", `{"items":["`+milk.ID+`"],"status":"done"}`)
	if got := anna.item(t, "milk"); got.Done.IsZero() || got.ClosedBy != "Ben" || got.By != "Anna" {
		t.Fatalf("%+v", got)
	}
	if got, err := anna.ChangeTodo(milk.ID, TodoEdit{Status: todoOpen}); err != nil || got.ClosedBy != "" {
		t.Fatal(got, err)
	}
}

func TestMoveToAndFromAShared(t *testing.T) {
	anna, ben := twoPeople(t)
	if err := anna.ShareList("House"); err != nil {
		t.Fatal(err)
	}
	one, err := anna.AddTodo("", "fix tap", "")
	if err != nil {
		t.Fatal(err)
	}
	house, own := "house", "mine"
	if _, err := anna.ChangeTodo(one.ID, TodoEdit{List: &house}); err != nil || ben.item(t, "fix tap").By != "Anna" || anna.lists(t) != "" {
		t.Fatal(err, anna.lists(t))
	}
	if _, err := ben.ChangeTodo(one.ID, TodoEdit{List: &own}); err != nil || ben.lists(t) != "mine/fix tap" || anna.item(t, "fix tap").ID != "" {
		t.Fatal(err, ben.lists(t))
	}
}

// Ben has a list of his own with the name that Anna shares.
func TestSharedListWithTheSameName(t *testing.T) {
	anna, ben := twoPeople(t)
	own, err := ben.AddTodo("Groceries", "surprise cake", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := anna.ShareList("Groceries"); err != nil {
		t.Fatal(err)
	}
	// The page sends the list along with any change.
	text := "surprise pie"
	if _, err := ben.ChangeTodo(own.ID, TodoEdit{Text: &text, List: &own.List}); err != nil {
		t.Fatal(err)
	}
	if anna.item(t, text).ID != "" || ben.item(t, text).Shared {
		t.Fatal("it was shared by accident")
	}
}

func TestShareRefuses(t *testing.T) {
	anna, _ := twoPeople(t)
	if err := anna.ShareList("House"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "TODO", "house", strings.Repeat("x", 41)} {
		if err := anna.ShareList(name); !errors.Is(err, ErrTodo) {
			t.Error(name, err)
		}
	}
	if err := setup(t).ShareList("x"); !errors.Is(err, ErrTodo) {
		t.Error("shared with nobody:", err)
	}
}

func TestForgetOnASharedList(t *testing.T) {
	anna, ben := twoPeople(t)
	if err := anna.ShareList("House"); err != nil {
		t.Fatal(err)
	}
	one, err := anna.AddTodo("House", "zebra", "")
	if err != nil {
		t.Fatal(err)
	}
	ben.chat.then(call("forget", args(`{"items":[%q]}`, one.ID)), say("Gone."))
	if out := ben.send(t, "forget that"); out.Forgot.Todos != 1 || anna.item(t, "zebra").ID != "" {
		t.Fatal(out.Forgot)
	}
}

// After reading the web a change to a shared list waits too, and is off if the
// other person was first.
func TestSharedListAfterTheWeb(t *testing.T) {
	anna, ben := twoPeople(t)
	withWeb(t, anna)
	if err := anna.ShareList("House"); err != nil {
		t.Fatal(err)
	}
	anna.afterWeb(t, "todo_add", `{"items":["paint"],"list":"House"}`)
	if ben.item(t, "paint").ID != "" {
		t.Fatal("added without a tap")
	}
	if err := anna.Decide(anna.proposals(t)[0].ID, true); err != nil || ben.item(t, "paint").ID == "" {
		t.Fatal(err)
	}
	paint := ben.item(t, "paint")
	anna.afterWeb(t, "todo_change", `{"items":["`+paint.ID+`"],"status":"removed"}`)
	if _, err := ben.ChangeTodo(paint.ID, TodoEdit{Status: todoDone}); err != nil {
		t.Fatal(err)
	}
	if err := anna.Decide(anna.proposals(t)[0].ID, true); !errors.Is(err, ErrOutdated) {
		t.Fatal(err)
	}
}
