package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/assistant"
	"tuesdaisy/internal/people"
	"tuesdaisy/internal/tailnet"
)

func testHousehold(t *testing.T) (*household, func(login string) http.Handler) {
	t.Helper()
	model := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(model.Close)
	for name, value := range map[string]string{
		"TUESDAISY_MODEL_URL": model.URL + "/v1", "TUESDAISY_MODEL": "m", "TUESDAISY_CONFIG": "", "TUESDAISY_TRAINS": "",
		"TUESDAISY_KEY_FILE":           filepath.Join(t.TempDir(), "connections.key"),
		"TUESDAISY_HOME_ASSISTANT_URL": "", "TUESDAISY_HOME_ASSISTANT_TOKEN": "", "TUESDAISY_HOME_ASSISTANT_SLEEP": "", "TUESDAISY_HOME_ASSISTANT_PERSON": "",
	} {
		t.Setenv(name, value)
	}
	dir := t.TempDir()
	at := folders{dir, filepath.Join(dir, "backups")}
	db, arch, err := openData(at.dir, at.backups)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	asst, own, err := assemble(db, arch, "", dir)
	if err != nil {
		t.Fatal(err)
	}
	list, err := people.Open(filepath.Join(dir, "people.json"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	sharedDB, sharedArch, err := openData(at.shared())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sharedDB.Close() })
	asst.Shared = &assistant.Shared{Store: sharedDB, Archive: sharedArch, Company: company(list)}
	asst.Me = func() string { return ownerName(db) }
	h := newHousehold(ctx, at, list, &assistant.Purse{Store: db, Now: asst.Now}, asst.Shared)
	t.Cleanup(func() { stop(); h.wait() })
	own.Household = h
	owner, err := own.Handler()
	if err != nil {
		t.Fatal(err)
	}
	pick := h.pick(owner)
	return h, func(login string) http.Handler {
		return pick(tailnet.Caller{Login: login, Name: "Frank R", Owner: login == "me@x.test"})
	}
}

func ask(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body)))
	return w
}

// eventually waits for an assistant that is closing.
func eventually(t *testing.T, try func() error) {
	t.Helper()
	var err error
	for range 200 {
		if err = try(); err == nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal(err)
}

func TestHouseholdKeepsPeopleApart(t *testing.T) {
	h, as := testHousehold(t)
	if as("anna@x.test") != nil {
		t.Fatal("a stranger is let in")
	}
	if w := ask(as("me@x.test"), "POST", "/api/people", `{"login":"Anna@x.test","name":"Anna"}`); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body)
	}
	if err := h.Add("ben@x.test", "Ben"); err != nil {
		t.Fatal(err)
	}
	all := []string{"me@x.test", "anna@x.test", "ben@x.test"}
	for _, login := range all {
		if w := ask(as(login), "POST", "/api/todos", `{"text":"secret of `+login+`"}`); w.Code != http.StatusOK {
			t.Fatal(login, w.Code, w.Body)
		}
	}
	for _, login := range all {
		got := ask(as(login), "GET", "/api/todos", "").Body.String()
		for _, other := range all {
			if strings.Contains(got, "secret of "+other) != (other == login) {
				t.Errorf("%s sees of %s: %s", login, other, got)
			}
		}
	}
	for _, r := range [][2]string{{"GET", "/api/people"}, {"POST", "/api/people"}, {"DELETE", "/api/people/x"}, {"DELETE", "/api/people/x/data"}} {
		if w := ask(as("anna@x.test"), r[0], r[1], `{"login":"c@x.test","name":"C"}`); w.Code != http.StatusForbidden {
			t.Error(r, w.Code)
		}
	}
	if got := ask(as("anna@x.test"), "GET", "/api/me", "").Body.String(); !strings.Contains(got, "false") {
		t.Error(got)
	}
}

func TestHouseholdRemoveAndErase(t *testing.T) {
	h, as := testHousehold(t)
	if err := h.Add("anna@x.test", "Anna"); err != nil {
		t.Fatal(err)
	}
	id := h.People()[0].ID
	dir, _ := h.at.of(id)
	if w := ask(as("anna@x.test"), "POST", "/api/todos", `{"text":"milk"}`); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body)
	}
	if err := h.Erase(id); !errors.Is(err, people.ErrNone) {
		t.Fatal("erased someone who is let in:", err)
	}
	old := as("anna@x.test")
	if err := h.Remove(id); err != nil {
		t.Fatal(err)
	}
	if as("anna@x.test") != nil {
		t.Fatal("still let in")
	}
	eventually(t, func() error { return h.Add("anna@x.test", "Anna") })
	if w := ask(old, "GET", "/api/todos", ""); w.Code != http.StatusServiceUnavailable {
		t.Fatal("the closed one still answers:", w.Code)
	}
	if got := ask(as("anna@x.test"), "GET", "/api/todos", "").Body.String(); !strings.Contains(got, "milk") {
		t.Fatal("her things are not back:", got)
	}
	if err := h.Remove(id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "data.db")); err != nil {
		t.Fatal("removing took her data:", err)
	}
	eventually(t, func() error { return h.Erase(id) })
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) || len(h.People()) != 0 {
		t.Fatal("not erased:", err)
	}
}

func TestHouseholdSharesLists(t *testing.T) {
	h, as := testHousehold(t)
	me := as("me@x.test")
	if w := ask(me, "POST", "/api/lists", `{"name":"Groceries"}`); w.Code != http.StatusBadRequest {
		t.Fatal("shared with nobody:", w.Code)
	}
	if err := h.Add("anna@x.test", "Anna"); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{"text":"milk","list":"Groceries"}`, `{"text":"gift","list":"mine"}`} {
		if w := ask(me, "POST", "/api/todos", body); w.Code != http.StatusOK {
			t.Fatal(w.Code, w.Body)
		}
	}
	if w := ask(me, "POST", "/api/lists", `{"name":"Groceries"}`); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body)
	}
	got := ask(as("anna@x.test"), "GET", "/api/todos", "").Body.String()
	if !strings.Contains(got, "milk") || !strings.Contains(got, `"by":"Frank"`) || strings.Contains(got, "gift") {
		t.Fatal(got)
	}
	if w := ask(me, "DELETE", "/api/lists/Groceries", ""); w.Code != http.StatusBadRequest {
		t.Fatal("dropped with something on it:", w.Code)
	}
	// It stays with the household when she goes.
	id := h.People()[0].ID
	if err := h.Remove(id); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() error { return h.Erase(id) })
	if got := ask(me, "GET", "/api/todos", "").Body.String(); !strings.Contains(got, "milk") {
		t.Fatal(got)
	}
}
