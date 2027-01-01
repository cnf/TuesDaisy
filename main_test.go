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
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[alexandria]\nkey_env = \"THEIRS\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TUESDAISY_CONFIG", path)
	t.Setenv("THEIRS", "a key of theirs")
	t.Setenv("TUESDAISY_API_KEY", "a key of ours")
	s, err := ownSecrets()
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Censor("a key of ours, a key of theirs"); strings.Contains(got, "ours") || strings.Contains(got, "theirs") {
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

func TestUnused(t *testing.T) {
	t.Setenv("TUESDAISY_CALENDAR_URL", "")
	t.Setenv("TUESDAISY_GOOGLE_CALENDAR", "")
	t.Setenv("TUESDAISY_GOOGLE_KEY", "")
	if got := unused(config.File{}); len(got) != 0 {
		t.Fatal(got)
	}
	t.Setenv("TUESDAISY_GOOGLE_KEY", "hush")
	if got := strings.Join(unused(config.File{Unused: []string{"[mail]"}}), " "); got != "[mail] TUESDAISY_GOOGLE_KEY" {
		t.Fatal(got)
	}
}
