package config

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// When Daisy looks at an account.
const (
	checkAsked = "asked"
	checkBrief = "brief"
	checkNew   = "new" // and for the brief
)

const maxFolders = 10

var mailServer = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:[0-9]{1,5})?$`)

// Mail is a mailbox that Daisy can read.
type Mail struct {
	Name        string   `toml:"-"`
	Server      string   `toml:"server"`
	User        string   `toml:"user"`
	PasswordEnv string   `toml:"password_env"`
	Folders     []string `toml:"folders"`
	For         string   `toml:"for"`
	Check       string   `toml:"check"`
	Access      string   `toml:"access"`
	Ask         string   `toml:"ask"` // empty if it can only be read

	Password string `toml:"-"` // what the variable holds
}

// Brief reports whether she may look without being asked, for the morning brief.
func (m Mail) Brief() bool { return m.Check == checkBrief || m.Check == checkNew }

// New reports whether she looks for new mail all day.
func (m Mail) New() bool { return m.Check == checkNew }

// Sorts reports whether she may sort mail, which never deletes any.
func (m Mail) Sorts() bool { return m.Access == accessWrite }

// FreeLabels reports whether adding a label that exists needs no tap.
func (m Mail) FreeLabels() bool { return m.Sorts() && m.Ask != AskAlways }

// rules fills in and checks what Daisy may do. Unlike a calendar, mail can only
// be read unless the user says otherwise.
func (m *Mail) rules() error {
	if m.Access == "" {
		m.Access = accessRead
	}
	switch {
	case m.Access != accessRead && m.Access != accessWrite:
		return errors.New(`access must be "read" or "write"`)
	case m.Access == accessRead && m.Ask != "":
		return errors.New(`ask is for accounts with access = "write"`)
	case m.Access == accessRead:
		return nil
	case m.Ask == "":
		m.Ask = AskAlways
	}
	if m.Ask != AskAlways && m.Ask != AskSmart && m.Ask != AskNever {
		return errors.New(`ask must be "always", "smart" or "never"`)
	}
	return nil
}

func (m *Mail) check(getenv func(string) string) (err error) {
	if err := m.Valid(); err != nil {
		return err
	}
	m.Password, err = secret("password_env", m.PasswordEnv, getenv)
	return err
}

// Valid checks all but the password, and fills in what was left out.
func (m *Mail) Valid() error {
	m.For = strings.Join(strings.Fields(m.For), " ")
	if m.Check == "" {
		m.Check = checkAsked
	}
	if len(m.Folders) == 0 {
		m.Folders = []string{"INBOX"}
	}
	switch {
	case !calendarName.MatchString(m.Name):
		return errors.New("a name has up to 20 small letters, digits and dashes, and starts with a letter")
	case !mailServer.MatchString(m.Server):
		return errors.New("server must be the name of the IMAP server, such as imap.gmail.com")
	case m.User == "":
		return errors.New("user is missing")
	case len([]rune(m.For)) > maxFor:
		return fmt.Errorf("for must be at most %d characters", maxFor)
	case m.Check != checkAsked && !m.Brief():
		return errors.New(`check must be "asked", "brief" or "new"`)
	case len(m.Folders) > maxFolders || slices.Contains(m.Folders, ""):
		return fmt.Errorf("folders must name at most %d folders", maxFolders)
	}
	for i, folder := range m.Folders {
		if slices.Contains(m.Folders[:i], folder) {
			return fmt.Errorf("the folder %q is there twice", folder)
		}
	}
	return m.rules()
}
