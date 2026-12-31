package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func getenv(name string) string { return map[string]string{"KEY": "secret"}[name] }

func TestRead(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	load := func(text string) (File, error) {
		if err := os.WriteFile(filepath.Join(home, "c.toml"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return Read("~/c.toml", getenv)
	}
	if got, err := load(""); err != nil || got.Unused != nil {
		t.Fatal(got, err)
	}
	// It is from before they were on the page, and no reason not to start.
	got, err := load("[mail.me]\nserver = \"x\"\n[calendars.a]\ntype = \"ics\"\n[calendars.b]\nid = \"x\"\n[alexandria]\nkey_env = \"KEY\"\n")
	if err != nil || got.Alexandria == nil || !slices.Equal(got.Unused, []string{"[mail]", "[calendars]"}) {
		t.Fatal(got, err)
	}
	for text, want := range map[string]string{"[calendar.me]\nx = 1\n": "unknown setting", "nonsense": ""} {
		if _, err := load(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", text, err)
		}
	}
	if got, err := Read("", nil); got.Alexandria != nil || err != nil {
		t.Fatal(got, err)
	}
	if _, err := Read(filepath.Join(home, "none"), nil); err == nil {
		t.Fatal("a missing file is accepted")
	}
}

func TestCalendars(t *testing.T) {
	google := Calendar{Name: "me", Type: Google, ID: "a@b", For: "my  own"}
	dav := Calendar{Name: "us", Type: CalDAV, URL: "https://x.test", User: "me", Calendar: "Family", For: "us"}
	link := Calendar{Name: "trips", Type: ICS}
	c := google
	if err := c.Valid(); err != nil || c.Ask != AskAlways || c.For != "my own" || c.ReadOnly() {
		t.Fatal(c, err)
	}
	c = dav
	if err := c.Valid(); err != nil || c.Place() != "https://x.test me Family" {
		t.Fatal(c, err)
	}
	c = link
	if err := c.Valid(); err != nil || !c.ReadOnly() || c.Ask != "" {
		t.Fatal(c, err)
	}
	c = dav
	c.Access, c.For = "read", ""
	if err := c.Valid(); err != nil || !c.ReadOnly() || c.Ask != "" {
		t.Fatal(c, err)
	}
	for _, one := range []struct {
		from   Calendar
		change func(*Calendar)
		want   string
	}{
		{google, func(c *Calendar) { c.Ask = "nevr" }, "ask must be"},
		{google, func(c *Calendar) { c.Type = "outlook" }, "type must be"},
		{google, func(c *Calendar) { c.ID = "" }, "id is missing"},
		{google, func(c *Calendar) { c.For = " " }, "for must"},
		{google, func(c *Calendar) { c.Name = "own" }, "a name has"},
		{google, func(c *Calendar) { c.Name = "Me" }, "a name has"},
		{google, func(c *Calendar) { c.User = "x" }, "for the type caldav"},
		{dav, func(c *Calendar) { c.ID = "x" }, "for the type google"},
		{dav, func(c *Calendar) { c.Calendar = "" }, "all needed"},
		{dav, func(c *Calendar) { c.Name = "google" }, "called google"},
		{dav, func(c *Calendar) { c.Access, c.Ask = "read", "always" }, "ask is for"},
		{link, func(c *Calendar) { c.Ask = "never" }, "ask is for"},
		{link, func(c *Calendar) { c.Access = "write" }, "only be read"},
		{link, func(c *Calendar) { c.Access = "raed" }, "access must be"},
		{link, func(c *Calendar) { c.URL = "https://x.test" }, "only the link"},
	} {
		c := one.from
		one.change(&c)
		if err := c.Valid(); err == nil || !strings.Contains(err.Error(), one.want) {
			t.Errorf("%s: %v", one.want, err)
		}
	}
}

func TestMail(t *testing.T) {
	good := Mail{Name: "me", Server: "imap.x.test:1993", User: "a@b"}
	m := good
	if err := m.Valid(); err != nil || m.Brief() || m.Sorts() || !slices.Equal(m.Folders, []string{"INBOX"}) {
		t.Fatal(m, err)
	}
	m = good
	m.Check = "new"
	if err := m.Valid(); err != nil || !m.New() || !m.Brief() {
		t.Error(m, err)
	}
	for ask, free := range map[string]bool{"": false, "smart": true} {
		m = good
		m.Access, m.Ask = "write", ask
		if err := m.Valid(); err != nil || !m.Sorts() || m.FreeLabels() != free {
			t.Error(m, err)
		}
	}
	for want, change := range map[string]func(*Mail){
		"check must be":   func(m *Mail) { m.Check = "always" },
		"twice":           func(m *Mail) { m.Folders = []string{"a", "a"} },
		"ask is for":      func(m *Mail) { m.Ask = "never" },
		"access must be":  func(m *Mail) { m.Access = "delete" },
		"ask must be":     func(m *Mail) { m.Access, m.Ask = "write", "nevr" },
		"server must be":  func(m *Mail) { m.Server = "https://imap.x.test" },
		"user is missing": func(m *Mail) { m.User = "" },
		"a name has":      func(m *Mail) { m.Name = "Me" },
	} {
		m := good
		change(&m)
		if err := m.Valid(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}
