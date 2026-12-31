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
	"tuesdaisy/internal/secrets"
	"tuesdaisy/internal/vault"
)

const (
	// MailService and the name of an account is what its visits are counted as.
	MailService = "mail "

	version = 1 // of the file
	gmail   = "imap.gmail.com"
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
	Old     bool   `json:"old,omitempty"`     // only in the configuration file
	Left    string `json:"left,omitempty"`    // what can be deleted now that it is here
	Problem string `json:"problem,omitempty"` // why it is not in use
}

// Manager has the accounts. Fields are set before Open.
type Manager struct {
	File      *vault.File
	Assistant *assistant.Assistant
	Secrets   *secrets.Scanner
	Count     func(*mail.Account) // has the visits of an account counted
	// Base is what comes from the configuration file and variables, Old the mail
	// accounts among it, and Variables all that the file names for its secrets.
	Base      assistant.Connections
	Old       []config.Mail
	Variables []string
	TLS       *tls.Config // only set by tests

	changing sync.Mutex // one change at a time; it can take as long as a server does

	mu      sync.Mutex // guards what follows
	all     []Mail
	boxes   map[string]*mail.Account // those in use
	bad     map[string]string        // what is wrong with the others
	problem error                    // with the file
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
	if err := m.use(all); err != nil {
		log.Printf("connections: %v", err)
	}
}

func (m *Manager) read() ([]Mail, error) {
	data, err := m.File.Load()
	if err != nil || data == nil {
		return nil, err
	}
	var in struct {
		Version int    `json:"version"`
		Mail    []Mail `json:"mail"`
	}
	if json.Unmarshal(data, &in) != nil || in.Version < 1 {
		return nil, fmt.Errorf("%w: what is in the file makes no sense", ErrLocked)
	}
	if in.Version > version {
		return nil, fmt.Errorf("%w: the file is from a newer Tuesdaisy", ErrLocked)
	}
	return in.Mail, nil
}

// use puts these accounts to use, beside those from elsewhere. Of accounts that
// are gone nothing is kept.
func (m *Manager) use(all []Mail, gone ...string) error {
	m.mu.Lock()
	boxes, bad := map[string]*mail.Account{}, map[string]string{}
	links := m.Base
	links.Mail = nil
	for _, one := range all {
		m.Secrets.Add(one.Password)
		box := m.boxes[one.Name]
		if i := slices.IndexFunc(m.all, func(was Mail) bool { return was.Name == one.Name }); box == nil || !reflect.DeepEqual(m.all[i], one) {
			c, err := one.valid()
			if err != nil {
				bad[one.Name] = err.Error()
				continue
			}
			box = m.account(c)
			if m.Count != nil {
				m.Count(box)
			}
		}
		boxes[one.Name] = box
		links.Mail = append(links.Mail, box)
	}
	for _, box := range m.Base.Mail {
		if !has(all, box.Name) {
			links.Mail = append(links.Mail, box)
		}
	}
	m.all, m.boxes, m.bad = all, boxes, bad
	m.mu.Unlock()
	return m.Assistant.Replace(links, gone...)
}

func (m *Manager) account(c config.Mail) *mail.Account {
	box := Account(c)
	box.TLS = m.TLS
	return box
}

func has(all []Mail, name string) bool {
	return slices.ContainsFunc(all, func(one Mail) bool { return one.Name == name })
}

// List returns the accounts, and what is wrong with the file, if anything is.
// Nothing in it is a secret.
func (m *Manager) List() (out []Shown, problem error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out = []Shown{}
	for _, one := range m.all {
		out = append(out, Shown{Settings: one.Settings, Left: m.left(one.Name), Problem: m.bad[one.Name]})
	}
	for _, one := range m.Old {
		if !has(m.all, one.Name) {
			out = append(out, Shown{Settings: fromConfig(one).Settings, Old: true})
		}
	}
	return out, m.problem
}

func (m *Manager) old(name string) *config.Mail {
	if i := slices.IndexFunc(m.Old, func(one config.Mail) bool { return one.Name == name }); i >= 0 {
		return &m.Old[i]
	}
	return nil
}

// left says what is still in the configuration file of an account that is here.
func (m *Manager) left(name string) string {
	old := m.old(name)
	if old == nil {
		return ""
	}
	out := "Delete [mail." + name + "] from the configuration file"
	uses := 0
	for _, variable := range m.Variables {
		if variable == old.PasswordEnv {
			uses++
		}
	}
	if uses == 1 {
		out += ", and then " + old.PasswordEnv + " from where you keep your secrets"
	}
	return out + "."
}

// state returns what there is, if it can be changed.
func (m *Manager) state() ([]Mail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.all), m.problem
}

// save keeps these accounts and then puts them to use.
func (m *Manager) save(all []Mail, gone ...string) error {
	data, err := json.Marshal(map[string]any{"version": version, "mail": all})
	if err != nil {
		return err
	}
	if err := m.File.Save(data); err != nil {
		return err
	}
	return m.use(all, gone...)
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
	in = withPassword(all, in)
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
	if has(all, in.Name) {
		return refuse(ErrThere, "there is an account %q already", in.Name)
	}
	if m.old(in.Name) != nil {
		return refuse(ErrThere, "%q is in the configuration file; use Move here", in.Name)
	}
	if in, err = m.tried(ctx, in); err != nil {
		return err
	}
	return m.save(append(all, in))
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
	i := slices.IndexFunc(all, func(one Mail) bool { return one.Name == in.Name })
	if i < 0 {
		return ErrNone
	}
	if in, err = m.tried(ctx, withPassword(all, in)); err != nil {
		return err
	}
	was := all[i]
	all[i] = in
	if was.Server != in.Server || was.User != in.User {
		return m.save(all, in.Name) // another mailbox
	}
	return m.save(all)
}

// Move takes an account over from the configuration file, and returns what can be
// deleted there.
func (m *Manager) Move(ctx context.Context, name string) (left string, err error) {
	m.changing.Lock()
	defer m.changing.Unlock()
	all, err := m.state()
	if err != nil {
		return "", err
	}
	old := m.old(name)
	if old == nil {
		return "", ErrNone
	}
	if has(all, name) {
		return "", refuse(ErrThere, "%q is here already", name)
	}
	in, err := m.tried(ctx, fromConfig(*old))
	if err != nil {
		return "", err
	}
	return m.left(name), m.save(append(all, in))
}

// Remove disconnects an account and forgets its password.
func (m *Manager) Remove(name string) error {
	m.changing.Lock()
	defer m.changing.Unlock()
	all, err := m.state()
	if err != nil {
		return err
	}
	if !has(all, name) {
		return ErrNone
	}
	if m.old(name) != nil {
		return refuse(ErrThere, "%q is still in the configuration file, and would be used from there. Delete it there and restart first.", name)
	}
	return m.save(slices.DeleteFunc(all, func(one Mail) bool { return one.Name == name }), name)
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
