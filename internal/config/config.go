// Package config reads the optional configuration file. It holds no secrets,
// only the names of the variables that do.
package config

import (
	"errors"
	"fmt"
	"maps"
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
	AskNever  = "never" // not for what they ask in the chat
)

const maxFor = 200

// Kinds of calendar.
const (
	Google = "google"
	CalDAV = "caldav"
)

// Calendar is one that Daisy can write to.
type Calendar struct {
	Name string `toml:"-"`
	Type string `toml:"type"`
	For  string `toml:"for"`
	Ask  string `toml:"ask"`

	// For Google.
	ID     string `toml:"id"`
	KeyEnv string `toml:"key_env"`

	// For CalDAV.
	URL         string `toml:"url"`
	User        string `toml:"user"`
	PasswordEnv string `toml:"password_env"`
	Calendar    string `toml:"calendar"` // what it is called there

	Secret string `toml:"-"` // what the variable for the key or password holds
}

// Place tells calendars apart, whatever they are called here.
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

// Calendars reads the calendars in a file, by name. Anything it does not know is
// an error, so that a typing mistake cannot loosen a rule.
func Calendars(path string, getenv func(string) string) ([]Calendar, error) {
	if path == "" {
		return nil, nil
	}
	// No shell has seen a path that comes from a service file or from devenv.
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		path = filepath.Join(home, rest)
	}
	var file struct {
		Calendars map[string]Calendar `toml:"calendars"`
	}
	meta, err := toml.DecodeFile(path, &file)
	if err != nil {
		return nil, err
	}
	if unknown := meta.Undecoded(); len(unknown) > 0 {
		return nil, fmt.Errorf("unknown setting %s", unknown[0])
	}
	var out []Calendar
	for _, name := range slices.Sorted(maps.Keys(file.Calendars)) {
		c := file.Calendars[name]
		c.Name = name
		if err := c.check(getenv); err != nil {
			return nil, fmt.Errorf("calendar %q: %w", name, err)
		}
		out = append(out, c)
	}
	return out, nil
}

func (c *Calendar) check(getenv func(string) string) error {
	c.For = strings.Join(strings.Fields(c.For), " ")
	if c.Ask == "" {
		c.Ask = AskAlways
	}
	switch {
	case !calendarName.MatchString(c.Name) || slices.Contains(taken, c.Name):
		return errors.New("a name has up to 20 small letters, digits and dashes, starts with a letter, and is not own, shared or g")
	case c.For == "" || len([]rune(c.For)) > maxFor:
		return fmt.Errorf("for must say in at most %d characters what belongs in it", maxFor)
	case c.Ask != AskAlways && c.Ask != AskNever:
		return errors.New(`ask must be "always" or "never"`)
	}
	switch c.Type {
	case Google:
		return c.google(getenv)
	case CalDAV:
		return c.caldav(getenv)
	}
	return errors.New(`type must be "google" or "caldav"`)
}

func (c *Calendar) google(getenv func(string) string) error {
	switch {
	case c.URL+c.User+c.PasswordEnv+c.Calendar != "":
		return errors.New("url, user, password_env and calendar are for the type caldav")
	case c.ID == "":
		return errors.New("id is missing")
	}
	return c.secret("key_env", c.KeyEnv, getenv)
}

func (c *Calendar) caldav(getenv func(string) string) error {
	switch {
	case c.Name == Google:
		return errors.New("only a Google calendar can be called google")
	case c.ID+c.KeyEnv != "":
		return errors.New("id and key_env are for the type google")
	case c.URL == "" || c.User == "" || c.Calendar == "":
		return errors.New("url, user and calendar are all needed")
	}
	return c.secret("password_env", c.PasswordEnv, getenv)
}

// secret reads the variable that a setting names.
func (c *Calendar) secret(setting, name string, getenv func(string) string) error {
	if !variable.MatchString(name) {
		// Not repeated, as it may be the secret itself.
		return fmt.Errorf("%s must be the name of the variable that holds it", setting)
	}
	if c.Secret = getenv(name); c.Secret == "" {
		return fmt.Errorf("the variable %s is not set", name)
	}
	return nil
}
