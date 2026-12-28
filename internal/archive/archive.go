// Package archive handles backups, restores and the forget journal.
//
// A backup is JSON Lines: a header, one line per record, and an end line with
// the record count. It does not mirror the database schema.
//
// The forget journal lists the IDs of forgotten messages (never their content).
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

	"funes/internal/store"
)

const (
	format      = "assistant-backup"
	version     = 1
	prefix      = "backup-"
	suffix      = ".jsonl"
	nameLayout  = "2006-01-02_150405"
	journalCopy = "forget.jsonl"
	nightHour   = 3

	keepDaily, keepWeekly, keepMonthly = 7, 4, 12
)

// ErrForgotten is returned when asked to restore a forgotten message.
var ErrForgotten = errors.New("that message was forgotten")

// ErrNotFound is returned for an unknown message ID.
var ErrNotFound = errors.New("no such message")

type line struct {
	Type      string     `json:"type"`
	Format    string     `json:"format,omitempty"`
	Version   int        `json:"version,omitempty"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
	Count     *int       `json:"count,omitempty"`
	*store.Message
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

// Forget removes a message from the log for good. warn reports that the journal
// could not be copied to the backup folder; the message is still gone.
func (a *Archive) Forget(id string, now time.Time) (warn, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ok, err := a.Store.Has(id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	// Journal first: if we crash before the delete, ApplyJournal finishes it.
	_, warn, err = a.syncJournal([]forgotten{{ID: id, At: now.UTC()}})
	if err != nil {
		return nil, err
	}
	return warn, a.Store.Delete(id)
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
// An empty log is not backed up (path is ""), so that a lost database cannot
// push good backups out of the rotation.
func (a *Archive) Backup(now time.Time) (path string, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	messages, err := a.Store.All()
	if err != nil || len(messages) == 0 {
		return "", err
	}
	data, err := encode(messages, now)
	if err != nil {
		return "", err
	}
	if err := verify(data, messages); err != nil {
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

// Nightly makes a backup if none exists since the last 03:00.
func (a *Archive) Nightly(now time.Time) (string, error) {
	due := time.Date(now.Year(), now.Month(), now.Day(), nightHour, 0, 0, 0, now.Location())
	if now.Before(due) {
		due = due.AddDate(0, 0, -1)
	}
	backups, err := a.backups(now.Location())
	if err != nil {
		return "", err
	}
	if len(backups) > 0 && !backups[0].at.Before(due) {
		return "", nil
	}
	return a.Backup(now)
}

// Restore loads a whole backup into an empty store, minus forgotten messages.
func (a *Archive) Restore(path string) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	messages, entries, err := a.load(path)
	if err != nil {
		return 0, err
	}
	messages = slices.DeleteFunc(messages, func(m store.Message) bool {
		_, gone := entries[m.ID]
		return gone
	})
	if err := a.Store.PutAll(messages); err != nil {
		return 0, err
	}
	return len(messages), nil
}

// RestoreOne copies a single message from a backup into the log. It reports
// false if the message is already there.
func (a *Archive) RestoreOne(path, id string) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	messages, entries, err := a.load(path)
	if err != nil {
		return false, err
	}
	if _, gone := entries[id]; gone {
		return false, ErrForgotten
	}
	for _, m := range messages {
		if m.ID == id {
			return a.Store.Put(m)
		}
	}
	return false, ErrNotFound
}

func (a *Archive) load(path string) ([]store.Message, map[string]time.Time, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	messages, err := decode(data)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	entries, _, err := a.syncJournal(nil, filepath.Join(filepath.Dir(path), journalCopy))
	return messages, entries, err
}

func encode(messages []store.Message, now time.Time) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	created, count := now.UTC(), len(messages)
	if err := enc.Encode(line{Type: "header", Format: format, Version: version, CreatedAt: &created}); err != nil {
		return nil, err
	}
	for i := range messages {
		if err := enc.Encode(line{Type: "message", Message: &messages[i]}); err != nil {
			return nil, err
		}
	}
	if err := enc.Encode(line{Type: "end", Count: &count}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// decode rejects anything incomplete or unknown rather than restoring part of it.
func decode(data []byte) ([]store.Message, error) {
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, len(data)+1)
	var out []store.Message
	header, end := false, false
	for sc.Scan() {
		var l line
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			return nil, err
		}
		switch {
		case end:
			return nil, errors.New("data after the end line")
		case !header:
			if l.Type != "header" || l.Format != format {
				return nil, errors.New("not a backup file")
			}
			if l.Version != version {
				return nil, fmt.Errorf("unsupported backup version %d", l.Version)
			}
			header = true
		case l.Type == "message" && l.Message != nil && l.ID != "":
			out = append(out, *l.Message)
		case l.Type == "end" && l.Count != nil && *l.Count == len(out):
			end = true
		default:
			return nil, fmt.Errorf("bad %q record", l.Type)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if !end {
		return nil, errors.New("backup is truncated")
	}
	return out, nil
}

// verify restores the backup into a throwaway database and compares.
func verify(data []byte, want []store.Message) (err error) {
	messages, err := decode(data)
	if err != nil {
		return err
	}
	scratch, err := store.Open(":memory:")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, scratch.Close()) }()
	for _, m := range messages {
		if _, err := scratch.Put(m); err != nil {
			return err
		}
	}
	got, err := scratch.All()
	if err != nil {
		return err
	}
	if !slices.Equal(got, want) {
		return errors.New("restored log differs from the original")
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
// months that have one.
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
		if !daily && !weekly && !monthly {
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
