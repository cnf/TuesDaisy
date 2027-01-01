// Package config reads the optional configuration file, which holds no secrets,
// only the names of the variables that do. It also checks the settings of the
// calendars and mail accounts that are connected on the page.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// When a change to a calendar waits for the user's tap.
const (
	AskAlways = "always"
	AskSmart  = "smart" // not if a second model finds that they asked for exactly it
	AskNever  = "never" // not for what they ask in the chat
)

const maxFor = 200

// Kinds of calendar.
const (
	Google = "google"
	CalDAV = "caldav"
	ICS    = "ics" // a link, which can only be read
)

// What Daisy may do with a calendar.
const (
	accessRead  = "read"
	accessWrite = "write"
)

// Calendar is one of the user's.
type Calendar struct {
	Name   string
	Type   string
	For    string
	Access string
	Ask    string // empty if it can only be read

	ID string // for Google

	// For CalDAV.
	URL, User string
	Calendar  string // what it is called there

	Secret string // the key, password or link
}

// ReadOnly reports whether Daisy may never write to it.
func (c Calendar) ReadOnly() bool { return c.Access == accessRead }

// Place tells calendars that are no links apart, whatever they are called here.
func (c Calendar) Place() string {
	if c.Type == Google {
		return c.ID
	}
	return strings.Join([]string{c.URL, c.User, c.Calendar}, " ")
}

var (
	calendarName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,19}$`)
	variable     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	taken        = []string{"own", "shared", "g"}
)

// File is what the configuration file says.
type File struct {
	Alexandria *Alexandria // nil if it is not set up
	Unused     []string    // sections from before they were on the page
}

// Read reads the file. Anything it does not know is an error, so that a typing
// mistake cannot loosen a rule. Without a path there is nothing.
func Read(path string, getenv func(string) string) (out File, err error) {
	if path == "" {
		return out, nil
	}
	// No shell has seen a path that comes from a service file or from devenv.
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return out, err
		}
		path = filepath.Join(home, rest)
	}
	var file struct {
		Alexandria *Alexandria `toml:"alexandria"`
	}
	meta, err := toml.DecodeFile(path, &file)
	if err != nil {
		return out, err
	}
	for _, key := range meta.Undecoded() {
		if key[0] != "mail" && key[0] != "calendars" {
			return out, fmt.Errorf("unknown setting %s", key)
		}
		if section := "[" + key[0] + "]"; !slices.Contains(out.Unused, section) {
			out.Unused = append(out.Unused, section)
		}
	}
	if file.Alexandria != nil {
		if err := file.Alexandria.check(getenv); err != nil {
			return File{}, fmt.Errorf("alexandria: %w", err)
		}
		out.Alexandria = file.Alexandria
	}
	return out, nil
}

var (
	errNotGoogle = errors.New("url, user and calendar are for the type caldav")
	errNotCalDAV = errors.New("id is for the type google")
	errNotICS    = errors.New("the type ics takes only the link")
)

// Valid checks all but the secret, and fills in what was left out.
func (c *Calendar) Valid() error {
	c.For = strings.Join(strings.Fields(c.For), " ")
	if !calendarName.MatchString(c.Name) || slices.Contains(taken, c.Name) {
		return errors.New("a name has up to 20 small letters, digits and dashes, starts with a letter, and is not own, shared or g")
	}
	if err := c.rules(); err != nil {
		return err
	}
	if (c.For == "" && !c.ReadOnly()) || len([]rune(c.For)) > maxFor {
		return fmt.Errorf("for must say in at most %d characters what belongs in it", maxFor)
	}
	if c.Name == Google && c.Type != Google {
		return errors.New("only a Google calendar can be called google")
	}
	return c.place()
}

// place checks that it says where the calendar is, in the way of its type.
func (c *Calendar) place() error {
	switch c.Type {
	case Google:
		if c.URL+c.User+c.Calendar != "" {
			return errNotGoogle
		}
		if c.ID == "" {
			return errors.New("id is missing")
		}
	case CalDAV:
		if c.ID != "" {
			return errNotCalDAV
		}
		if c.URL == "" || c.User == "" || c.Calendar == "" {
			return errors.New("url, user and calendar are all needed")
		}
	case ICS:
		if c.URL+c.ID+c.User+c.Calendar != "" {
			return errNotICS
		}
	default:
		return errors.New(`type must be "google", "caldav" or "ics"`)
	}
	return nil
}

// rules fills in and checks what Daisy may do.
func (c *Calendar) rules() error {
	if c.Access == "" {
		c.Access = accessWrite
		if c.Type == ICS {
			c.Access = accessRead
		}
	}
	switch {
	case c.Access != accessRead && c.Access != accessWrite:
		return errors.New(`access must be "read" or "write"`)
	case c.Type == ICS && !c.ReadOnly():
		return errors.New("a link can only be read")
	case c.ReadOnly() && c.Ask != "":
		return errors.New("ask is for calendars that can be written to")
	case c.ReadOnly():
		return nil
	case c.Ask == "":
		c.Ask = AskAlways
	}
	if c.Ask != AskAlways && c.Ask != AskSmart && c.Ask != AskNever {
		return errors.New(`ask must be "always", "smart" or "never"`)
	}
	return nil
}

// secret reads the variable that a setting names.
func secret(setting, name string, getenv func(string) string) (string, error) {
	if !variable.MatchString(name) {
		// Not repeated, as it may be the secret itself.
		return "", fmt.Errorf("%s must be the name of the variable that holds it", setting)
	}
	value := getenv(name)
	if value == "" {
		return "", fmt.Errorf("the variable %s is not set", name)
	}
	return value, nil
}
