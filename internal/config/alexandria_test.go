package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAlexandria(t *testing.T) {
	load := func(text string) (*Alexandria, error) {
		path := filepath.Join(t.TempDir(), "config.toml")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := Read(path, getenv)
		return got.Alexandria, err
	}
	const good = "[alexandria]\nkey_env = \"KEY\"\n"
	if got, err := load(""); err != nil || got != nil {
		t.Fatal(got, err)
	}
	if got, err := load(good + "daily_credits = 0\nblock = [\"x\"]\n"); err != nil || got.Key != "secret" || *got.Ask != 25 || *got.Daily != 0 || *got.Monthly != 1000 || got.Block[0] != "x" {
		t.Fatal(got, err)
	}
	for text, want := range map[string]string{good + "ask_above = -1\n": "ask_above", good + "block = [\"\"]\n": "block", good + "daily = 1\n": "unknown setting", "[alexandria]\n": "key_env"} {
		if _, err := load(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Error(text, err)
		}
	}
}
