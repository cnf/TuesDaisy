package assistant

import (
	"errors"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/store"
)

func (f *fixture) lists(t *testing.T) string {
	t.Helper()
	all, err := f.Store.Todos()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, one := range all {
		state := ""
		if !one.Removed.IsZero() {
			state = " removed"
		} else if !one.Done.IsZero() {
			state = " done"
		}
		out = append(out, one.List+"/"+todoText(one)+state)
	}
	return strings.Join(out, "|")
}

func (f *fixture) todo(t *testing.T, text string) store.Todo {
	t.Helper()
	all, err := f.Store.Todos()
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range all {
		if one.Text == text {
			return one
		}
	}
	t.Fatal("not there:", text)
	return store.Todo{}
}

func TestTodoTools(t *testing.T) {
	f := setup(t)
	if got := f.do(t, "todo_list", `{}`); !strings.Contains(got, "nothing there") {
		t.Fatal(got)
	}
	if got := f.do(t, "todo_add", `{"items":["milk"," brown \n bread "],"list":"Groceries"}`); !strings.Contains(got, "'Groceries' (2 open)") {
		t.Fatal(got)
	}
	f.do(t, "todo_add", `{"items":["call the plumber"],"due":"2027-06-11"}`)
	f.do(t, "todo_add", `{"items":["eggs"],"list":"groceries"}`)
	if got := f.lists(t); got != "Groceries/milk|Groceries/brown bread|todo/call the plumber (due 2027-06-11)|Groceries/eggs" {
		t.Fatal(got)
	}
	milk, plumber := f.todo(t, "milk"), f.todo(t, "call the plumber")
	if milk.Source == "" {
		t.Fatal("it does not know where it came from")
	}
	if got := f.do(t, "todo_list", `{"list":"GROCERIES"}`); !strings.Contains(got, milk.ID) || strings.Contains(got, "- ["+plumber.ID) {
		t.Fatal(got)
	}
	if got := f.do(t, "todo_change", `{"items":["`+milk.ID+`","`+plumber.ID+`"],"status":"done"}`); !strings.Contains(got, "tick off") {
		t.Fatal(got)
	}
	if got := f.do(t, "todo_list", `{"status":"done"}`); !strings.Contains(got, "milk, done ") || strings.Contains(got, "eggs") {
		t.Fatal(got)
	}
	eggs := f.todo(t, "eggs")
	f.do(t, "todo_change", `{"items":["`+eggs.ID+`"],"text":"six eggs","list":"todo","due":"2027-06-08"}`)
	f.do(t, "todo_change", `{"items":["`+eggs.ID+`"],"due":"none"}`)
	f.do(t, "todo_change", `{"items":["`+f.todo(t, "brown bread").ID+`"],"status":"removed"}`)
	if got := f.lists(t); got != "Groceries/milk done|Groceries/brown bread removed|todo/call the plumber (due 2027-06-11) done|todo/six eggs" {
		t.Fatal(got)
	}
	before := f.lists(t)
	for args, want := range map[string]string{
		`{"items":[]}`: "1 to 30", `{"items":["i0"],"status":"done"}`: "no such item", `{"items":["` + milk.ID + `"],"status":"done"}`: "already",
		`{"items":["` + milk.ID + `","` + eggs.ID + `"],"text":"x"}`: "one item", `{"items":["` + milk.ID + `"],"due":"Friday"}`: "yyyy-mm-dd",
	} {
		if got := f.do(t, "todo_change", args); !strings.Contains(got, want) {
			t.Errorf("%s: %s", args, got)
		}
	}
	if got := f.lists(t); got != before {
		t.Fatal(got)
	}
}

// After reading the web a change waits for the user, and is off if the item is
// not as it was.
func TestTodosAfterTheWeb(t *testing.T) {
	f := setup(t)
	withWeb(t, f)
	f.do(t, "todo_add", `{"items":["milk"]}`)
	if got := f.afterWeb(t, "todo_add", `{"items":["buy gold"]}`); !strings.Contains(got, "approval") || f.lists(t) != "todo/milk" {
		t.Fatal(got, f.lists(t))
	}
	p := f.proposals(t)[0]
	if p.Text != "Add to the list 'todo': buy gold" {
		t.Fatal(p.Text)
	}
	if err := f.Decide(p.ID, true); err != nil || f.lists(t) != "todo/milk|todo/buy gold" {
		t.Fatal(err, f.lists(t))
	}
	milk := f.todo(t, "milk")
	for range 2 {
		f.afterWeb(t, "todo_change", `{"items":["`+milk.ID+`"],"status":"removed"}`)
	}
	waiting := f.proposals(t)[0]
	if waiting.Status != store.Pending || !strings.Contains(waiting.Text, "'milk' on 'todo': remove") {
		t.Fatal(waiting)
	}
	text := "oat milk"
	if _, err := f.ChangeTodo(milk.ID, TodoEdit{Text: &text}); err != nil {
		t.Fatal(err)
	}
	if err := f.Decide(waiting.ID, true); !errors.Is(err, ErrOutdated) || f.lists(t) != "todo/oat milk|todo/buy gold" {
		t.Fatal(err, f.lists(t))
	}
}

func TestTodosOnThePage(t *testing.T) {
	f := setup(t)
	one, err := f.AddTodo(" TODO ", "x", "")
	if err != nil || one.List != "todo" || one.Source != "" {
		t.Fatal(one, err)
	}
	if got, err := f.ChangeTodo(one.ID, TodoEdit{Status: "done"}); err != nil || got.Done.IsZero() {
		t.Fatal(got, err)
	}
	if got, err := f.ChangeTodo(one.ID, TodoEdit{Status: "open"}); err != nil || got != one {
		t.Fatal("not as it was:", got, err)
	}
	if _, err := f.ChangeTodo("i0", TodoEdit{Status: "done"}); !errors.Is(err, ErrNoTodo) {
		t.Fatal(err)
	}
	for _, bad := range [][3]string{{"", " ", ""}, {"", strings.Repeat("x", 301), ""}, {strings.Repeat("x", 41), "x", ""}, {"", "x", "tomorrow"}} {
		if _, err := f.AddTodo(bad[0], bad[1], bad[2]); !errors.Is(err, ErrTodo) {
			t.Error(bad, err)
		}
	}
	if _, err := f.ChangeTodo(one.ID, TodoEdit{Status: "removed"}); err != nil {
		t.Fatal(err)
	}
	if got, err := f.Todos(); err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
	f.now = f.now.Add(closedLasts + time.Minute)
	if got, err := f.Todos(); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}

func TestForgetTodo(t *testing.T) {
	f := setup(t)
	f.do(t, "todo_add", `{"items":["zebra"]}`)
	f.do(t, "todo_add", `{"items":["milk"]}`)
	f.chat.then(call("forget", args(`{"items":[%q]}`, f.todo(t, "zebra").ID)), say("Gone."))
	if out := f.send(t, "forget that"); out.Forgot.Todos != 1 || f.lists(t) != "todo/milk" {
		t.Fatal(out.Forgot, f.lists(t))
	}
	// The message it came from takes the item along.
	if _, err := f.Forget(f.todo(t, "milk").Source); err != nil || f.lists(t) != "" {
		t.Fatal(err, f.lists(t))
	}
}

// What is due is always in view, by the user's day, which ends at 04:00.
func TestDueTodosInView(t *testing.T) {
	f := setup(t)
	if got := f.writes(t, 8, 12, 0, "hi"); strings.Contains(got, "The user's lists") {
		t.Fatal(got)
	}
	for text, due := range map[string]string{"late one": "2027-06-07", "now one": "2027-06-08", "next one": "2027-06-09", "far one": "2027-06-10", "loose one": ""} {
		if _, err := f.AddTodo("", text, due); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.ChangeTodo(f.todo(t, "next one").ID, TodoEdit{Status: "done"}); err != nil {
		t.Fatal(err)
	}
	got := f.writes(t, 8, 13, 0, "hi")
	for _, want := range []string{"'todo' (4 open)", "late one, overdue since 2027-06-07", "now one, due today"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %s", want, got)
		}
	}
	for _, no := range []string{"next one", "far one", "loose one"} {
		if strings.Contains(got, no) {
			t.Errorf("%q in %s", no, got)
		}
	}
	if got := f.writes(t, 9, 3, 0, "hi"); !strings.Contains(got, "now one, due today") {
		t.Error("the day ended at midnight:", got)
	}
	if got := f.writes(t, 9, 5, 0, "hi"); !strings.Contains(got, "now one, overdue") || !strings.Contains(got, "far one, due tomorrow") {
		t.Error(got)
	}
	for range dueShown {
		if _, err := f.AddTodo("", "many", "2027-06-09"); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.writes(t, 9, 12, 0, "hi"); !strings.Contains(got, "(3 more are due") {
		t.Error(got)
	}
}

func TestBriefHasWhatIsDue(t *testing.T) {
	f := withBrief(t)
	if _, err := f.AddTodo("", "call the plumber", "2027-06-08"); err != nil {
		t.Fatal(err)
	}
	f.at(8, 10, 1)
	f.chat.then(say("Call the plumber."))
	f.run(0)
	if len(f.chat.seen) == 0 {
		t.Fatal("no brief")
	}
	if got := last(f.chat.seen[len(f.chat.seen)-1]); !strings.Contains(got, briefs) || !strings.Contains(got, "call the plumber, due today") {
		t.Fatal(got)
	}
}

func TestCleanupSeesTodos(t *testing.T) {
	f := setup(t)
	f.send(t, "hi")
	if _, err := f.AddTodo("Groceries", "milk", ""); err != nil {
		t.Fatal(err)
	}
	f.tidy.then(say(`{"add":[],"remove":[{"id":"` + f.todo(t, "milk").ID + `","reason":"x"}]}`))
	if _, err := f.Cleanup(t.Context(), "night"); err != nil {
		t.Fatal(err)
	}
	if got := last(f.tidy.seen[0]); !strings.Contains(got, "Groceries] milk") {
		t.Fatal(got)
	}
	if got := f.lists(t); got != "Groceries/milk" {
		t.Fatal("the cleanup changed a list:", got)
	}
}
