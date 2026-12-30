// Package config reads the optional configuration file. It holds no secrets,
// only the names of the variables that do.
package config

import (
	"errors"
	"fmt"
	"maps"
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

// Calendar is one that Daisy can write to.
type Calendar struct {
	Name   string `toml:"-"`
	Type   string `toml:"type"`
	ID     string `toml:"id"`
	KeyEnv string `toml:"key_env"`
	For    string `toml:"for"`
	Ask    string `toml:"ask"`

	Key string `toml:"-"` // what the variable holds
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
	case c.Type != "google":
		return errors.New(`type must be "google"`)
	case c.ID == "":
		return errors.New("id is missing")
	case c.For == "" || len([]rune(c.For)) > maxFor:
		return fmt.Errorf("for must say in at most %d characters what belongs in it", maxFor)
	case c.Ask != AskAlways && c.Ask != AskNever:
		return errors.New(`ask must be "always" or "never"`)
	case !variable.MatchString(c.KeyEnv):
		// Not repeated, as it may be the key itself.
		return errors.New("key_env must be the name of the variable that holds the key")
	}
	if c.Key = getenv(c.KeyEnv); c.Key == "" {
		return fmt.Errorf("the variable %s is not set", c.KeyEnv)
	}
	return nil
}
