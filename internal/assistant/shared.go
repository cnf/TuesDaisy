package assistant

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"tuesdaisy/internal/archive"
	"tuesdaisy/internal/store"
)

// Shared is what the people of a household have together. It is apart from what
// each has for themselves, and holds only what was shared on purpose.
type Shared struct {
	Store   *store.Store
	Archive *archive.Archive
	Company func() bool // whether there is anyone to share with; nil means yes
}

// TodoItem is something on a list, the user's own or a shared one.
type TodoItem struct {
	store.Todo
	Shared bool `json:"shared,omitempty"`
}

// listed is everything on the lists that the user can see.
type listed struct {
	items  []TodoItem
	shared []store.List // there also with nothing on them
}

func (a *Assistant) listed() (out listed, err error) {
	own, err := a.Store.Todos()
	if err != nil {
		return out, err
	}
	for _, t := range own {
		out.items = append(out.items, TodoItem{Todo: t})
	}
	if a.Shared == nil {
		return out, nil
	}
	if out.shared, err = a.Shared.Store.Lists(); err != nil {
		return out, err
	}
	all, err := a.Shared.Store.Todos()
	for _, t := range all {
		out.items = append(out.items, TodoItem{t, true})
	}
	return out, err
}

// sharedName finds a shared list, however its name is written.
func (l listed) sharedName(name string) (string, bool) {
	i := slices.IndexFunc(l.shared, func(s store.List) bool { return strings.EqualFold(s.Name, name) })
	if i < 0 {
		return "", false
	}
	return l.shared[i].Name, true
}

// me is the user's name, for the others.
func (a *Assistant) me() string {
	if a.Me == nil {
		return ""
	}
	return a.Me()
}

// together is the part of a change that is for the household.
func together(c *store.Change) *store.Change {
	if c.Shared == nil {
		c.Shared = &store.Change{}
	}
	return c.Shared
}

// addItem puts a new item where it belongs. On a shared list it does not say which
// message it came from, so that forgetting that message leaves it.
func (a *Assistant) addItem(c *store.Change, t TodoItem) TodoItem {
	if !t.Shared {
		t.By, t.ClosedBy = "", ""
		c.AddTodos = append(c.AddTodos, t.Todo)
		return t
	}
	t.Source, t.By = "", a.me()
	to := together(c)
	to.AddTodos = append(to.AddTodos, t.Todo)
	return t
}

// editItem changes an item, which may take it to or from a shared list.
func (a *Assistant) editItem(c *store.Change, was, now TodoItem) TodoItem {
	from := c
	if was.Shared {
		from = together(c)
	}
	if was.Shared == now.Shared {
		from.EditTodos = append(from.EditTodos, store.TodoEdit{Was: was.Todo, Now: now.Todo})
		return now
	}
	from.DropTodos = append(from.DropTodos, was.Todo)
	return a.addItem(c, now)
}

// apply makes a change to what the user has and to what is shared. Those are two
// databases, so what is taken from one goes into the other first: if that is cut
// short it is there twice rather than lost.
func (a *Assistant) apply(c store.Change, now time.Time) error {
	shared := c.Shared
	c.Shared = nil
	own := func() error { return a.Store.Apply(c, now) }
	if shared == nil {
		return own()
	}
	if a.Shared == nil {
		return fmt.Errorf("%w: nothing is shared here", ErrTodo)
	}
	theirs := func() error { return a.Shared.Store.Apply(*shared, now) }
	first, then := theirs, own
	if len(shared.DropTodos) > 0 {
		first, then = own, theirs
	}
	if err := first(); err != nil {
		return err
	}
	return then()
}

// approveShared carries out a proposal that touches what is shared.
func (a *Assistant) approveShared(id string, c store.Change, now time.Time) error {
	err := a.apply(c, now)
	if errors.Is(err, store.ErrTodoChanged) {
		return errors.Join(ErrOutdated, a.Store.Outdate(id, now))
	}
	if err != nil {
		return err
	}
	_, err = a.Store.Approve(id, store.Change{}, now)
	return err
}

// planShare works out how a list of the user's becomes a shared one, with all that
// is on it. A name that is new makes an empty one.
func (a *Assistant) planShare(name string) (out alteration, err error) {
	if !a.CanShare() {
		return out, fmt.Errorf("%w: there is nobody to share with", ErrTodo)
	}
	l, err := a.listed()
	if err != nil {
		return out, err
	}
	name = oneLine(a.Secrets.Censor(name))
	switch {
	case name == "" || len([]rune(name)) > maxListRunes:
		return out, fmt.Errorf("%w: the name of a list has 1 to %d characters", ErrTodo, maxListRunes)
	case strings.EqualFold(name, usualList):
		return out, fmt.Errorf("%w: everyone has a '%s' of their own; share a list with another name", ErrTodo, usualList)
	}
	if there, ok := l.sharedName(name); ok {
		return out, fmt.Errorf("%w: '%s' is shared already", ErrTodo, there)
	}
	open := 0
	for _, t := range l.items {
		if t.Shared || !strings.EqualFold(t.List, name) {
			continue
		}
		name = t.List // as it was first written
		now := t
		now.Shared = true
		a.editItem(&out.change, t, now)
		if t.Open() {
			open++
		}
	}
	to := together(&out.change)
	to.AddLists = []store.List{{Name: name, By: a.me(), Created: a.Now().UTC().Truncate(time.Millisecond)}}
	out.done = fmt.Sprintf("the list '%s' is now shared: everyone in the household sees and can change it", name)
	out.text = fmt.Sprintf("Share the list '%s' with everyone in the household, with all that is or was on it (%d open)", name, open)
	return out, nil
}

// CanShare reports whether there is anyone to share with.
func (a *Assistant) CanShare() bool {
	return a.Shared != nil && (a.Shared.Company == nil || a.Shared.Company())
}

// DropList takes a shared list away for everyone, once nothing is open on it.
func (a *Assistant) DropList(name string) error {
	if a.Shared == nil {
		return fmt.Errorf("%w: nothing is shared here", ErrTodo)
	}
	ok, err := a.Shared.Store.DropList(name)
	if err == nil && !ok {
		err = fmt.Errorf("%w: there is no such shared list, or something is still open on it", ErrTodo)
	}
	return err
}

// ShareList shares a list for the user, on the page.
func (a *Assistant) ShareList(name string) error {
	plan, err := a.planShare(name)
	if err != nil {
		return err
	}
	return a.apply(plan.change, a.Now())
}

// SharedLists returns the lists that the household shares.
func (a *Assistant) SharedLists() ([]store.List, error) {
	l, err := a.listed()
	return append([]store.List{}, l.shared...), err
}

// erase forgets things for good, those on shared lists for everyone.
func (a *Assistant) erase(ids []string, now time.Time) (gone []string, warn, err error) {
	if a.Shared == nil {
		return a.Archive.Forget(ids, now)
	}
	all, err := a.Shared.Store.Todos()
	if err != nil {
		return nil, nil, err
	}
	var own, theirs []string
	for _, id := range ids {
		if slices.ContainsFunc(all, func(t store.Todo) bool { return t.ID == id }) {
			theirs = append(theirs, id)
		} else {
			own = append(own, id)
		}
	}
	if len(theirs) == 0 {
		return a.Archive.Forget(own, now)
	}
	if gone, warn, err = a.Shared.Archive.Forget(theirs, now); err != nil || len(own) == 0 {
		return gone, warn, err
	}
	more, alsoWarn, err := a.Archive.Forget(own, now)
	if errors.Is(err, archive.ErrNotFound) {
		err = nil
	}
	return append(gone, more...), errors.Join(warn, alsoWarn), err
}
