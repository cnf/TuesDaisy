package connect

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/assistant"
	"tuesdaisy/internal/config"
	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/mail/mailtest"
	"tuesdaisy/internal/secrets"
	"tuesdaisy/internal/store"
	"tuesdaisy/internal/vault"
)

const appWord = "a long enough word"

func setup(t *testing.T) (*Manager, Mail) {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	_, box := mailtest.New(t, "personal")
	own := secrets.New()
	m := &Manager{File: &vault.File{Path: filepath.Join(t.TempDir(), "c.age"), Key: filepath.Join(t.TempDir(), "c.key")},
		Assistant: &assistant.Assistant{Store: db, Now: time.Now, Secrets: own}, Secrets: own, TLS: box.TLS}
	m.Open()
	return m, Mail{Settings{Name: "personal", Server: box.Server, User: box.User}, box.Password}
}

func (m *Manager) names() (out []string) {
	for _, box := range m.Assistant.Connected().Mail {
		out = append(out, box.Name)
	}
	return out
}

func again(m *Manager) *Manager {
	n := &Manager{File: &vault.File{Path: m.File.Path, Key: m.File.Key}, Assistant: &assistant.Assistant{Store: m.Assistant.Store, Now: time.Now},
		Secrets: secrets.New(), TLS: m.TLS, Old: m.Old, Base: m.Base, Variables: m.Variables}
	n.Open()
	return n
}

func TestAddChangeRemove(t *testing.T) {
	m, in := setup(t)
	found, err := m.Folders(t.Context(), in)
	if err != nil || !slices.Contains(found, "Receipts") || !slices.Contains(found, "Trash") {
		t.Fatal(found, err)
	}
	if err := m.Add(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	if got := m.names(); len(got) != 1 {
		t.Fatal(got)
	}
	all, problem := m.List()
	if problem != nil || len(all) != 1 || all[0].Check != "asked" || all[0].Access != "read" || !slices.Equal(all[0].Folders, []string{"INBOX"}) {
		t.Fatal(all, problem)
	}
	if err := m.Add(t.Context(), in); !errors.Is(err, ErrThere) {
		t.Fatal(err)
	}
	before := m.Assistant.Connected().Mail[0]
	in.Password, in.Folders, in.Access = "", []string{"INBOX", "Receipts"}, "write"
	if err := m.Change(t.Context(), in); err != nil {
		t.Fatal("the kept password was not used:", err)
	}
	if box := m.Assistant.Connected().Mail[0]; box == before || !box.Sorts || box.Password == "" {
		t.Fatal(box)
	}
	n := again(m)
	if got := n.names(); len(got) != 1 {
		t.Fatal("gone after a restart:", got)
	}
	if err := n.Remove("personal"); err != nil || len(n.names()) != 0 {
		t.Fatal(err)
	}
	if err := n.Remove("personal"); !errors.Is(err, ErrNone) {
		t.Fatal(err)
	}
	if got := again(n).names(); len(got) != 0 {
		t.Fatal("back after a restart:", got)
	}
}

// A kept password must never go to a server or for a user it was not meant for.
func TestPasswordStaysWithItsServer(t *testing.T) {
	m, in := setup(t)
	if err := m.Add(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	in.Password = ""
	for _, change := range []func(*Mail){
		func(o *Mail) { o.Server = "127.0.0.1:1" },
		func(o *Mail) { o.User = "else@mail.test" },
	} {
		other := in
		change(&other)
		if err := m.Change(t.Context(), other); !errors.Is(err, ErrInput) || !strings.Contains(err.Error(), "password") {
			t.Error(err)
		}
		if _, err := m.Folders(t.Context(), other); !errors.Is(err, ErrInput) {
			t.Error(err)
		}
	}
	if _, err := m.Folders(t.Context(), in); err != nil {
		t.Error(err)
	}
}

func TestNothingIsKeptThatDoesNotWork(t *testing.T) {
	m, in := setup(t)
	for want, change := range map[string]func(*Mail){
		"refused":       func(o *Mail) { o.Password = appWord },
		"no folder":     func(o *Mail) { o.Folders = []string{"Nope"} },
		"small letters": func(o *Mail) { o.Name = "My Mail" },
		"could not be":  func(o *Mail) { o.Server = "127.0.0.1:1" },
		"password":      func(o *Mail) { o.Password = "" },
	} {
		other := in
		change(&other)
		err := m.Add(t.Context(), other)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), appWord) {
			t.Errorf("%s: %v", want, err)
		}
	}
	if _, err := os.Stat(m.File.Path); err == nil || len(m.names()) != 0 {
		t.Fatal("something was kept")
	}
	if got := m.Secrets.Censor("it is " + appWord); strings.Contains(got, appWord) {
		t.Fatal("the scanner does not know a password that was tried")
	}
}

func TestMove(t *testing.T) {
	m, in := setup(t)
	old := config.Mail{Name: "personal", Server: in.Server, User: in.User, Password: in.Password, PasswordEnv: "POST", Folders: []string{"INBOX"}, Check: "new", Access: "read"}
	box := Account(old)
	box.TLS = m.TLS
	m.Old, m.Base, m.Variables = []config.Mail{old}, assistant.Connections{Mail: []*mail.Account{box}}, []string{"POST"}
	m.Open()
	if all, _ := m.List(); len(all) != 1 || !all[0].Old || len(m.names()) != 1 {
		t.Fatal(all, m.names())
	}
	if err := m.Add(t.Context(), in); !errors.Is(err, ErrThere) {
		t.Fatal(err)
	}
	left, err := m.Move(t.Context(), "personal")
	if err != nil || !strings.Contains(left, "[mail.personal]") || !strings.Contains(left, "POST") {
		t.Fatal(left, err)
	}
	if all, _ := m.List(); len(all) != 1 || all[0].Old || all[0].Left != left || all[0].Check != "new" || len(m.names()) != 1 {
		t.Fatal(all, m.names())
	}
	// It would come back from the file.
	if err := m.Remove("personal"); !errors.Is(err, ErrThere) {
		t.Fatal(err)
	}
	m.Variables = []string{"POST", "POST"}
	if all, _ := m.List(); strings.Contains(all[0].Left, "POST") {
		t.Fatal("the variable is used elsewhere too:", all[0].Left)
	}
	m.Old, m.Base = nil, assistant.Connections{}
	n := again(m)
	if all, _ := n.List(); len(all) != 1 || all[0].Left != "" || len(n.names()) != 1 {
		t.Fatal(all)
	}
}

func TestLockedFile(t *testing.T) {
	m, in := setup(t)
	if err := m.Add(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(m.File.Key); err != nil {
		t.Fatal(err)
	}
	n := again(m)
	if _, problem := n.List(); !errors.Is(problem, ErrLocked) || len(n.names()) != 0 {
		t.Fatal(problem)
	}
	if err := n.Add(t.Context(), in); !errors.Is(err, ErrLocked) {
		t.Fatal(err)
	}
	if err := n.StartOver(); err != nil {
		t.Fatal(err)
	}
	if err := n.Add(t.Context(), in); err != nil || len(again(n).names()) != 1 {
		t.Fatal(err)
	}
	if err := n.StartOver(); !errors.Is(err, ErrInput) {
		t.Fatal("a good file was set aside:", err)
	}
}
