package vault

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setup(t *testing.T) *File {
	t.Helper()
	data := t.TempDir()
	return &File{Path: filepath.Join(data, "x.age"), Key: filepath.Join(t.TempDir(), "sub", "x.key")}
}

func save(t *testing.T, f *File, text string) {
	t.Helper()
	if err := f.Save([]byte(text)); err != nil {
		t.Fatal(err)
	}
}

func TestSaveAndLoad(t *testing.T) {
	f := setup(t)
	if err := f.Save(nil); !errors.Is(err, ErrLocked) {
		t.Fatal("saved before it was loaded:", err)
	}
	if got, err := f.Load(); got != nil || err != nil {
		t.Fatal(got, err)
	}
	if _, err := os.Stat(f.Key); err == nil {
		t.Fatal("a key was made for nothing")
	}
	save(t, f, "one")
	save(t, f, "the plain text")
	sealed, err := os.ReadFile(f.Path)
	if err != nil || bytes.Contains(sealed, []byte("plain")) {
		t.Fatal("not encrypted", err)
	}
	for _, path := range []string{f.Path, f.Key} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatal(path, info, err)
		}
	}
	again := &File{Path: f.Path, Key: f.Key}
	if got, err := again.Load(); string(got) != "the plain text" || err != nil {
		t.Fatal(string(got), err)
	}
	save(t, again, "more")
	if left, err := os.ReadDir(filepath.Dir(f.Path)); err != nil || len(left) != 1 {
		t.Fatal(left, err)
	}
}

func TestLocked(t *testing.T) {
	f := setup(t)
	if _, err := f.Load(); err != nil {
		t.Fatal(err)
	}
	save(t, f, "one")
	key, err := os.ReadFile(f.Key)
	if err != nil {
		t.Fatal(err)
	}
	other := setup(t)
	if _, err := other.Load(); err != nil {
		t.Fatal(err)
	}
	save(t, other, "two")
	wrong, err := os.ReadFile(other.Key)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(f.Path)
	if err != nil {
		t.Fatal(err)
	}
	for name, put := range map[string]func() error{
		"missing": func() error { return os.Remove(f.Key) },
		"wrong":   func() error { return os.WriteFile(f.Key, wrong, 0o600) },
		"no key":  func() error { return os.WriteFile(f.Key, []byte("hush"), 0o600) },
	} {
		if err := put(); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Load(); !errors.Is(err, ErrLocked) || strings.Contains(err.Error(), "hush") {
			t.Fatal(name, err)
		}
		if err := f.Save([]byte("x")); !errors.Is(err, ErrLocked) {
			t.Fatal(name, err)
		}
		if now, err := os.ReadFile(f.Path); err != nil || !bytes.Equal(now, before) {
			t.Fatal(name, "it was changed", err)
		}
		if err := os.WriteFile(f.Key, key, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(f.Key, wrong, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Load(); err == nil {
		t.Fatal("opened")
	}
	if err := f.SetAside(time.Now()); err != nil {
		t.Fatal(err)
	}
	save(t, f, "anew")
	if got, err := f.Load(); string(got) != "anew" || err != nil {
		t.Fatal(string(got), err)
	}
	if kept, err := filepath.Glob(f.Path + ".old-*"); err != nil || len(kept) != 1 {
		t.Fatal(kept, err)
	}
	if now, err := os.ReadFile(f.Key); err != nil || !bytes.Equal(now, wrong) {
		t.Fatal("the key was replaced", err)
	}
}

func TestDamaged(t *testing.T) {
	f := setup(t)
	if _, err := f.Load(); err != nil {
		t.Fatal(err)
	}
	save(t, f, "one")
	data, err := os.ReadFile(f.Path)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-1] ^= 1
	if err := os.WriteFile(f.Path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Load(); !errors.Is(err, ErrLocked) {
		t.Fatal(err)
	}
}

func TestPlaceOfTheKey(t *testing.T) {
	f := setup(t)
	data := filepath.Dir(f.Path)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(data, link); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"", filepath.Join(data, "x.key"), filepath.Join(data, "a", "b", "x.key"), filepath.Join(link, "a", "x.key")} {
		f.Key = key
		if _, err := f.Load(); err == nil || !strings.Contains(err.Error(), "TUESDAISY_KEY_FILE") || errors.Is(err, ErrLocked) {
			t.Error(key, err)
		}
		if err := f.Save(nil); err == nil {
			t.Error("saved with", key)
		}
	}
	f.Key = data + "-key/x.key"
	if _, err := f.Load(); err != nil {
		t.Error(err)
	}
}
