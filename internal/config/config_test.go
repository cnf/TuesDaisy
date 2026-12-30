package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func read(t *testing.T, text string) ([]Calendar, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return Calendars(path, func(name string) string { return map[string]string{"KEY": "secret"}[name] })
}

func TestCalendars(t *testing.T) {
	const good = "[calendars.me]\ntype = \"google\"\nid = \"a@b\"\nkey_env = \"KEY\"\nfor = \"my  own\"\n"
	got, err := read(t, good+strings.Replace(good, "me", "family", 1)+"ask = \"never\"\n")
	if err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
	if got[0].Name != "family" || got[0].Ask != AskNever || got[1].Ask != AskAlways || got[1].For != "my own" || got[1].Key != "secret" {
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
	if got, err := Calendars("", nil); got != nil || err != nil {
		t.Fatal(got, err)
	}
	if _, err := Calendars(filepath.Join(t.TempDir(), "none"), nil); err == nil {
		t.Fatal("a missing file is accepted")
	}
}
