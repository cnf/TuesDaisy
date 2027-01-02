// Package archive handles backups, restores and the forget journal.
//
// A backup is JSON Lines: a header, one line per record (message, note,
// event, fetch, timer, card, setting, waking, signal, list item, place, parcel, proposal or cleanup), and an end line with the record count. It does not mirror the
// database schema. Older versions, with fewer
// record types, still restore.
//
// The forget journal lists the IDs of forgotten messages, notes and events (never their content).
// It is kept next to the database and copied into the backup folder; both
// copies are merged, so losing either one does not lose entries.
package archive

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"tuesdaisy/internal/store"
)

const (
	format      = "assistant-backup"
	version     = 21
	prefix      = "backup-"
	suffix      = ".jsonl"
	nameLayout  = "2006-01-02_150405"
	journalCopy = "forget.jsonl"

	keepDaily, keepWeekly, keepMonthly = 7, 4, 12
	keepAll                            = 48 * time.Hour
)

// Kept says in words which backups there are, for the user. See prune.
var Kept = fmt.Sprintf("Backups are kept of the last %d hours, and the newest of each of %d days, %d weeks and %d months, so some for about a year.",
	int(keepAll.Hours()), keepDaily, keepWeekly, keepMonthly)

// ErrForgotten is returned when asked to restore a forgotten message.
var ErrForgotten = errors.New("that item was forgotten")

// ErrNotFound is returned for an unknown message ID.
var ErrNotFound = errors.New("no such item")

type line struct {
	Type      string          `json:"type"`
	Format    string          `json:"format,omitempty"`
	Version   int             `json:"version,omitempty"`
	CreatedAt *time.Time      `json:"created_at,omitempty"`
	Count     *int            `json:"count,omitempty"`
	Message   *store.Message  `json:"message,omitempty"`
	Note      *store.Note     `json:"note,omitempty"`
	Event     *store.Event    `json:"event,omitempty"`
	Fetch     *store.Fetch    `json:"fetch,omitempty"`
	Trigger   *store.Trigger  `json:"timer,omitempty"`
	Card      *store.Card     `json:"card,omitempty"`
	Setting   *store.Setting  `json:"setting,omitempty"`
	Waking    *store.Waking   `json:"waking,omitempty"`
	Signal    *store.Signal   `json:"signal,omitempty"`
	Todo      *store.Todo     `json:"todo,omitempty"`
	List      *store.List     `json:"list,omitempty"`
	Place     *store.Place    `json:"place,omitempty"`
	Parcel    *store.Parcel   `json:"parcel,omitempty"`
	Proposal  *store.Proposal `json:"proposal,omitempty"`
	Cleanup   *store.Cleanup  `json:"cleanup,omitempty"`
}

type forgotten struct {
	ID string    `json:"id"`
	At time.Time `json:"forgotten_at"`
}

// Archive backs up and restores one Store.
type Archive struct {
	Store   *store.Store
	Dir     string // backup folder
	Journal string // forget journal next to the database
	mu      sync.Mutex
}

// ApplyJournal deletes anything the journal says is forgotten. Run it at start:
// it finishes a forget that was interrupted.
func (a *Archive) ApplyJournal() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	entries, warn, err := a.syncJournal(nil)
	if err != nil {
		return err
	}
	for id := range entries {
		if err := a.Store.Delete(id); err != nil {
			return err
		}
	}
	return warn
}

// Forget removes messages, notes and events for good, with whatever Store.Related ties
// to them, and returns the IDs removed. warn reports that the journal could not
// be copied to the backup folder; the items are still gone.
func (a *Archive) Forget(ids []string, now time.Time) (gone []string, warn, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	gone, err = a.Store.Related(ids)
	if err != nil {
		return nil, nil, err
	}
	if len(gone) == 0 {
		return nil, nil, ErrNotFound
	}
	entries := make([]forgotten, len(gone))
	for i, id := range gone {
		entries[i] = forgotten{ID: id, At: now.UTC()}
	}
	// Journal first: if we crash before the delete, ApplyJournal finishes it.
	if _, warn, err = a.syncJournal(entries); err != nil {
		return nil, nil, err
	}
	return gone, warn, a.Store.Delete(gone...)
}

// syncJournal merges the journal, its copy, any extra files and new entries,
// and writes the result back to the journal and its copy.
func (a *Archive) syncJournal(add []forgotten, extra ...string) (entries map[string]time.Time, warn, err error) {
	entries = map[string]time.Time{}
	copyPath := filepath.Join(a.Dir, journalCopy)
	for _, path := range append([]string{a.Journal, copyPath}, extra...) {
		data, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, fmt.Errorf("forget journal: %w", err)
		}
		dec := json.NewDecoder(bytes.NewReader(data))
		for {
			var f forgotten
			if err := dec.Decode(&f); err == io.EOF {
				break
			} else if err != nil {
				return nil, nil, fmt.Errorf("forget journal %s: %w", path, err)
			}
			entries[f.ID] = f.At
		}
	}
	for _, f := range add {
		entries[f.ID] = f.At
	}
	if len(entries) == 0 {
		return entries, nil, nil
	}
	list := make([]forgotten, 0, len(entries))
	for id, at := range entries {
		list = append(list, forgotten{ID: id, At: at})
	}
	slices.SortFunc(list, func(x, y forgotten) int { return strings.Compare(x.ID, y.ID) })
	var buf bytes.Buffer
	for _, f := range list {
		if err := json.NewEncoder(&buf).Encode(f); err != nil {
			return nil, nil, err
		}
	}
	if err := writeFile(a.Journal, buf.Bytes()); err != nil {
		return nil, nil, fmt.Errorf("forget journal: %w", err)
	}
	if err := writeFile(copyPath, buf.Bytes()); err != nil {
		warn = fmt.Errorf("forget journal not copied to the backup folder: %w", err)
	}
	return entries, warn, nil
}

// Backup writes a new backup, checks that it restores, and rotates old ones.
// An empty store is not backed up (path is ""), so that a lost database cannot
// push good backups out of the rotation. A path with an error means the file
// was written but the housekeeping after it failed.
func (a *Archive) Backup(now time.Time) (path string, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	snap, err := a.Store.Snapshot()
	if err != nil || len(snap.Messages)+len(snap.Notes)+len(snap.Events)+len(snap.Triggers)+len(snap.Todos)+len(snap.Lists)+len(snap.Places)+len(snap.Parcels) == 0 {
		return "", err
	}
	data, err := encode(snap, now)
	if err != nil {
		return "", err
	}
	if err := verify(data, snap); err != nil {
		return "", fmt.Errorf("backup failed its restore check: %w", err)
	}
	path = filepath.Join(a.Dir, prefix+now.Format(nameLayout)+suffix)
	if err := writeFile(path, data); err != nil {
		return "", err
	}
	if _, warn, err := a.syncJournal(nil); err != nil || warn != nil {
		return path, errors.Join(err, warn)
	}
	return path, a.prune()
}

// Daily makes a backup if the newest one is a day old. Cleanups make their own;
// this covers the days without one.
func (a *Archive) Daily(now time.Time) (string, error) {
	backups, err := a.backups(now.Location())
	if err != nil {
		return "", err
	}
	if len(backups) > 0 && now.Sub(backups[0].at) < 24*time.Hour {
		return "", nil
	}
	return a.Backup(now)
}

// Restore loads a whole backup into an empty store, minus forgotten items.
func (a *Archive) Restore(path string) (store.Snapshot, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	snap, entries, err := a.load(path)
	if err != nil {
		return store.Snapshot{}, err
	}
	gone := func(id string) bool { _, ok := entries[id]; return ok }
	snap.Messages = slices.DeleteFunc(snap.Messages, func(m store.Message) bool { return gone(m.ID) })
	snap.Notes = slices.DeleteFunc(snap.Notes, func(n store.Note) bool { return gone(n.ID) })
	snap.Events = slices.DeleteFunc(snap.Events, func(e store.Event) bool { return gone(e.ID) })
	snap.Fetches = slices.DeleteFunc(snap.Fetches, func(f store.Fetch) bool { return gone(f.ID) || gone(f.MessageID) })
	snap.Triggers = slices.DeleteFunc(snap.Triggers, func(t store.Trigger) bool { return gone(t.ID) })
	snap.Cards = slices.DeleteFunc(snap.Cards, func(c store.Card) bool { return gone(c.ID) || gone(c.Source) || gone(c.Event) })
	snap.Wakings = slices.DeleteFunc(snap.Wakings, func(w store.Waking) bool { return gone(w.ID) || gone(w.Source) })
	snap.Signals = slices.DeleteFunc(snap.Signals, func(s store.Signal) bool { return gone(s.ID) })
	snap.Todos = slices.DeleteFunc(snap.Todos, func(t store.Todo) bool { return gone(t.ID) || gone(t.Source) })
	snap.Places = slices.DeleteFunc(snap.Places, func(p store.Place) bool { return gone(p.ID) || gone(p.Source) })
	snap.Parcels = slices.DeleteFunc(snap.Parcels, func(p store.Parcel) bool { return gone(p.ID) || gone(p.Source) })
	snap.Proposals = slices.DeleteFunc(snap.Proposals, func(p store.Proposal) bool { return gone(p.ID) || gone(p.Source) })
	if err := a.Store.Load(snap); err != nil {
		return store.Snapshot{}, err
	}
	return snap, nil
}

// RestoreOne copies a single message, note or event version from a backup. It reports false if
// it is already there.
func (a *Archive) RestoreOne(path, id string) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	snap, entries, err := a.load(path)
	if err != nil {
		return false, err
	}
	if _, gone := entries[id]; gone {
		return false, ErrForgotten
	}
	for _, m := range snap.Messages {
		if m.ID == id {
			return a.Store.Put(m)
		}
	}
	for _, n := range snap.Notes {
		if n.ID == id {
			return a.Store.PutNote(n)
		}
	}
	for _, t := range snap.Triggers {
		if t.ID == id {
			return a.Store.PutTrigger(t)
		}
	}
	for _, c := range snap.Cards {
		if c.ID == id {
			return a.Store.PutCard(c)
		}
	}
	for _, f := range snap.Fetches {
		if f.ID == id {
			return a.Store.PutFetch(f)
		}
	}
	for _, e := range snap.Events {
		if e.ID == id {
			return a.Store.PutEvent(e)
		}
	}
	return a.restoreKept(snap, id)
}

// restoreKept is for list items, places and parcels.
func (a *Archive) restoreKept(snap store.Snapshot, id string) (bool, error) {
	for _, t := range snap.Todos {
		if t.ID == id {
			return a.Store.PutTodo(t)
		}
	}
	for _, p := range snap.Places {
		if p.ID == id {
			return a.Store.PutPlace(p)
		}
	}
	for _, p := range snap.Parcels {
		if p.ID == id {
			return a.Store.PutParcel(p)
		}
	}
	return false, ErrNotFound
}

func (a *Archive) load(path string) (store.Snapshot, map[string]time.Time, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return store.Snapshot{}, nil, err
	}
	snap, err := decode(data)
	if err != nil {
		return store.Snapshot{}, nil, fmt.Errorf("%s: %w", path, err)
	}
	entries, _, err := a.syncJournal(nil, filepath.Join(filepath.Dir(path), journalCopy))
	return snap, entries, err
}

// kept has the lines for shared lists, list items, places and parcels.
func kept(snap store.Snapshot) (lines []line) {
	for i := range snap.Lists {
		lines = append(lines, line{Type: "list", List: &snap.Lists[i]})
	}
	for i := range snap.Todos {
		lines = append(lines, line{Type: "todo", Todo: &snap.Todos[i]})
	}
	for i := range snap.Places {
		lines = append(lines, line{Type: "place", Place: &snap.Places[i]})
	}
	for i := range snap.Parcels {
		lines = append(lines, line{Type: "parcel", Parcel: &snap.Parcels[i]})
	}
	return lines
}

func encode(snap store.Snapshot, now time.Time) ([]byte, error) {
	created := now.UTC()
	lines := []line{{Type: "header", Format: format, Version: version, CreatedAt: &created}}
	for i := range snap.Messages {
		lines = append(lines, line{Type: "message", Message: &snap.Messages[i]})
	}
	for i := range snap.Notes {
		lines = append(lines, line{Type: "note", Note: &snap.Notes[i]})
	}
	for i := range snap.Events {
		lines = append(lines, line{Type: "event", Event: &snap.Events[i]})
	}
	for i := range snap.Fetches {
		lines = append(lines, line{Type: "fetch", Fetch: &snap.Fetches[i]})
	}
	for i := range snap.Triggers {
		lines = append(lines, line{Type: "timer", Trigger: &snap.Triggers[i]})
	}
	for i := range snap.Cards {
		lines = append(lines, line{Type: "card", Card: &snap.Cards[i]})
	}
	for i := range snap.Settings {
		lines = append(lines, line{Type: "setting", Setting: &snap.Settings[i]})
	}
	for i := range snap.Wakings {
		lines = append(lines, line{Type: "waking", Waking: &snap.Wakings[i]})
	}
	for i := range snap.Signals {
		lines = append(lines, line{Type: "signal", Signal: &snap.Signals[i]})
	}
	lines = append(lines, kept(snap)...)
	for i := range snap.Proposals {
		lines = append(lines, line{Type: "proposal", Proposal: &snap.Proposals[i]})
	}
	for i := range snap.Cleanups {
		lines = append(lines, line{Type: "cleanup", Cleanup: &snap.Cleanups[i]})
	}
	count := len(lines) - 1
	lines = append(lines, line{Type: "end", Count: &count})
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, l := range lines {
		if err := enc.Encode(l); err != nil {
			return nil, err
		}
	}
	return buf.Bytes(), nil
}

// decode rejects anything incomplete or unknown rather than restoring part of it.
func decode(data []byte) (snap store.Snapshot, err error) {
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, len(data)+1)
	fileVersion, count, end := 0, 0, false
	for sc.Scan() {
		if end {
			return snap, errors.New("data after the end line")
		}
		var head struct {
			Type    string `json:"type"`
			Format  string `json:"format"`
			Version int    `json:"version"`
		}
		if err := json.Unmarshal(sc.Bytes(), &head); err != nil {
			return snap, err
		}
		if fileVersion == 0 {
			if head.Type != "header" || head.Format != format {
				return snap, errors.New("not a backup file")
			}
			if head.Version < 1 || head.Version > version {
				return snap, fmt.Errorf("unsupported backup version %d", head.Version)
			}
			fileVersion = head.Version
			continue
		}
		l := line{Type: head.Type}
		// Version 1 kept the message fields on the line itself.
		if fileVersion == 1 && head.Type == "message" {
			l.Message = &store.Message{}
			err = json.Unmarshal(sc.Bytes(), l.Message)
		} else {
			err = json.Unmarshal(sc.Bytes(), &l)
		}
		if err != nil {
			return snap, err
		}
		switch {
		case l.Type == "message" && l.Message != nil && l.Message.ID != "":
			snap.Messages = append(snap.Messages, *l.Message)
		case l.Type == "note" && l.Note != nil && l.Note.ID != "":
			snap.Notes = append(snap.Notes, *l.Note)
		case l.Type == "event" && l.Event != nil && l.Event.ID != "":
			snap.Events = append(snap.Events, *l.Event)
		case l.Type == "fetch" && l.Fetch != nil && l.Fetch.ID != "":
			snap.Fetches = append(snap.Fetches, *l.Fetch)
		case l.Type == "timer" && l.Trigger != nil && l.Trigger.ID != "":
			snap.Triggers = append(snap.Triggers, *l.Trigger)
		case l.Type == "card" && l.Card != nil && l.Card.ID != "":
			snap.Cards = append(snap.Cards, *l.Card)
		case habit(l, &snap):
		case l.Type == "cleanup" && l.Cleanup != nil && l.Cleanup.ID != "":
			snap.Cleanups = append(snap.Cleanups, *l.Cleanup)
		case l.Type == "end" && l.Count != nil && *l.Count == count:
			end = true
		default:
			return snap, fmt.Errorf("bad %q record", l.Type)
		}
		count++
	}
	if err := sc.Err(); err != nil {
		return snap, err
	}
	if !end {
		return snap, errors.New("backup is truncated")
	}
	return snap, nil
}

// habit takes a setting, waking, signal, proposal or list item, and reports whether the line was one.
func habit(l line, snap *store.Snapshot) bool {
	switch {
	case l.Type == "setting" && l.Setting != nil && l.Setting.Key != "":
		snap.Settings = append(snap.Settings, *l.Setting)
	case l.Type == "waking" && l.Waking != nil && l.Waking.ID != "":
		snap.Wakings = append(snap.Wakings, *l.Waking)
	case l.Type == "signal" && l.Signal != nil && l.Signal.ID != "":
		snap.Signals = append(snap.Signals, *l.Signal)
	case l.Type == "proposal" && l.Proposal != nil && l.Proposal.ID != "":
		snap.Proposals = append(snap.Proposals, *l.Proposal)
	default:
		return listed(l, snap)
	}
	return true
}

func listed(l line, snap *store.Snapshot) bool {
	switch {
	case l.Type == "todo" && l.Todo != nil && l.Todo.ID != "":
		snap.Todos = append(snap.Todos, *l.Todo)
	case l.Type == "list" && l.List != nil && l.List.Name != "":
		snap.Lists = append(snap.Lists, *l.List)
	case l.Type == "place" && l.Place != nil && l.Place.ID != "":
		snap.Places = append(snap.Places, *l.Place)
	case l.Type == "parcel" && l.Parcel != nil && l.Parcel.ID != "":
		snap.Parcels = append(snap.Parcels, *l.Parcel)
	default:
		return false
	}
	return true
}

func same(a, b store.Snapshot) bool {
	return slices.Equal(a.Messages, b.Messages) && slices.Equal(a.Notes, b.Notes) && slices.Equal(a.Events, b.Events) &&
		slices.Equal(a.Fetches, b.Fetches) && slices.Equal(a.Triggers, b.Triggers) && slices.Equal(a.Cards, b.Cards) &&
		slices.Equal(a.Settings, b.Settings) && slices.Equal(a.Wakings, b.Wakings) && slices.Equal(a.Signals, b.Signals) &&
		slices.Equal(a.Proposals, b.Proposals) && slices.Equal(a.Todos, b.Todos) && slices.Equal(a.Lists, b.Lists) && slices.Equal(a.Places, b.Places) && slices.Equal(a.Parcels, b.Parcels) &&
		slices.Equal(a.Cleanups, b.Cleanups)
}

// verify restores the backup into a throwaway database and compares.
func verify(data []byte, want store.Snapshot) (err error) {
	snap, err := decode(data)
	if err != nil {
		return err
	}
	scratch, err := store.Open(":memory:")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, scratch.Close()) }()
	if err := scratch.Load(snap); err != nil {
		return err
	}
	got, err := scratch.Snapshot()
	if err != nil {
		return err
	}
	if !same(got, want) {
		return errors.New("restored data differs from the original")
	}
	return nil
}

type backupFile struct {
	path string
	at   time.Time
}

// backups lists the backup folder, newest first.
func (a *Archive) backups(loc *time.Location) ([]backupFile, error) {
	entries, err := os.ReadDir(a.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []backupFile
	for _, e := range entries {
		name, ok := strings.CutPrefix(e.Name(), prefix)
		if !ok {
			continue
		}
		name, ok = strings.CutSuffix(name, suffix)
		if !ok {
			continue
		}
		if at, err := time.ParseInLocation(nameLayout, name, loc); err == nil {
			out = append(out, backupFile{filepath.Join(a.Dir, e.Name()), at})
		}
	}
	slices.SortFunc(out, func(x, y backupFile) int { return y.at.Compare(x.at) })
	return out, nil
}

// prune keeps the newest backup of each of the last 7 days, 4 weeks and 12
// months that have one, and everything from the last two days, so a later backup
// does not remove the one made before a cleanup.
func (a *Archive) prune() error {
	backups, err := a.backups(time.Local)
	if err != nil {
		return err
	}
	days, weeks, months := map[string]bool{}, map[string]bool{}, map[string]bool{}
	claim := func(seen map[string]bool, key string, limit int) bool {
		if seen[key] || len(seen) >= limit {
			return false
		}
		seen[key] = true
		return true
	}
	for _, b := range backups {
		year, week := b.at.ISOWeek()
		daily := claim(days, b.at.Format("2006-01-02"), keepDaily)
		weekly := claim(weeks, fmt.Sprintf("%d-%02d", year, week), keepWeekly)
		monthly := claim(months, b.at.Format("2006-01"), keepMonthly)
		if !daily && !weekly && !monthly && backups[0].at.Sub(b.at) >= keepAll {
			if err := os.Remove(b.path); err != nil {
				return err
			}
		}
	}
	return nil
}

// writeFile replaces path atomically, readable by the owner only.
func writeFile(path string, data []byte) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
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
	return os.Rename(f.Name(), path)
}
