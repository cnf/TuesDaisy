package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"tuesdaisy/internal/archive"
	"tuesdaisy/internal/assistant"
	"tuesdaisy/internal/people"
	"tuesdaisy/internal/server"
	"tuesdaisy/internal/store"
	"tuesdaisy/internal/tailnet"
)

const tickPeriod = 10 * time.Minute

// openData opens what is kept of one person: the owner, or someone they let in.
func openData(dir, backups string) (*store.Store, *archive.Archive, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}
	db, err := store.Open(filepath.Join(dir, "data.db"))
	if err != nil {
		return nil, nil, err
	}
	arch := &archive.Archive{Store: db, Dir: backups, Journal: filepath.Join(dir, "forget.jsonl")}
	if err := arch.ApplyJournal(); err != nil {
		log.Print(err)
	}
	return db, arch, nil
}

// background starts what an assistant does by itself, until ctx ends.
func background(ctx context.Context, asst *assistant.Assistant) {
	asst.Timers(ctx)
	asst.Listen(ctx)
	asst.Track(ctx)
	asst.TrackParcels(ctx)
	asst.Watch(ctx)
}

// folders are where the data of everyone here is.
type folders struct {
	dir, backups string // the owner's
}

func (f folders) of(id string) (dir, backups string) {
	return filepath.Join(f.dir, "people", id), filepath.Join(f.backups, "people", id)
}

// shared is where the things are that the household has together.
func (f folders) shared() (dir, backups string) {
	return filepath.Join(f.dir, "household"), filepath.Join(f.backups, "household")
}

// ownerKey is where the owner's name is kept, for the others.
const ownerKey = "owner_name"

// ownerName is the owner's first name at Tailscale, once they came in that way.
func ownerName(db *store.Store) string {
	name, err := db.State(ownerKey)
	if err != nil {
		log.Printf("the owner's name: %v", err)
	}
	return cmp.Or(name, "the owner")
}

// learnName keeps the owner's name when it is new.
func (h *household) learnName(full string) {
	words := strings.Fields(full)
	if len(words) == 0 || strings.Contains(words[0], "@") {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.owner == words[0] {
		return
	}
	if err := h.purse.Store.SetState(ownerKey, words[0]); err != nil {
		log.Printf("the owner's name: %v", err)
		return
	}
	h.owner = words[0]
}

// company reports whether anyone but the owner is let in.
func company(list *people.List) func() bool {
	return func() bool { return slices.ContainsFunc(list.All(), people.Person.In) }
}

// member is the running assistant of someone other than the owner.
type member struct {
	handler http.Handler
	stop    context.CancelFunc
	gate    sync.RWMutex // held for reading by each request
	closed  bool
	done    chan struct{} // closed once their database is
}

func (m *member) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// It only fails while they are being removed, or the program ends.
	if !m.gate.TryRLock() {
		http.Error(w, "This Daisy is closing.", http.StatusServiceUnavailable)
		return
	}
	defer m.gate.RUnlock()
	if m.closed {
		http.Error(w, "This Daisy is closing.", http.StatusServiceUnavailable)
		return
	}
	m.handler.ServeHTTP(w, r)
}

// run ticks until ctx ends, lets requests finish, and closes the database.
func (m *member) run(ctx context.Context, asst *assistant.Assistant, db *store.Store) {
	defer close(m.done)
	background(ctx, asst)
	tick := time.NewTicker(tickPeriod)
	defer tick.Stop()
	for ctx.Err() == nil {
		asst.Tick(ctx)
		select {
		case <-tick.C:
		case <-ctx.Done():
		}
	}
	m.gate.Lock()
	m.closed = true
	m.gate.Unlock()
	asst.Wait()
	if err := db.Close(); err != nil {
		log.Printf("closing a database: %v", err)
	}
}

// household has the assistants of everyone but the owner. Each has a folder and a
// database of their own, so that nothing of one can turn up at another.
type household struct {
	ctx   context.Context // until the program ends
	at    folders
	list  *people.List
	purse *assistant.Purse // what paid services have cost all of them
	both  *assistant.Shared

	changing sync.Mutex // one change at a time

	mu       sync.Mutex // guards what follows
	running  map[string]*member
	problems map[string]string // why someone's is not running
	owner    string            // their name, as last seen
}

func newHousehold(ctx context.Context, at folders, list *people.List, purse *assistant.Purse, both *assistant.Shared) *household {
	h := &household{ctx: ctx, at: at, list: list, purse: purse, both: both, running: map[string]*member{}, problems: map[string]string{}}
	for _, p := range list.All() {
		if p.In() {
			h.start(p)
		}
	}
	return h
}

// start opens someone's assistant. If that fails only they are without.
func (h *household) start(p people.Person) {
	m, err := h.open(p)
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.problems, p.ID)
	if err != nil {
		log.Printf("the Daisy of %s: %v", p.Login, err)
		h.problems[p.ID] = "could not be started; the log says why"
		return
	}
	h.running[p.ID] = m
}

func (h *household) open(p people.Person) (*member, error) {
	dir, backups := h.at.of(p.ID)
	db, arch, err := openData(dir, backups)
	if err != nil {
		return nil, err
	}
	asst, s, err := assemble(db, arch, p.ID, h.at.dir)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	asst.Purse, asst.Shared = h.purse, h.both
	asst.Me, asst.Guest = func() string { return p.Name }, true
	handler, err := s.Handler()
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	ctx, stop := context.WithCancel(h.ctx)
	m := &member{handler: handler, stop: stop, done: make(chan struct{})}
	go m.run(ctx, asst, db)
	return m, nil
}

// pick gives a caller their own assistant, or nil if they have none.
func (h *household) pick(owner http.Handler) func(tailnet.Caller) http.Handler {
	return func(c tailnet.Caller) http.Handler {
		if c.Owner {
			h.learnName(c.Name)
			return owner
		}
		p, ok := h.list.Find(c.Login)
		if !ok {
			return nil
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		if m := h.running[p.ID]; m != nil {
			return m
		}
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "Your Daisy is not running. Ask the owner to look at her log.", http.StatusServiceUnavailable)
		})
	}
}

// People is for the owner's page.
func (h *household) People() []server.Member {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := []server.Member{}
	for _, p := range h.list.All() {
		out = append(out, server.Member{Person: p, Problem: h.problems[p.ID]})
	}
	return out
}

// settled reports whether nothing of someone who was removed is still going on.
func (h *household) settled(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.running[id]
	if m == nil {
		return true
	}
	select {
	case <-m.done:
		delete(h.running, id)
		return true
	default:
		return false
	}
}

var errBusy = fmt.Errorf("%w yet: their Daisy is still finishing something; try again in a few minutes", people.ErrInput)

// Add lets someone in and starts their assistant.
func (h *household) Add(login, name string) error {
	h.changing.Lock()
	defer h.changing.Unlock()
	for _, p := range h.list.All() {
		if !p.In() && !h.settled(p.ID) {
			return errBusy
		}
	}
	p, err := h.list.Add(login, name, time.Now())
	if err != nil {
		return err
	}
	h.start(p)
	return nil
}

// Remove shuts someone out at once. Their data stays.
func (h *household) Remove(id string) error {
	h.changing.Lock()
	defer h.changing.Unlock()
	if err := h.list.Remove(id, time.Now()); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.problems, id)
	if m := h.running[id]; m != nil {
		m.stop()
	}
	return nil
}

// Erase deletes all that is kept of someone who was removed, backups too.
func (h *household) Erase(id string) error {
	h.changing.Lock()
	defer h.changing.Unlock()
	known := false
	for _, p := range h.list.All() {
		known = known || (p.ID == id && !p.In())
	}
	if !known {
		return people.ErrNone
	}
	if !h.settled(id) {
		return errBusy
	}
	dir, backups := h.at.of(id)
	if err := errors.Join(os.RemoveAll(dir), os.RemoveAll(backups)); err != nil {
		return err
	}
	return h.list.Drop(id)
}

// wait blocks until everyone's assistant has stopped, after ctx has ended.
func (h *household) wait() {
	h.changing.Lock()
	defer h.changing.Unlock()
	h.mu.Lock()
	all := make([]*member, 0, len(h.running))
	for _, m := range h.running {
		all = append(all, m)
	}
	h.mu.Unlock()
	for _, m := range all {
		<-m.done
	}
}
