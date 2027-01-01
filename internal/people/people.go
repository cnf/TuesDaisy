// Package people keeps who has a Daisy of their own here, beside the owner. The
// owner is not in the list: that is whoever the machine was added to Tailscale by.
package people

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	maxPeople = 20
	maxLogin  = 200
	maxName   = 40
)

// Reasons why the list stays as it is.
var (
	ErrInput = errors.New("not possible")
	ErrNone  = errors.New("no such person")
)

// Person is someone the owner has let in.
type Person struct {
	ID    string    `json:"id"`    // names their folder
	Login string    `json:"login"` // at Tailscale, in lower case
	Name  string    `json:"name"`
	Added time.Time `json:"added_at"`
	// Removed is when they lost access. Their data is still there.
	Removed time.Time `json:"removed_at,omitzero"`
}

// In reports whether they are let in.
func (p Person) In() bool { return p.Removed.IsZero() }

// List is kept in a file. It is safe for concurrent use.
type List struct {
	path string
	mu   sync.Mutex
	all  []Person
}

// An ID becomes the name of a folder, so nothing else is accepted from the file.
var validID = regexp.MustCompile(`^h[0-9a-f]{12}$`)

// Open reads the list. Without a file it is empty.
func Open(path string) (*List, error) {
	l := &List{path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &l.all); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	ids, logins := map[string]bool{}, map[string]bool{}
	for _, p := range l.all {
		// Two people with one login would get to see each other's things.
		if !validID.MatchString(p.ID) || p.Login == "" || p.Login != cleanLogin(p.Login) || ids[p.ID] || logins[p.Login] {
			return nil, fmt.Errorf("%s: the entry of %q is not valid", path, p.Login)
		}
		ids[p.ID], logins[p.Login] = true, true
	}
	return l, nil
}

func cleanLogin(login string) string { return strings.ToLower(strings.TrimSpace(login)) }

// All returns everyone, those without access too, in the order they were added.
func (l *List) All() []Person {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.all)
}

// Find returns who has a login, if they are let in.
func (l *List) Find(login string) (Person, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	i := slices.IndexFunc(l.all, func(p Person) bool { return p.In() && p.Login == cleanLogin(login) })
	if i < 0 {
		return Person{}, false
	}
	return l.all[i], true
}

// Add lets someone in. Who was removed before gets their own things back.
func (l *List) Add(login, name string, now time.Time) (Person, error) {
	login, name = cleanLogin(login), strings.Join(strings.Fields(name), " ")
	switch {
	case !strings.Contains(login, "@") || strings.ContainsAny(login, " \t\r\n") || len(login) > maxLogin:
		return Person{}, fmt.Errorf("%w: give the login they have at Tailscale, such as anna@example.org", ErrInput)
	case name == "" || len([]rune(name)) > maxName:
		return Person{}, fmt.Errorf("%w: give a name of at most %d characters", ErrInput, maxName)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	next := slices.Clone(l.all)
	i := slices.IndexFunc(next, func(p Person) bool { return p.Login == login })
	switch {
	case i >= 0 && next[i].In():
		return Person{}, fmt.Errorf("%w: %s is there already", ErrInput, login)
	case i >= 0:
		next[i].Name, next[i].Removed = name, time.Time{}
	case len(next) >= maxPeople:
		return Person{}, fmt.Errorf("%w: there can be at most %d people", ErrInput, maxPeople)
	default:
		var b [6]byte
		_, _ = rand.Read(b[:]) // never fails
		next = append(next, Person{ID: "h" + hex.EncodeToString(b[:]), Login: login, Name: name, Added: now.UTC().Truncate(time.Second)})
		i = len(next) - 1
	}
	return next[i], l.save(next)
}

// Remove takes away someone's access, and leaves their data.
func (l *List) Remove(id string, now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	next := slices.Clone(l.all)
	i := slices.IndexFunc(next, func(p Person) bool { return p.ID == id && p.In() })
	if i < 0 {
		return ErrNone
	}
	next[i].Removed = now.UTC().Truncate(time.Second)
	return l.save(next)
}

// Drop takes someone off the list, once their data is gone. They must have been
// removed first.
func (l *List) Drop(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	next := slices.DeleteFunc(slices.Clone(l.all), func(p Person) bool { return p.ID == id && !p.In() })
	if len(next) == len(l.all) {
		return ErrNone
	}
	return l.save(next)
}

// save replaces the file as a whole, so that a crash cannot leave half a list.
func (l *List) save(next []Person) (err error) {
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(l.path), ".people-*") // only for the user
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(f.Name())
		}
	}()
	_, werr := f.Write(data)
	if err := errors.Join(werr, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), l.path); err != nil {
		return err
	}
	l.all = next
	return nil
}
