package assistant

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"tuesdaisy/internal/store"
)

const (
	usualList    = "todo"
	maxTodoRunes = 300
	maxListRunes = 40
	maxTodos     = 30                  // changed at once
	todosShown   = 100                 // to the model
	dueShown     = 20                  // with every message
	closedLasts  = 30 * 24 * time.Hour // on the page, after it was done or removed
	noDue        = "none"

	todoOpen    = "open"
	todoDone    = "done"
	todoRemoved = "removed"
)

// Reasons why a list stays as it is.
var (
	ErrNoTodo = errors.New("no such item on a list")
	ErrTodo   = errors.New("not possible")
)

var (
	todoAdd = tool("todo_add", "Put things on one of the user's lists, only when they ask for it. A new name makes a new list.",
		`"items":{"type":"array","items":{"type":"string"},"description":"one short line each"},"list":{"type":"string","description":"todo if omitted"},`+
			`"due":{"type":"string","description":"yyyy-mm-dd, the day all of these should be done; omit if the user gave none"}`, `"items"`)
	todoChange = tool("todo_change", "Tick off, change, move or remove items of the user's lists. Pass only what changes. Get the ids from todo_list.",
		`"items":{"type":"array","items":{"type":"string"},"description":"ids"},"status":{"type":"string","enum":["open","done","removed"]},`+
			`"text":{"type":"string","description":"new text, for one item only"},"list":{"type":"string","description":"list to move to"},`+
			`"due":{"type":"string","description":"yyyy-mm-dd, or none"}`, `"items"`)
	todoLook = tool("todo_list", "Look at the user's lists: what is open, or what was done lately and when.",
		`"list":{"type":"string","description":"omit for all"},"status":{"type":"string","enum":["open","done"],"description":"open if omitted"}`, ``)
)

// TodoEdit is a change to an item. What is nil or empty stays as it is.
type TodoEdit struct {
	Text   *string `json:"text"`
	List   *string `json:"list"`
	Due    *string `json:"due"` // empty for none
	Status string  `json:"status"`
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// cleanTodo checks and normalises an item. A list that is there already keeps the
// way its name was first written.
func (a *Assistant) cleanTodo(all []store.Todo, t *store.Todo) error {
	t.Text, t.List = oneLine(a.Secrets.Censor(t.Text)), cmp.Or(oneLine(a.Secrets.Censor(t.List)), usualList)
	if i := slices.IndexFunc(all, func(o store.Todo) bool { return strings.EqualFold(o.List, t.List) }); i >= 0 {
		t.List = all[i].List
	} else if strings.EqualFold(t.List, usualList) {
		t.List = usualList
	}
	switch {
	case t.Text == "" || len([]rune(t.Text)) > maxTodoRunes:
		return fmt.Errorf("%w: an item is one line of at most %d characters", ErrTodo, maxTodoRunes)
	case len([]rune(t.List)) > maxListRunes:
		return fmt.Errorf("%w: the name of a list has at most %d characters", ErrTodo, maxListRunes)
	case t.Due == "":
		return nil
	}
	if _, err := time.Parse(time.DateOnly, t.Due); err != nil {
		return fmt.Errorf("%w: the day must be yyyy-mm-dd, not %q", ErrTodo, t.Due)
	}
	return nil
}

func (a *Assistant) newTodo(all []store.Todo, list, text, due, source string) (store.Todo, error) {
	t := store.Todo{ID: store.NewID("i"), List: list, Text: text, Due: due, Created: a.Now().UTC().Truncate(time.Millisecond), Source: source}
	return t, a.cleanTodo(all, &t)
}

// editTodo works out what an item becomes.
func (a *Assistant) editTodo(all []store.Todo, was store.Todo, e TodoEdit) (store.Todo, error) {
	t, now := was, a.Now().UTC().Truncate(time.Millisecond)
	for _, one := range []struct {
		to   *string
		from *string
	}{{&t.Text, e.Text}, {&t.List, e.List}, {&t.Due, e.Due}} {
		if one.from != nil {
			*one.to = *one.from
		}
	}
	switch e.Status {
	case "":
	case todoOpen:
		t.Done, t.Removed = time.Time{}, time.Time{}
	case todoDone:
		t.Removed = time.Time{}
		if t.Done.IsZero() {
			t.Done = now
		}
	case todoRemoved:
		if t.Removed.IsZero() {
			t.Removed = now
		}
	default:
		return t, fmt.Errorf("%w: the status is open, done or removed", ErrTodo)
	}
	return t, a.cleanTodo(all, &t)
}

func findTodo(all []store.Todo, id string) (store.Todo, error) {
	if i := slices.IndexFunc(all, func(t store.Todo) bool { return t.ID == id }); i >= 0 {
		return all[i], nil
	}
	return store.Todo{}, fmt.Errorf("%w: %q", ErrNoTodo, id)
}

// Todos returns what is on the lists, and what was done or removed lately.
func (a *Assistant) Todos() ([]store.Todo, error) {
	all, err := a.Store.Todos()
	since := a.Now().Add(-closedLasts)
	out := []store.Todo{}
	for _, t := range all {
		if t.Open() || t.Done.After(since) || t.Removed.After(since) {
			out = append(out, t)
		}
	}
	return out, err
}

// AddTodo puts something on a list for the user, on the page.
func (a *Assistant) AddTodo(list, text, due string) (store.Todo, error) {
	all, err := a.Store.Todos()
	if err != nil {
		return store.Todo{}, err
	}
	t, err := a.newTodo(all, list, text, due, "")
	if err != nil {
		return t, err
	}
	return t, a.Store.Apply(store.Change{AddTodos: []store.Todo{t}}, a.Now())
}

// ChangeTodo changes an item for the user, on the page.
func (a *Assistant) ChangeTodo(id string, e TodoEdit) (store.Todo, error) {
	all, err := a.Store.Todos()
	if err != nil {
		return store.Todo{}, err
	}
	was, err := findTodo(all, id)
	if err != nil {
		return was, err
	}
	now, err := a.editTodo(all, was, e)
	if err != nil || now == was {
		return now, err
	}
	return now, a.Store.Apply(store.Change{EditTodos: []store.TodoEdit{{Was: was, Now: now}}}, a.Now())
}

func todoText(t store.Todo) string {
	if t.Due != "" {
		return t.Text + " (due " + t.Due + ")"
	}
	return t.Text
}

// planTodos works out what a tool call does to the lists.
func (a *Assistant) planTodos(t *turn, name string, in input) (alteration, error) {
	if len(in.Items) == 0 || len(in.Items) > maxTodos {
		return alteration{}, fmt.Errorf("give 1 to %d items", maxTodos)
	}
	all, err := a.Store.Todos()
	if err != nil {
		return alteration{}, err
	}
	if name == "todo_add" {
		return a.addTodos(t, all, in)
	}
	return a.changeTodos(all, in)
}

func (a *Assistant) addTodos(t *turn, all []store.Todo, in input) (out alteration, err error) {
	if in.Due == noDue {
		in.Due = ""
	}
	var ids, texts []string
	list := ""
	for _, text := range in.Items {
		one, err := a.newTodo(all, in.List, text, in.Due, t.current)
		if err != nil {
			return out, err
		}
		out.change.AddTodos = append(out.change.AddTodos, one)
		ids, texts, list = append(ids, one.ID+" "+todoText(one)), append(texts, todoText(one)), one.List
	}
	out.done = fmt.Sprintf("added to the list '%s': %s. %s", list, strings.Join(ids, "; "), listNames(append(all, out.change.AddTodos...)))
	out.text = "Add to the list '" + list + "': " + strings.Join(texts, "\n")
	return out, nil
}

func (a *Assistant) changeTodos(all []store.Todo, in input) (out alteration, err error) {
	edit := TodoEdit{Status: in.Status}
	if in.Text != "" {
		if len(in.Items) > 1 {
			return out, errors.New("a new text is for one item")
		}
		edit.Text = &in.Text
	}
	if in.List != "" {
		edit.List = &in.List
	}
	if in.Due != "" {
		due := strings.TrimSuffix(in.Due, noDue)
		edit.Due = &due
	}
	var lines []string
	for _, id := range slices.Compact(slices.Sorted(slices.Values(in.Items))) {
		was, err := findTodo(all, id)
		if err != nil {
			return out, err
		}
		now, err := a.editTodo(all, was, edit)
		if err != nil {
			return out, err
		}
		if now != was {
			out.change.EditTodos = append(out.change.EditTodos, store.TodoEdit{Was: was, Now: now})
			lines = append(lines, editText(was, now))
		}
	}
	if len(lines) == 0 {
		return out, errors.New("it is like that already")
	}
	out.done, out.text = "done: "+strings.Join(lines, "; "), "Change your lists: "+strings.Join(lines, "\n")
	return out, nil
}

// editText says what an edit does, for the user to agree to.
func editText(was, now store.Todo) string {
	text := "'" + todoText(was) + "' on '" + was.List + "'"
	var what []string
	switch {
	case !now.Removed.IsZero() && was.Removed.IsZero():
		what = append(what, "remove")
	case !now.Done.IsZero() && was.Done.IsZero():
		what = append(what, "tick off")
	case now.Open() && !was.Open():
		what = append(what, "put back")
	}
	if todoText(now) != todoText(was) {
		what = append(what, "becomes '"+todoText(now)+"'")
	}
	if now.List != was.List {
		what = append(what, "moves to '"+now.List+"'")
	}
	return text + ": " + strings.Join(what, ", ")
}

// listNames says which lists have something open.
func listNames(all []store.Todo) string {
	count := map[string]int{}
	for _, t := range all {
		if t.Open() {
			count[t.List]++
		}
	}
	if len(count) == 0 {
		return "Nothing is open on any list."
	}
	var out []string
	for _, name := range slices.Sorted(maps.Keys(count)) {
		out = append(out, fmt.Sprintf("'%s' (%d open)", name, count[name]))
	}
	return "Lists: " + strings.Join(out, ", ") + "."
}

// todoLines is what the model always sees of the lists: what is due by tomorrow,
// and which lists there are.
func (a *Assistant) todoLines(now time.Time) (string, error) {
	all, err := a.Store.Todos()
	if err != nil {
		return "", err
	}
	open := slices.DeleteFunc(all, func(t store.Todo) bool { return !t.Open() })
	if len(open) == 0 {
		return "", nil
	}
	today, tomorrow := Today(now), dayStart(now).AddDate(0, 0, 1).Format(time.DateOnly)
	due := slices.DeleteFunc(slices.Clone(open), func(t store.Todo) bool { return t.Due == "" || t.Due > tomorrow })
	slices.SortStableFunc(due, func(x, y store.Todo) int { return strings.Compare(x.Due, y.Due) })
	var b strings.Builder
	b.WriteString("The user's lists. " + listNames(open) + "\n")
	for _, t := range due[:min(len(due), dueShown)] {
		when := "due tomorrow"
		switch {
		case t.Due < today:
			when = "overdue since " + t.Due
		case t.Due == today:
			when = "due today"
		}
		fmt.Fprintf(&b, "- [%s, %s] %s, %s\n", t.ID, t.List, t.Text, when)
	}
	if len(due) > dueShown {
		fmt.Fprintf(&b, "(%d more are due; see todo_list)\n", len(due)-dueShown)
	}
	return b.String(), nil
}

// lookThrough runs the tools that list what the user has.
func (a *Assistant) lookThrough(ctx context.Context, t *turn, name string, in input) (string, error) {
	switch name {
	case "todo_list":
		return a.listTodos(in)
	case "place_list":
		return a.listPlaces(ctx, t, in)
	case "town_here":
		return a.townHere(ctx, t)
	}
	return a.listEvents(in)
}

func (a *Assistant) listTodos(in input) (string, error) {
	all, err := a.Store.Todos()
	if err != nil {
		return "", err
	}
	done := in.Status == todoDone
	found := slices.DeleteFunc(slices.Clone(all), func(t store.Todo) bool {
		wanted := t.Open()
		if done {
			wanted = !t.Done.IsZero() && t.Removed.IsZero()
		}
		return !wanted || (in.List != "" && !strings.EqualFold(oneLine(in.List), t.List))
	})
	if done {
		slices.SortStableFunc(found, func(x, y store.Todo) int { return y.Done.Compare(x.Done) })
	}
	var b strings.Builder
	for _, t := range found[:min(len(found), todosShown)] {
		fmt.Fprintf(&b, "- [%s, %s] %s", t.ID, t.List, todoText(t))
		if done {
			b.WriteString(", done " + t.Done.In(a.Now().Location()).Format(stamp))
		}
		b.WriteString("\n")
	}
	switch {
	case len(found) == 0:
		b.WriteString("nothing there\n")
	case len(found) > todosShown:
		fmt.Fprintf(&b, "(%d more not shown)\n", len(found)-todosShown)
	}
	return b.String() + listNames(all), nil
}
