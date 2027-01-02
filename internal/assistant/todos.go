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
	todoLook = tool("todo_list", "Look at the user's lists: what is open, or what was done lately and when. When the user asks to see one list, call this with its name: that also puts it up as a card.",
		`"list":{"type":"string","description":"omit for all"},"status":{"type":"string","enum":["open","done"],"description":"open if omitted"}`, ``)
	listShare = tool("list_share", "Share one of the user's lists with everyone in the household, with all that is on it, or start a shared one under a new name. Only when they ask for it.",
		`"list":{"type":"string"}`, `"list"`)
)

// TodoEdit is a change to an item. What is nil or empty stays as it is.
type TodoEdit struct {
	Text   *string `json:"text"`
	List   *string `json:"list"`
	Due    *string `json:"due"` // empty for none
	Status string  `json:"status"`
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// cleanTodo checks and normalises an item. With place it also settles which list
// the name means: a shared one goes first, and one that is there already keeps the
// way its name was first written.
func (a *Assistant) cleanTodo(l listed, t *TodoItem, place bool) error {
	t.Text = oneLine(a.Secrets.Censor(t.Text))
	if place {
		t.List = cmp.Or(oneLine(a.Secrets.Censor(t.List)), usualList)
		name, shared := l.sharedName(t.List)
		if t.Shared = shared; shared {
			t.List = name
		} else if i := slices.IndexFunc(l.items, func(o TodoItem) bool { return !o.Shared && strings.EqualFold(o.List, t.List) }); i >= 0 {
			t.List = l.items[i].List
		} else if strings.EqualFold(t.List, usualList) {
			t.List = usualList
		}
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

func (a *Assistant) newTodo(l listed, list, text, due, source string) (TodoItem, error) {
	t := TodoItem{Todo: store.Todo{ID: store.NewID("i"), List: list, Text: text, Due: due, Created: a.Now().UTC().Truncate(time.Millisecond), Source: source}}
	return t, a.cleanTodo(l, &t, true)
}

// editTodo works out what an item becomes.
func (a *Assistant) editTodo(l listed, was TodoItem, e TodoEdit) (TodoItem, error) {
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
		t.Done, t.Removed, t.ClosedBy = time.Time{}, time.Time{}, ""
	case todoDone:
		t.Removed = time.Time{}
		if t.Done.IsZero() {
			t.Done, t.ClosedBy = now, a.me()
		}
	case todoRemoved:
		if t.Removed.IsZero() {
			t.Removed, t.ClosedBy = now, a.me()
		}
	default:
		return t, fmt.Errorf("%w: the status is open, done or removed", ErrTodo)
	}
	if !t.Shared {
		t.ClosedBy = ""
	}
	// The page sends the list along with every change, and that must not move it.
	return t, a.cleanTodo(l, &t, t.List != was.List)
}

func findTodo(all []TodoItem, id string) (TodoItem, error) {
	if i := slices.IndexFunc(all, func(t TodoItem) bool { return t.ID == id }); i >= 0 {
		return all[i], nil
	}
	return TodoItem{}, fmt.Errorf("%w: %q", ErrNoTodo, id)
}

// Todos returns what is on the lists, and what was done or removed lately.
func (a *Assistant) Todos() ([]TodoItem, error) {
	all, err := a.listed()
	since := a.Now().Add(-closedLasts)
	out := []TodoItem{}
	for _, t := range all.items {
		if t.Open() || t.Done.After(since) || t.Removed.After(since) {
			out = append(out, t)
		}
	}
	return out, err
}

// AddTodo puts something on a list for the user, on the page.
func (a *Assistant) AddTodo(list, text, due string) (TodoItem, error) {
	l, err := a.listed()
	if err != nil {
		return TodoItem{}, err
	}
	t, err := a.newTodo(l, list, text, due, "")
	if err != nil {
		return t, err
	}
	var c store.Change
	t = a.addItem(&c, t)
	return t, a.apply(c, a.Now())
}

// ChangeTodo changes an item for the user, on the page.
func (a *Assistant) ChangeTodo(id string, e TodoEdit) (TodoItem, error) {
	l, err := a.listed()
	if err != nil {
		return TodoItem{}, err
	}
	was, err := findTodo(l.items, id)
	if err != nil {
		return was, err
	}
	now, err := a.editTodo(l, was, e)
	if err != nil || now == was {
		return now, err
	}
	var c store.Change
	now = a.editItem(&c, was, now)
	return now, a.apply(c, a.Now())
}

func todoText(t store.Todo) string {
	if t.Due != "" {
		return t.Text + " (due " + t.Due + ")"
	}
	return t.Text
}

// planTodos works out what a tool call does to the lists.
func (a *Assistant) planTodos(t *turn, name string, in input) (alteration, error) {
	if name == "list_share" {
		return a.planShare(in.List)
	}
	if len(in.Items) == 0 || len(in.Items) > maxTodos {
		return alteration{}, fmt.Errorf("give 1 to %d items", maxTodos)
	}
	l, err := a.listed()
	if err != nil {
		return alteration{}, err
	}
	if name == "todo_add" {
		return a.addTodos(t, l, in)
	}
	return a.changeTodos(l, in)
}

func (a *Assistant) addTodos(t *turn, l listed, in input) (out alteration, err error) {
	if in.Due == noDue {
		in.Due = ""
	}
	var ids, texts []string
	list := ""
	for _, text := range in.Items {
		one, err := a.newTodo(l, in.List, text, in.Due, t.current)
		if err != nil {
			return out, err
		}
		one = a.addItem(&out.change, one)
		l.items = append(l.items, one)
		ids, texts, list = append(ids, one.ID+" "+todoText(one.Todo)), append(texts, todoText(one.Todo)), one.listName()
	}
	out.done = fmt.Sprintf("added to the list %s: %s. %s", list, strings.Join(ids, "; "), listNames(l))
	out.text = "Add to the list " + list + ": " + strings.Join(texts, "\n")
	return out, nil
}

func (a *Assistant) changeTodos(l listed, in input) (out alteration, err error) {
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
		was, err := findTodo(l.items, id)
		if err != nil {
			return out, err
		}
		now, err := a.editTodo(l, was, edit)
		if err != nil {
			return out, err
		}
		if now != was {
			a.editItem(&out.change, was, now)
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
func editText(was, now TodoItem) string {
	text := "'" + todoText(was.Todo) + "' on " + was.listName()
	var what []string
	switch {
	case !now.Removed.IsZero() && was.Removed.IsZero():
		what = append(what, "remove")
	case !now.Done.IsZero() && was.Done.IsZero():
		what = append(what, "tick off")
	case now.Open() && !was.Open():
		what = append(what, "put back")
	}
	if todoText(now.Todo) != todoText(was.Todo) {
		what = append(what, "becomes '"+todoText(now.Todo)+"'")
	}
	if now.listName() != was.listName() {
		what = append(what, "moves to "+now.listName())
	}
	return text + ": " + strings.Join(what, ", ")
}

// listName is the list of an item, for the model and the user.
func (t TodoItem) listName() string {
	if t.Shared {
		return "'" + t.List + "' (shared)"
	}
	return "'" + t.List + "'"
}

// listNames says which lists have something open, and which are shared.
func listNames(l listed) string {
	count := map[string]int{}
	for _, s := range l.shared {
		count[TodoItem{store.Todo{List: s.Name}, true}.listName()] = 0
	}
	for _, t := range l.items {
		if t.Open() {
			count[t.listName()]++
		}
	}
	if len(count) == 0 {
		return "Nothing is open on any list."
	}
	var out []string
	for _, name := range slices.Sorted(maps.Keys(count)) {
		out = append(out, fmt.Sprintf("%s (%d open)", name, count[name]))
	}
	return "Lists: " + strings.Join(out, ", ") + "."
}

// todoLines is what the model always sees of the lists: what is due by tomorrow,
// and which lists there are.
func (a *Assistant) todoLines(now time.Time) (string, error) {
	all, err := a.listed()
	if err != nil {
		return "", err
	}
	open := slices.DeleteFunc(slices.Clone(all.items), func(t TodoItem) bool { return !t.Open() })
	if len(open)+len(all.shared) == 0 {
		return "", nil
	}
	today, tomorrow := Today(now), dayStart(now).AddDate(0, 0, 1).Format(time.DateOnly)
	due := slices.DeleteFunc(slices.Clone(open), func(t TodoItem) bool { return t.Due == "" || t.Due > tomorrow })
	slices.SortStableFunc(due, func(x, y TodoItem) int { return strings.Compare(x.Due, y.Due) })
	var b strings.Builder
	b.WriteString("The user's lists. " + listNames(all) + "\n")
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
		if in.List != "" && !t.unattended {
			if err := a.showList(in.List); err != nil {
				return "", err
			}
		}
		return a.listTodos(in)
	case "place_list":
		return a.listPlaces(ctx, t, in)
	case "parcel_list":
		return a.listParcels(ctx, t)
	case "town_here":
		return a.townHere(ctx, t)
	case "explain_self":
		return a.explain(in.Topic)
	case "read_guide":
		return a.readGuide(in.Section)
	case "file_find", "file_save", "file_change", "file_download", "file_read":
		return a.files(ctx, t, name, in)
	case "music_status", "music_search", "music_play", "music_control":
		return a.music(ctx, t, name, in)
	}
	return a.listEvents(in)
}

func (a *Assistant) listTodos(in input) (string, error) {
	all, err := a.listed()
	if err != nil {
		return "", err
	}
	done := in.Status == todoDone
	found := slices.DeleteFunc(slices.Clone(all.items), func(t TodoItem) bool {
		wanted := t.Open()
		if done {
			wanted = !t.Done.IsZero() && t.Removed.IsZero()
		}
		return !wanted || (in.List != "" && !strings.EqualFold(oneLine(in.List), t.List))
	})
	if done {
		slices.SortStableFunc(found, func(x, y TodoItem) int { return y.Done.Compare(x.Done) })
	}
	var b strings.Builder
	for _, t := range found[:min(len(found), todosShown)] {
		fmt.Fprintf(&b, "- [%s, %s] %s", t.ID, t.List, todoText(t.Todo))
		if t.By != "" {
			b.WriteString(", added by " + t.By)
		}
		if done {
			b.WriteString(", done " + t.Done.In(a.Now().Location()).Format(stamp))
			if t.ClosedBy != "" {
				b.WriteString(" by " + t.ClosedBy)
			}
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
