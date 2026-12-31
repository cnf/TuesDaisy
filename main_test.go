package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/config"
	"tuesdaisy/internal/store"
)

func TestDataFromTheOldNameIsMoved(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_DATA_HOME", base)
	t.Setenv("TUESDAISY_DATA", "")
	old, dir := filepath.Join(base, "funes"), filepath.Join(base, "tuesdaisy")
	if got, err := dataDir(); err != nil || got != dir {
		t.Fatal("fresh start:", got, err)
	}
	if err := os.MkdirAll(old, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "push-keys.json"), []byte("keys"), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(old, "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Append("user", "hello", time.Now()); err != nil {
		t.Fatal(err)
	}

	if _, err := dataDir(); err == nil {
		t.Fatal("moved while in use")
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("new folder made while the old one is in use")
	}
	if _, err := db.Append("user", "still works", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	for range 2 { // the second start finds it in place
		if got, err := dataDir(); err != nil || got != dir {
			t.Fatal(got, err)
		}
	}
	if _, err := os.Stat(old); err == nil {
		t.Fatal("old folder left behind")
	}
	if keys, err := os.ReadFile(filepath.Join(dir, "push-keys.json")); err != nil || string(keys) != "keys" {
		t.Fatal(string(keys), err)
	}
	if db, err = store.Open(filepath.Join(dir, "data.db")); err != nil {
		t.Fatal(err)
	}
	if n, err := db.Count(); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestAddresses(t *testing.T) {
	for _, one := range []struct {
		chosen, tailscale string
		joined            bool
		want              string
	}{
		{"", "", false, "127.0.0.1:8484"},
		{"", "", true, "127.0.0.1:8484"}, // Tailscale was turned off again
		{"", "daisy", false, "127.0.0.1:8484"},
		{"", "daisy", true, ""},
		{"127.0.0.1:1,[::1]:1", "daisy", true, "127.0.0.1:1 [::1]:1"},
	} {
		if got := strings.Join(addresses(one.chosen, one.tailscale, one.joined), " "); got != one.want {
			t.Errorf("%+v: %q", one, got)
		}
	}
}

func TestOwnSecrets(t *testing.T) {
	t.Setenv("TUESDAISY_CONFIG", "")
	t.Setenv("TUESDAISY_API_KEY", "a key of ours")
	t.Setenv("TUESDAISY_CALENDAR_URL", "Trips=https://x.test/hush.ics?a=b,https://y.test/hush.ics")
	s, err := ownSecrets()
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Censor("a key of ours, https://x.test/hush.ics?a=b https://y.test/hush.ics"); strings.Contains(got, "ours") || strings.Contains(got, "hush") {
		t.Fatal(got)
	}
}

func TestTidyAt(t *testing.T) {
	for text, want := range map[string]float64{"": 200000, "0.5": 0.5, "0.8": 0.8, "50000": 50000} {
		if got, err := tidyAt(text); err != nil || got != want {
			t.Error(text, got, err)
		}
	}
	for _, bad := range []string{"0", "-1", "0.9", "1", "500", "80%", "nan", "inf"} {
		if _, err := tidyAt(bad); err == nil {
			t.Error(bad)
		}
	}
}

func TestOldCalendars(t *testing.T) {
	t.Setenv("TUESDAISY_GOOGLE_CALENDAR", "me@mail.test")
	t.Setenv("TUESDAISY_GOOGLE_KEY", "k")
	t.Setenv("TUESDAISY_CALENDAR_URL", "TripIt=https://x.test/a,https://x.test/b,Work=https://x.test/c,google=https://x.test/d,A_very_long_name_of_a_calendar=https://x.test/e")
	var got []string
	for _, one := range oldCalendars(config.File{Calendars: []config.Calendar{{Name: "work", Type: config.CalDAV, PasswordEnv: "P"}}}) {
		got = append(got, one.Was+">"+one.Settings.Name)
		if one.Settings.Type == config.ICS {
			if err := one.Settings.Valid(); err != nil {
				t.Error(one.Settings.Name, err)
			}
		}
	}
	if all := strings.Join(got, " "); all != "work>work google>google TripIt>tripit 2>link-2 Work>work-2 google>link-google A_very_long_name_of_a_calendar>a-very-long-name" {
		t.Fatal(all)
	}
}
