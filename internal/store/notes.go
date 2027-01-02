package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
)

// Note is one sentence the assistant keeps in view: a lasting fact, or an open
// matter. Changed and dropped notes are retired, not deleted.
type Note struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"` // "fact" or "open"
	Text         string    `json:"text"`
	Created      time.Time `json:"created_at"`
	Until        string    `json:"until,omitempty"`  // last day it matters, yyyy-mm-dd
	Source       string    `json:"source,omitempty"` // message ID it came from
	Reason       string    `json:"reason,omitempty"`
	Retired      time.Time `json:"retired_at,omitzero"`
	ReplacedBy   string    `json:"replaced_by,omitempty"`
	RetireReason string    `json:"retire_reason,omitempty"`
}

// Cleanup records one tidying run. It holds no content.
type Cleanup struct {
	ID      string    `json:"id"`
	At      time.Time `json:"at"`
	Cause   string    `json:"cause"`
	Through time.Time `json:"through"` // newest message it covered
	Added   int       `json:"added"`
	Changed int       `json:"changed"`
	Removed int       `json:"removed"`
}

// Retirement takes a note out of view.
type Retirement struct{ ID, ReplacedBy, Reason string }

// Change is applied to the notes in one transaction.
type Change struct {
	Add    []Note
	Retire []Retirement
	// AddEvents and RetireEvents do the same for calendar entries.
	AddEvents    []Event
	RetireEvents []Retirement
	AddTodos     []Todo      `json:",omitempty"`
	EditTodos    []TodoEdit  `json:",omitempty"`
	DropTodos    []Todo      `json:",omitempty"` // go elsewhere, if still as they were
	AddLists     []List      `json:",omitempty"`
	Shared       *Change     `json:",omitempty"` // to the household's store, not this one
	AddPlaces    []Place     `json:",omitempty"`
	EditPlaces   []PlaceEdit `json:",omitempty"`
	AddParcels   []Parcel    `json:",omitempty"`
	StopParcels  []string    `json:",omitempty"` // their IDs
	Cleanup      *Cleanup
	Remote       *Remote     `json:",omitempty"`
	Mail         *MailChange `json:",omitempty"`
	Data         *DataCall   `json:",omitempty"`
	File         *FileSave   `json:",omitempty"`
	Move         *FileMove   `json:",omitempty"`
	Music        *MusicCall  `json:",omitempty"`
}

// MusicCall is something to do on a speaker. Like Remote it is only kept here, in
// a proposal.
type MusicCall struct {
	Player, Name string // the speaker, and what it is called
	Group        bool   `json:",omitempty"`
	Action       string `json:",omitempty"` // or play URI
	URI, When    string `json:",omitempty"`
	Volume       int    `json:",omitempty"`
}

// FileMove moves or deletes a file in a connected folder.
type FileMove struct {
	Folder, From, To string
	Delete           bool
	Size             int64 // as it was, so that another file is not taken for it
	Modified         time.Time
}

// FileSave copies an attachment of a mail, or a file given in the chat, to a
// connected folder. Like Remote it
// is only kept here, in a proposal.
type FileSave struct {
	Folder, Path string // the connected folder, and where in it
	Account      string // of the mail
	Source       MailFile
	Upload       string `json:",omitempty"` // instead of Account and Source
	Replace      bool   `json:",omitempty"` // a file of that name goes to the trash
}

// DataCall is a request for data that costs something. Like Remote it is only
// kept here, in a proposal.
type DataCall struct {
	Provider, Capability string
	Options              json.RawMessage
	Credits              int // the price that was shown
	PerRecord, Unpriced  bool
}

// MailChange sorts messages in a mailbox, or adds a draft. Like Remote it is only kept here, in a
// proposal.
type MailChange struct {
	Account, Op string
	Folder      string // where they are
	Validity    uint32 // UIDs count only as long as the folder has this
	UIDs        []uint32
	Target      string     // where they go, if anywhere
	New         bool       // Target is to be made
	Draft       *MailDraft `json:",omitempty"` // to be saved; then only Account and Op are set besides
}

// MailDraft is a mail that the user may send.
type MailDraft struct {
	To, Cc        []Person
	Subject, Text string
	Refers        []string   // the messages it follows, the one it answers last
	Files         []MailFile `json:",omitempty"`
}

// MailFile is a file for a draft: an attachment of a mail that is there, to be
// copied, or else one in a connected folder or added to the chat.
type MailFile struct {
	Folder     string
	Validity   uint32 // as in MailChange
	UID        uint32
	Path       []int // of the part in that mail
	Name, Kind string
	Encoding   string
	Size       uint32 // as sent; of a file that is not in the mail, as it is

	Stored, At string    `json:",omitempty"` // the connected folder, and where in it
	Modified   time.Time `json:",omitzero"`  // of that file, as it was
	Upload     string    `json:",omitempty"` // or a file added to the chat
	Data       []byte    `json:"-"`          // what is in it, once read to be saved
}

// Person is someone with a mail address.
type Person struct {
	Name, Address string
}

// Remote is a change to an event in a calendar outside the database. It is only
// kept here, in a proposal; Apply refuses it.
type Remote struct {
	Calendar string `json:",omitempty"` // its name; older ones have none, there was only "google"
	Op       string // "add", "change" or "remove"
	ID       string
	ETag     string // the version it was proposed for
	// What a change leaves alone is nil or empty. Start and End are as in Event.
	Title, Location *string
	Start, End      string
	Tentative       *bool
}

// Snapshot is everything in the store.
type Snapshot struct {
	Messages []Message
	Notes    []Note
	Events   []Event
	Fetches  []Fetch
	Triggers []Trigger
	Cards    []Card
	Settings []Setting
	Wakings  []Waking
	Signals  []Signal
	Todos    []Todo
	Lists    []List
	Places   []Place
	Parcels  []Parcel
	// Proposals and what became of them.
	Proposals []Proposal
	Cleanups  []Cleanup
}

// NewID returns a random ID with the given prefix.
func NewID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:]) // never fails
	return prefix + hex.EncodeToString(b[:])
}

func millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func fromMillis(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

func putNote(x execer, n Note) (bool, error) {
	return inserted(x.Exec("INSERT INTO notes (id, kind, text, created, until, source, reason, retired, replaced_by, retire_reason) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING",
		n.ID, n.Kind, n.Text, millis(n.Created), n.Until, n.Source, n.Reason, millis(n.Retired), n.ReplacedBy, n.RetireReason))
}

func putCleanup(x execer, c Cleanup) error {
	_, err := x.Exec("INSERT INTO cleanups (id, at, cause, through, added, changed, removed) VALUES (?, ?, ?, ?, ?, ?, ?)",
		c.ID, millis(c.At), c.Cause, millis(c.Through), c.Added, c.Changed, c.Removed)
	return err
}

// PutNote inserts an existing note (restore). It reports false if present.
func (s *Store) PutNote(n Note) (bool, error) { return putNote(s.db, n) }

func (s *Store) transaction(do func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := do(tx); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	return tx.Commit()
}

// Apply makes a change to the notes and events, all or nothing.
func (s *Store) Apply(c Change, now time.Time) error {
	return s.transaction(func(tx *sql.Tx) error { return apply(tx, c, now) })
}

func apply(tx *sql.Tx, c Change, now time.Time) error {
	if c.Remote != nil || c.Mail != nil || c.Data != nil || c.Shared != nil {
		return errors.New("that change is not one to the database")
	}
	for _, n := range c.Add {
		if _, err := putNote(tx, n); err != nil {
			return err
		}
	}
	for _, r := range c.Retire {
		if _, err := tx.Exec("UPDATE notes SET retired = ?, replaced_by = ?, retire_reason = ? WHERE id = ? AND retired = 0",
			millis(now), r.ReplacedBy, r.Reason, r.ID); err != nil {
			return err
		}
	}
	for _, r := range c.RetireEvents {
		if _, err := tx.Exec("UPDATE events SET retired = ?, retire_reason = ? WHERE id = ? AND retired = 0",
			millis(now), r.Reason, r.ID); err != nil {
			return err
		}
	}
	for _, e := range c.AddEvents {
		if _, err := putEvent(tx, e); err != nil {
			return err
		}
	}
	if err := errors.Join(applyTodos(tx, c), applyPlaces(tx, c), applyParcels(tx, c, now)); err != nil {
		return err
	}
	if c.Cleanup != nil {
		return putCleanup(tx, *c.Cleanup)
	}
	return nil
}

// Notes returns all notes, retired ones included, oldest first.
func (s *Store) Notes() (out []Note, err error) {
	rows, err := s.db.Query("SELECT id, kind, text, created, until, source, reason, retired, replaced_by, retire_reason FROM notes ORDER BY created, n")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	out = []Note{}
	for rows.Next() {
		var n Note
		var created, retired int64
		if err := rows.Scan(&n.ID, &n.Kind, &n.Text, &created, &n.Until, &n.Source, &n.Reason, &retired, &n.ReplacedBy, &n.RetireReason); err != nil {
			return nil, err
		}
		n.Created, n.Retired = fromMillis(created), fromMillis(retired)
		out = append(out, n)
	}
	return out, rows.Err()
}

// Active returns the notes in view on the given day (yyyy-mm-dd).
func (s *Store) Active(today string) ([]Note, error) {
	all, err := s.Notes()
	return slices.DeleteFunc(all, func(n Note) bool {
		return !n.Retired.IsZero() || (n.Until != "" && n.Until < today)
	}), err
}

// Cleanups returns the cleanup records, oldest first.
func (s *Store) Cleanups() (out []Cleanup, err error) {
	rows, err := s.db.Query("SELECT id, at, cause, through, added, changed, removed FROM cleanups ORDER BY at, n")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	out = []Cleanup{}
	for rows.Next() {
		var c Cleanup
		var at, through int64
		if err := rows.Scan(&c.ID, &at, &c.Cause, &through, &c.Added, &c.Changed, &c.Removed); err != nil {
			return nil, err
		}
		c.At, c.Through = fromMillis(at), fromMillis(through)
		out = append(out, c)
	}
	return out, rows.Err()
}

// Tidied returns the time up to which cleanups have covered the log.
func (s *Store) Tidied() (time.Time, error) {
	var ms int64
	err := s.db.QueryRow("SELECT COALESCE(MAX(through), 0) FROM cleanups").Scan(&ms)
	return fromMillis(ms), err
}

// Snapshot returns the whole store.
func (s *Store) Snapshot() (out Snapshot, err error) {
	if out.Messages, err = s.All(); err != nil {
		return out, err
	}
	if out.Notes, err = s.Notes(); err != nil {
		return out, err
	}
	if out.Events, err = s.Events(); err != nil {
		return out, err
	}
	if out.Fetches, err = s.Fetches(); err != nil {
		return out, err
	}
	if out.Triggers, err = s.Triggers(); err != nil {
		return out, err
	}
	if out.Cards, err = s.Cards(); err != nil {
		return out, err
	}
	if out.Settings, err = s.Settings(); err != nil {
		return out, err
	}
	if out.Wakings, err = s.Wakings(); err != nil {
		return out, err
	}
	if out.Signals, err = s.Signals(time.Time{}); err != nil {
		return out, err
	}
	if out.Todos, err = s.Todos(); err != nil {
		return out, err
	}
	if out.Lists, err = s.Lists(); err != nil {
		return out, err
	}
	if err = s.snapshotKept(&out); err != nil {
		return out, err
	}
	if out.Proposals, err = s.Proposals(); err != nil {
		return out, err
	}
	out.Cleanups, err = s.Cleanups()
	return out, err
}

// snapshotKept adds the places and parcels.
func (s *Store) snapshotKept(out *Snapshot) (err error) {
	if out.Places, err = s.Places(); err != nil {
		return err
	}
	out.Parcels, err = s.Parcels()
	return err
}

// Load fills an empty store, all or nothing (full restore).
func (s *Store) Load(snap Snapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	newest := s.last
	for _, m := range snap.Messages {
		newest = max(newest, m.At.UnixMilli())
	}
	err := s.transaction(func(tx *sql.Tx) error { return fill(tx, snap) })
	if err == nil {
		s.last = newest
	}
	return err
}

// fill writes a snapshot into an empty database.
func fill(tx *sql.Tx, snap Snapshot) error {
	var n int
	if err := tx.QueryRow("SELECT (SELECT COUNT(*) FROM messages) + (SELECT COUNT(*) FROM notes) + (SELECT COUNT(*) FROM events) + (SELECT COUNT(*) FROM triggers) + (SELECT COUNT(*) FROM todos) + (SELECT COUNT(*) FROM places) + (SELECT COUNT(*) FROM parcels) + (SELECT COUNT(*) FROM lists)").Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("the database already holds %d items; a full restore needs an empty one", n)
	}
	for _, m := range snap.Messages {
		if _, err := putMessage(tx, m); err != nil {
			return fmt.Errorf("message %s: %w", m.ID, err)
		}
	}
	for _, note := range snap.Notes {
		if _, err := putNote(tx, note); err != nil {
			return fmt.Errorf("note %s: %w", note.ID, err)
		}
	}
	for _, e := range snap.Events {
		if _, err := putEvent(tx, e); err != nil {
			return fmt.Errorf("event %s: %w", e.ID, err)
		}
	}
	for _, f := range snap.Fetches {
		if _, err := putFetch(tx, f); err != nil {
			return fmt.Errorf("fetch %s: %w", f.ID, err)
		}
	}
	for _, t := range snap.Triggers {
		if _, err := putTrigger(tx, t); err != nil {
			return fmt.Errorf("timer %s: %w", t.ID, err)
		}
	}
	for _, c := range snap.Cards {
		if _, err := putCard(tx, c); err != nil {
			return fmt.Errorf("card %s: %w", c.ID, err)
		}
	}
	if err := fillHabits(tx, snap); err != nil {
		return err
	}
	// Cleanups of an empty store have no meaning; replace them.
	if _, err := tx.Exec("DELETE FROM cleanups"); err != nil {
		return err
	}
	for _, c := range snap.Cleanups {
		if err := putCleanup(tx, c); err != nil {
			return fmt.Errorf("cleanup %s: %w", c.ID, err)
		}
	}
	return nil
}

// fillHabits writes the settings, what is known of the user's days, the proposals
// and the lists.
func fillHabits(tx *sql.Tx, snap Snapshot) error {
	for _, one := range snap.Settings {
		if err := putSetting(tx, one); err != nil {
			return fmt.Errorf("setting %s: %w", one.Key, err)
		}
	}
	for _, w := range snap.Wakings {
		if _, err := putWaking(tx, w); err != nil {
			return fmt.Errorf("waking %s: %w", w.ID, err)
		}
	}
	for _, one := range snap.Signals {
		if _, err := putSignal(tx, one); err != nil {
			return fmt.Errorf("signal %s: %w", one.ID, err)
		}
	}
	for _, p := range snap.Proposals {
		if _, err := putProposal(tx, p); err != nil {
			return fmt.Errorf("proposal %s: %w", p.ID, err)
		}
	}
	return errors.Join(fillLists(tx, snap), fillTodos(tx, snap), fillPlaces(tx, snap), fillParcels(tx, snap))
}

// Related expands IDs to everything that forgetting them must remove. A message
// takes the notes and events made from it. A note or event takes its earlier and
// later versions, and the exchanges they came from. Unknown IDs are dropped.
func (s *Store) Related(ids []string) ([]string, error) {
	notes, err := s.Notes()
	if err != nil {
		return nil, err
	}
	events, err := s.Events()
	if err != nil {
		return nil, err
	}
	triggers, err := s.Triggers()
	if err != nil {
		return nil, err
	}
	cards, err := s.Cards()
	if err != nil {
		return nil, err
	}
	asked := map[string]bool{}
	for _, id := range ids {
		asked[id] = true
	}
	wakings, err := s.Wakings()
	if err != nil {
		return nil, err
	}
	items, err := s.belongings()
	if err != nil {
		return nil, err
	}
	items = append(items, single(triggers, cards, wakings)...)
	next := map[string]string{}
	for _, n := range notes {
		next[n.ID] = n.ReplacedBy
	}
	for _, n := range notes {
		newest := n.ID
		for next[newest] != "" {
			newest = next[newest]
		}
		items = append(items, tied{n.ID, n.Source, newest})
	}
	for _, e := range events {
		items = append(items, tied{e.ID, e.Source, Series(e.UID)})
		if asked[e.UID] {
			asked[Series(e.UID)] = true
		}
	}
	found := map[string]bool{}
	for _, id := range ids {
		if ok, err := s.alone(id); err != nil {
			return nil, err
		} else if ok {
			found[id] = true
		}
	}
	erase, direct := map[string]bool{}, map[string]bool{}
	for _, it := range items {
		if asked[it.id] || asked[it.group] {
			erase[it.group], direct[it.group] = true, true
		}
		if it.source != "" && asked[it.source] {
			erase[it.group] = true
		}
	}
	// What a timer sent repeats its text, and an event's reminders its title.
	for _, t := range triggers {
		if (t.Result != "" && asked[t.Result]) || (t.Event != "" && erase[Series(t.Event)]) {
			erase[t.ID] = true
		}
	}
	// The morning brief is itself the source of what it set up.
	for _, it := range items {
		if it.source != "" && erase[it.source] {
			erase[it.group] = true
		}
	}
	for _, it := range items {
		if !erase[it.group] {
			continue
		}
		found[it.id] = true
		if !direct[it.group] || it.source == "" {
			continue
		}
		if ok, err := s.has(it.source); err != nil {
			return nil, err
		} else if !ok {
			continue
		}
		found[it.source] = true
		reply, err := s.Next(it.source)
		if err != nil {
			return nil, err
		}
		if len(reply) == 1 && reply[0].Role == "assistant" {
			found[reply[0].ID] = true
		}
	}
	for _, t := range triggers {
		if !found[t.ID] || t.Result == "" {
			continue
		}
		if ok, err := s.has(t.Result); err != nil {
			return nil, err
		} else if ok {
			found[t.Result] = true
		}
	}
	return s.followers(asked, found, erase, cards, triggers)
}

// followers completes found with what hangs on it: cards, fetched pages and
// proposals.
func (s *Store) followers(asked, found, erase map[string]bool, cards []Card, triggers []Trigger) ([]string, error) {
	// Also what a check put up, if the check goes.
	follows := func(source string) bool {
		return source != "" && (found[source] || slices.ContainsFunc(triggers, func(t Trigger) bool { return found[t.ID] && t.Source == source }))
	}
	proposals, err := s.Proposals()
	if err != nil {
		return nil, err
	}
	for _, p := range proposals {
		c, err := p.Content()
		if err != nil {
			return nil, err
		}
		if asked[p.ID] || follows(p.Source) || slices.ContainsFunc(c.touches(), func(id string) bool { return found[id] }) {
			found[p.ID] = true
		}
	}
	for _, c := range cards {
		if follows(c.Source) || (c.Event != "" && erase[Series(c.Event)]) {
			found[c.ID] = true
		}
	}
	fetches, err := s.Fetches()
	if err != nil {
		return nil, err
	}
	for _, f := range fetches {
		if asked[f.ID] || found[f.MessageID] {
			found[f.ID] = true
		}
	}
	return slices.Sorted(maps.Keys(found)), nil
}

// alone reports whether id is a message or a signal, which come from nothing else.
func (s *Store) alone(id string) (bool, error) {
	var n int
	err := s.db.QueryRow("SELECT (SELECT COUNT(*) FROM messages WHERE id = ?) + (SELECT COUNT(*) FROM signals WHERE id = ?)", id, id).Scan(&n)
	return n > 0, err
}

func (s *Store) has(id string) (bool, error) {
	var n int
	err := s.db.QueryRow("SELECT COUNT(*) FROM messages WHERE id = ?", id).Scan(&n)
	return n > 0, err
}

// Delete removes messages, notes, events, fetches, timers, cards, list items, places and parcels and scrubs them from the database files.
func (s *Store) Delete(ids ...string) error {
	var removed int64
	err := s.transaction(func(tx *sql.Tx) error {
		for _, id := range ids {
			for _, q := range []string{"DELETE FROM messages WHERE id = ?", "DELETE FROM notes WHERE id = ?", "DELETE FROM events WHERE id = ?", "DELETE FROM fetches WHERE id = ?", "DELETE FROM triggers WHERE id = ?", "DELETE FROM cards WHERE id = ?", "DELETE FROM choices WHERE source = ?", "DELETE FROM wakings WHERE id = ?", "DELETE FROM signals WHERE id = ?", "DELETE FROM proposals WHERE id = ?", "DELETE FROM todos WHERE id = ?", "DELETE FROM places WHERE id = ?", "DELETE FROM parcels WHERE id = ?"} {
				res, err := tx.Exec(q, id)
				if err != nil {
					return err
				}
				n, err := res.RowsAffected()
				if err != nil {
					return err
				}
				removed += n
			}
		}
		return nil
	})
	if err != nil || removed == 0 {
		return err
	}
	// The write-ahead log still holds the old pages until truncated.
	_, err = s.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	return err
}
