package people

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)

func TestList(t *testing.T) {
	path := filepath.Join(t.TempDir(), "people.json")
	l, err := Open(path)
	if err != nil || len(l.All()) != 0 {
		t.Fatal(l, err)
	}
	anna, err := l.Add(" Anna@Example.org ", " Anna  B ", now)
	if err != nil || anna.Login != "anna@example.org" || anna.Name != "Anna B" || !validID.MatchString(anna.ID) {
		t.Fatal(anna, err)
	}
	for _, bad := range [][2]string{{"anna@example.org", "Again"}, {"anna", "x"}, {"a b@example.org", "x"}, {"b@example.org", " "}, {"b@example.org", strings.Repeat("x", 41)}} {
		if _, err := l.Add(bad[0], bad[1], now); !errors.Is(err, ErrInput) {
			t.Error(bad, err)
		}
	}
	if err := l.Drop(anna.ID); !errors.Is(err, ErrNone) {
		t.Fatal("dropped someone who is let in:", err)
	}
	if l, err = Open(path); err != nil {
		t.Fatal(err)
	}
	if got, ok := l.Find("ANNA@example.org"); !ok || got != anna {
		t.Fatal(got, ok)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal(info.Mode(), err)
	}
	if err := l.Remove(anna.ID, now); err != nil {
		t.Fatal(err)
	}
	if _, ok := l.Find(anna.Login); ok || len(l.All()) != 1 {
		t.Fatal("still let in, or not kept")
	}
	if err := l.Remove(anna.ID, now); !errors.Is(err, ErrNone) {
		t.Fatal(err)
	}
	// The same folder, so that their things are still there.
	if back, err := l.Add(anna.Login, "Anna", now); err != nil || back.ID != anna.ID {
		t.Fatal(back, err)
	}
	if err := errors.Join(l.Remove(anna.ID, now), l.Drop(anna.ID)); err != nil || len(l.All()) != 0 {
		t.Fatal(err)
	}
	if fresh, err := l.Add(anna.Login, "Anna", now); err != nil || fresh.ID == anna.ID {
		t.Fatal(fresh, err)
	}
}

func TestOpenRefuses(t *testing.T) {
	const ok = `{"id":"h0123456789ab","login":"a@x.test","name":"A"}`
	for name, text := range map[string]string{
		"nonsense":        "x",
		"another folder":  `[{"id":"../../etc","login":"a@x.test"}]`,
		"no login":        `[{"id":"h0123456789ab"}]`,
		"upper case":      `[{"id":"h0123456789ab","login":"A@x.test"}]`,
		"one login twice": `[` + ok + `,{"id":"hba9876543210","login":"a@x.test"}]`,
		"one ID twice":    `[` + ok + `,{"id":"h0123456789ab","login":"b@x.test"}]`,
	} {
		path := filepath.Join(t.TempDir(), "people.json")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(path); err == nil {
			t.Error("accepted:", name)
		}
	}
}
