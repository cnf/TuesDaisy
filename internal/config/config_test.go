package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func getenv(name string) string { return map[string]string{"KEY": "secret"}[name] }

func read(t *testing.T, text string) ([]Calendar, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Read(path, getenv)
	return got.Calendars, err
}

func TestCalendars(t *testing.T) {
	const good = "[calendars.me]\ntype = \"google\"\nid = \"a@b\"\nkey_env = \"KEY\"\nfor = \"my  own\"\n"
	got, err := read(t, good+strings.Replace(good, "me", "family", 1)+"ask = \"never\"\n")
	if err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
	if got[0].Name != "family" || got[0].Ask != AskNever || got[1].Ask != AskAlways || got[1].For != "my own" || got[1].Secret != "secret" {
		t.Fatalf("%+v", got)
	}
	for text, want := range map[string]string{
		good + "asks = \"never\"\n":                               "unknown setting calendars.me.asks",
		good + "ask = \"nevr\"\n":                                 "ask must be",
		"[calendar.me]\n":                                         "unknown setting",
		strings.Replace(good, "google", "outlook", 1):             "type must be",
		strings.Replace(good, "a@b", "", 1):                       "id is missing",
		strings.Replace(good, "my  own", " ", 1):                  "for must",
		strings.Replace(good, "calendars.me", "calendars.own", 1): "a name has",
		strings.Replace(good, "calendars.me", "calendars.Me", 1):  "a name has",
		strings.Replace(good, "KEY", "OTHER", 1):                  "OTHER is not set",
		strings.Replace(good, "KEY", "{secret-text}", 1):          "key_env must",
		"nonsense": "",
	} {
		if _, err := read(t, text); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "secret-text") {
			t.Errorf("%s: %v", text, err)
		}
	}
	const dav = "[calendars.us]\ntype = \"caldav\"\nurl = \"https://x.test\"\nuser = \"me\"\npassword_env = \"KEY\"\ncalendar = \"Family\"\nfor = \"us\"\n"
	got, err = read(t, dav)
	if err != nil || len(got) != 1 || got[0].Secret != "secret" || got[0].Place() != "https://x.test me Family" {
		t.Fatal(got, err)
	}
	for text, want := range map[string]string{
		dav + "id = \"x\"\n":                                        "for the type google",
		good + "user = \"x\"\n":                                     "for the type caldav",
		strings.Replace(dav, "Family", "", 1):                       "all needed",
		strings.Replace(dav, "calendars.us", "calendars.google", 1): "called google",
		strings.Replace(dav, "KEY", "secret-text", 1):               "password_env must",
	} {
		if _, err := read(t, text); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "secret-text") {
			t.Errorf("%s: %v", text, err)
		}
	}
	const link = "[calendars.trips]\ntype = \"ics\"\nurl_env = \"KEY\"\n"
	got, err = read(t, link+strings.Replace(dav, "for = \"us\"\n", "access = \"read\"\n", 1))
	if err != nil || len(got) != 2 || !got[0].ReadOnly() || !got[1].ReadOnly() || got[0].Ask+got[1].Ask != "" || got[0].Secret != "secret" {
		t.Fatal(got, err)
	}
	for text, want := range map[string]string{
		link + "ask = \"never\"\n":                             "ask is for",
		link + "access = \"write\"\n":                          "only be read",
		link + "url = \"https://secret-text\"\n":               "is a secret",
		link + "user = \"me\"\n":                               "takes only",
		link + "access = \"raed\"\n":                           "access must be",
		dav + "access = \"read\"\nask = \"always\"\n":          "ask is for",
		dav + "url_env = \"KEY\"\n":                            "for the type ics",
		strings.Replace(link, "KEY", "https://secret-text", 1): "url_env must",
	} {
		if _, err := read(t, text); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "secret-text") {
			t.Errorf("%s: %v", text, err)
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, "c.toml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read("~/c.toml", nil); err != nil {
		t.Fatal(err)
	}
	if got, err := Read("", nil); got.Calendars != nil || err != nil {
		t.Fatal(got, err)
	}
	if _, err := Read(filepath.Join(t.TempDir(), "none"), nil); err == nil {
		t.Fatal("a missing file is accepted")
	}
}

func TestMail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	load := func(text string) ([]Mail, error) {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := Read(path, getenv)
		return got.Mail, err
	}
	const good = "[mail.me]\nserver = \"imap.x.test\"\nuser = \"a@b\"\npassword_env = \"KEY\"\n"
	got, err := load(good + "[mail.work]\nserver = \"imap.y.test:1993\"\nuser = \"c\"\npassword_env = \"KEY\"\nfolders = [\"INBOX\", \"A b\"]\ncheck = \"brief\"\n")
	if err != nil || len(got) != 2 || got[0].Brief() || got[0].Folders[0] != "INBOX" || got[0].Password != "secret" || !got[1].Brief() || len(got[1].Folders) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err := load(good + "check = \"new\"\n"); err != nil || !got[0].New() || !got[0].Brief() {
		t.Error(got, err)
	}
	for text, want := range map[string][2]bool{"": {}, "access = \"write\"\n": {true, false}, "access = \"write\"\nask = \"smart\"\n": {true, true}} {
		if got, err := load(good + text); err != nil || got[0].Sorts() != want[0] || got[0].FreeLabels() != want[1] {
			t.Errorf("%s: %+v %v", text, got, err)
		}
	}
	for text, want := range map[string]string{
		good + "check = \"always\"\n":                        "check must be",
		good + "folders = [\"a\", \"a\"]\n":                  "twice",
		good + "ask = \"never\"\n":                           "ask is for",
		good + "access = \"delete\"\n":                       "access must be",
		good + "access = \"write\"\nask = \"nevr\"\n":        "ask must be",
		good + "send = true\n":                               "unknown setting mail.me.send",
		strings.Replace(good, "imap.x", "https://imap.x", 1): "server must be",
		strings.Replace(good, "a@b", "", 1):                  "user is missing",
		strings.Replace(good, "KEY", "secret-text", 1):       "password_env must",
		strings.Replace(good, "mail.me", "mail.Me", 1):       "a name has",
	} {
		if _, err := load(text); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "secret-text") {
			t.Errorf("%s: %v", text, err)
		}
	}
}
