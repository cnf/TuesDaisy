// Package connect keeps the accounts that the user connects on the page. They are
// in an encrypted file, and in use from the moment they are saved.
package connect

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"tuesdaisy/internal/assistant"
	"tuesdaisy/internal/config"
	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/music"
	"tuesdaisy/internal/secrets"
	"tuesdaisy/internal/vault"
)

const (
	// MailService and the name of an account is what its visits are counted as.
	MailService = "mail "

	// Of the file. Versions that knew only mail can still read one with only that.
	version, versionMusic, versionFolders, versionCalendars, versionMail = 5, 4, 3, 2, 1

	gmail = "imap.gmail.com"
)

// Kinds of error that are for the user to solve. All others are the program's.
var (
	ErrInput   = errors.New("not possible")
	ErrNone    = errors.New("no such account")
	ErrThere   = errors.New("there already")
	ErrConnect = errors.New("no connection")
	ErrLocked  = vault.ErrLocked
)

type refusal struct {
	kind error
	text string
}

func (r refusal) Error() string { return r.text }
func (r refusal) Unwrap() error { return r.kind }

func refuse(kind error, format string, args ...any) error {
	return refusal{kind, fmt.Sprintf(format, args...)}
}

// Settings are what the page may show of a mail account.
type Settings struct {
	Name    string   `json:"name"`
	Server  string   `json:"server"`
	User    string   `json:"user"`
	Folders []string `json:"folders"`
	For     string   `json:"for"`
	Check   string   `json:"check"`
	Access  string   `json:"access"`
	Ask     string   `json:"ask"`
}

// Mail is an account with its password, as it is sent here and kept in the file.
type Mail struct {
	Settings
	Password string `json:"password"`
}

// Shown is an account as the page lists it.
type Shown struct {
	Settings
	Problem string `json:"problem,omitempty"` // why it is not in use
}

// Manager has the accounts. Fields are set before Open.
type Manager struct {
	File      *vault.File
	Assistant *assistant.Assistant
	Secrets   *secrets.Scanner
	Count     func(assistant.Connections) // has the requests of new ones counted
	Worked    func(service string)        // told when one was tried and works

	TLS *tls.Config // only set by tests
	API string      // of Google, only set by tests

	PlexTV string // its address, only set by tests

	changing sync.Mutex      // one change at a time; it can take as long as a server does
	signing  *music.PlexLink // begun and not finished, or nil; guarded by changing

	mu      sync.Mutex // guards what follows
	all     kept
	boxes   map[string]*mail.Account // those in use
	bad     map[string]string        // what is wrong with the others
	problem error                    // with the file

	parts        map[string]part // the calendars in use
	badCalendars map[string]string
	badFolders   map[string]string
	badMusic     map[string]string // by service
}

// kept is what the file holds.
type kept struct {
	Version   int        `json:"version"`
	Mail      []Mail     `json:"mail"`
	Calendars []Calendar `json:"calendars,omitempty"`
	Folders   []Folder   `json:"folders,omitempty"`
	Music     *Music     `json:"music,omitempty"` // Music Assistant
	Plex      *Music     `json:"plex,omitempty"`
}

// Account is a mail account to use, from its settings.
func Account(m config.Mail) *mail.Account {
	return &mail.Account{Name: m.Name, Server: m.Server, User: m.User, Password: m.Password, Folders: m.Folders, For: m.For,
		Brief: m.Brief(), New: m.New(), Sorts: m.Sorts(), FreeLabels: m.FreeLabels()}
}

func fromConfig(m config.Mail) Mail {
	return Mail{Settings{m.Name, m.Server, m.User, m.Folders, m.For, m.Check, m.Access, m.Ask}, m.Password}
}

// valid checks the settings and fills in the usual ones.
func (m Mail) valid() (config.Mail, error) {
	c := config.Mail{Name: m.Name, Server: strings.TrimSpace(m.Server), User: strings.TrimSpace(m.User), Password: m.Password,
		Folders: slices.Clone(m.Folders), For: m.For, Check: m.Check, Access: m.Access, Ask: m.Ask}
	if c.Server == gmail {
		c.Password = strings.ReplaceAll(c.Password, " ", "") // as Google shows it
	}
	if err := c.Valid(); err != nil {
		return c, refuse(ErrInput, "%v", err)
	}
	if c.Password == "" {
		return c, refuse(ErrInput, "enter the password; it is asked for again when the server or user changes")
	}
	return c, nil
}

// Open reads the file and puts the accounts to use. A problem with it is for the
// page to show, and never keeps the rest from working.
func (m *Manager) Open() {
	m.changing.Lock()
	defer m.changing.Unlock()
	all, err := m.read()
	if err != nil {
		log.Printf("connections: %v", err)
	}
	m.mu.Lock()
	m.problem = err
	m.mu.Unlock()
	if err := m.use(all, assistant.Gone{}); err != nil {
		log.Printf("connections: %v", err)
	}
}

func (m *Manager) read() (in kept, err error) {
	data, err := m.File.Load()
	if err != nil || data == nil {
		return in, err
	}
	if json.Unmarshal(data, &in) != nil || in.Version < 1 {
		return kept{}, fmt.Errorf("%w: what is in the file makes no sense", ErrLocked)
	}
	if in.Version > version {
		return kept{}, fmt.Errorf("%w: the file is from a newer Tuesdaisy", ErrLocked)
	}
	return in, nil
}

// use puts these accounts to use. Of accounts that are gone nothing is kept. The fresh ones were just made and tried.
func (m *Manager) use(all kept, gone assistant.Gone, fresh ...part) error {
	m.mu.Lock()
	boxes, bad := map[string]*mail.Account{}, map[string]string{}
	var links assistant.Connections
	for _, one := range all.Mail {
		m.Secrets.Add(one.Password)
		box := m.boxes[one.Name]
		if i := slices.IndexFunc(m.all.Mail, func(was Mail) bool { return was.Name == one.Name }); box == nil || !reflect.DeepEqual(m.all.Mail[i], one) {
			c, err := one.valid()
			if err != nil {
				bad[one.Name] = err.Error()
				continue
			}
			box = m.account(c)
			if m.Count != nil {
				m.Count(assistant.Connections{Mail: []*mail.Account{box}})
			}
		}
		boxes[one.Name] = box
		links.Mail = append(links.Mail, box)
	}
	m.useCalendars(all.Calendars, fresh, &links)
	m.useFolders(all.Folders, &links)
	m.useMusic(all, &links)
	m.all, m.boxes, m.bad = all, boxes, bad
	m.mu.Unlock()
	return m.Assistant.Replace(links, gone)
}

func (m *Manager) account(c config.Mail) *mail.Account {
	box := Account(c)
	box.TLS = m.TLS
	return box
}

func has(all []Mail, name string) bool {
	return slices.ContainsFunc(all, func(one Mail) bool { return one.Name == name })
}

// List returns the mail accounts, and what is wrong with the file, if anything is.
// Nothing in it is a secret.
func (m *Manager) List() (out []Shown, problem error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out = []Shown{}
	for _, one := range m.all.Mail {
		out = append(out, Shown{Settings: one.Settings, Problem: m.bad[one.Name]})
	}
	return out, m.problem
}

// state returns what there is, if it can be changed.
func (m *Manager) state() (kept, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return kept{Mail: slices.Clone(m.all.Mail), Calendars: slices.Clone(m.all.Calendars), Folders: slices.Clone(m.all.Folders), Music: m.all.Music, Plex: m.all.Plex}, m.problem
}

// save keeps these accounts and then puts them to use.
func (m *Manager) save(all kept, gone assistant.Gone, fresh ...part) error {
	// As low as will do, so that an older Tuesdaisy can still read it.
	switch {
	case all.Plex != nil:
		all.Version = version
	case all.Music != nil:
		all.Version = versionMusic
	case len(all.Folders) > 0:
		all.Version = versionFolders
	case len(all.Calendars) > 0:
		all.Version = versionCalendars
	default:
		all.Version = versionMail
	}
	data, err := json.Marshal(all)
	if err != nil {
		return err
	}
	if err := m.File.Save(data); err != nil {
		return err
	}
	return m.use(all, gone, fresh...)
}

// worked passes on that an account was tried, so that an old problem is not shown
// any more. It returns the error it is given.
func (m *Manager) worked(service string, err error) error {
	if err == nil && m.Worked != nil {
		m.Worked(service)
	}
	return err
}

// withPassword fills in the password that is kept, if the account is still the
// same. It must not go to another server.
func withPassword(all []Mail, in Mail) Mail {
	for _, one := range all {
		if in.Password == "" && one.Name == in.Name && one.Server == in.Server && one.User == in.User {
			in.Password = one.Password
		}
	}
	return in
}

// try signs in and returns all folders there are.
func (m *Manager) try(ctx context.Context, c config.Mail) ([]string, error) {
	m.Secrets.Add(c.Password)
	found, err := m.account(c).AllFolders(ctx)
	if err != nil {
		return nil, refuse(ErrConnect, "%s", m.Secrets.Censor(err.Error()))
	}
	return found, nil
}

// Folders signs in with what the user has filled in so far, and returns the
// folders to choose from.
func (m *Manager) Folders(ctx context.Context, in Mail) ([]string, error) {
	all, err := m.state()
	if err != nil {
		return nil, err
	}
	in = withPassword(all.Mail, in)
	c, err := Mail{Settings{Name: "new", Server: in.Server, User: in.User}, in.Password}.valid()
	if err != nil {
		return nil, err
	}
	return m.try(ctx, c)
}

// tried is an account that works, with its settings complete.
func (m *Manager) tried(ctx context.Context, in Mail) (Mail, error) {
	c, err := in.valid()
	if err != nil {
		return in, err
	}
	found, err := m.try(ctx, c)
	if err != nil {
		return in, err
	}
	for _, folder := range c.Folders {
		if !slices.Contains(found, folder) {
			return in, refuse(ErrInput, "there is no folder %q", folder)
		}
	}
	return fromConfig(c), nil
}

// Add connects a new account.
func (m *Manager) Add(ctx context.Context, in Mail) error {
	m.changing.Lock()
	defer m.changing.Unlock()
	all, err := m.state()
	if err != nil {
		return err
	}
	if has(all.Mail, in.Name) {
		return refuse(ErrThere, "there is an account %q already", in.Name)
	}
	if in, err = m.tried(ctx, in); err != nil {
		return err
	}
	all.Mail = append(all.Mail, in)
	return m.worked(MailService+in.Name, m.save(all, assistant.Gone{}))
}

// Change replaces the settings of an account. Without a password it keeps the one
// it has.
func (m *Manager) Change(ctx context.Context, in Mail) error {
	m.changing.Lock()
	defer m.changing.Unlock()
	all, err := m.state()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(all.Mail, func(one Mail) bool { return one.Name == in.Name })
	if i < 0 {
		return ErrNone
	}
	if in, err = m.tried(ctx, withPassword(all.Mail, in)); err != nil {
		return err
	}
	var gone assistant.Gone
	if was := all.Mail[i]; was.Server != in.Server || was.User != in.User {
		gone.Mail = []string{in.Name} // another mailbox
	}
	all.Mail[i] = in
	return m.worked(MailService+in.Name, m.save(all, gone))
}

// Remove disconnects an account and forgets its password.
func (m *Manager) Remove(name string) error {
	m.changing.Lock()
	defer m.changing.Unlock()
	all, err := m.state()
	if err != nil {
		return err
	}
	if !has(all.Mail, name) {
		return ErrNone
	}
	all.Mail = slices.DeleteFunc(all.Mail, func(one Mail) bool { return one.Name == name })
	return m.save(all, assistant.Gone{Mail: []string{name}})
}

// StartOver sets a file that cannot be opened aside, and begins with none.
func (m *Manager) StartOver() error {
	m.changing.Lock()
	defer m.changing.Unlock()
	if _, err := m.state(); !errors.Is(err, ErrLocked) {
		return refuse(ErrInput, "there is nothing wrong with the file")
	}
	if err := m.File.SetAside(time.Now()); err != nil {
		return err
	}
	m.mu.Lock()
	m.problem = nil
	m.mu.Unlock()
	return nil
}
