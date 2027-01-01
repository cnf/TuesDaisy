// Package googletest is a stand-in for Google Calendar, for tests only.
package googletest

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"tuesdaisy/internal/google"
)

// Event is an event in the API's own form.
type Event = map[string]any

// Fake is one calendar.
type Fake struct {
	Key string // of its service account
	// ReadOnly expects to be asked for no more than reading.
	ReadOnly bool
	URL      string

	t      *testing.T
	key    *rsa.PrivateKey
	mu     sync.Mutex
	events map[string]Event
	n      int
	fail   int
	lose   bool
	writes int
}

// New starts one, and a client for it.
func New(t *testing.T) (*Fake, *google.Client) {
	t.Helper()
	return Named(t, google.Name)
}

// Named does the same for a calendar with a name.
func Named(t *testing.T, name string) (*Fake, *google.Client) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	f := &Fake{t: t, key: key, events: map[string]Event{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	f.URL = srv.URL
	file, err := json.Marshal(map[string]string{"type": "service_account", "client_email": "daisy@robot.test", "private_key_id": "k1",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), "token_uri": srv.URL + "/token"})
	if err != nil {
		t.Fatal(err)
	}
	f.Key = string(file)
	c, err := google.New(name, f.Key, "me@mail.test")
	if err != nil {
		t.Fatal(err)
	}
	c.API = srv.URL
	return f, c
}

// Put adds or replaces an event, as its owner would.
func (f *Fake) Put(id string, e Event) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.put(id, e)
}

func (f *Fake) put(id string, e Event) {
	f.n++
	e["id"], e["etag"] = id, fmt.Sprintf(`"%d"`, f.n)
	if e["iCalUID"] == nil {
		e["iCalUID"] = id + "@google.com"
	}
	if e["status"] == nil {
		e["status"] = "confirmed"
	}
	f.events[id] = e
}

// Get returns an event, or nil.
func (f *Fake) Get(id string) Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.events[id])
}

// IDs lists the events.
func (f *Fake) IDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Sorted(maps.Keys(f.events))
}

// Fail makes calls answer with a status, 0 for none.
func (f *Fake) Fail(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = status
}

// LoseAnswer carries out the next write but answers with an error.
func (f *Fake) LoseAnswer() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lose = true
}

// Writes counts the writes that were carried out.
func (f *Fake) Writes() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.writes
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/token" {
		f.token(w, r)
		return
	}
	id, ok := strings.CutPrefix(r.URL.Path, "/calendars/me@mail.test/events")
	id = strings.TrimPrefix(id, "/")
	switch {
	case r.Header.Get("Authorization") != "Bearer access":
		w.WriteHeader(http.StatusUnauthorized)
	case f.fail != 0:
		w.WriteHeader(f.fail)
	case !ok:
		w.WriteHeader(http.StatusNotFound)
	case r.Method == http.MethodGet && id == "":
		f.list(w, r)
	case r.Method == http.MethodGet:
		if f.events[id] == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		f.answer(w, f.events[id])
	default:
		f.write(w, r, id)
	}
}

// list gives one event per page.
func (f *Fake) list(w http.ResponseWriter, r *http.Request) {
	ids := slices.Sorted(maps.Keys(f.events))
	i := 0
	if token := r.URL.Query().Get("pageToken"); token != "" {
		i = slices.Index(ids, token)
	}
	page := map[string]any{"items": []Event{}}
	if i < len(ids) {
		page["items"] = []Event{f.events[ids[i]]}
	}
	if i+1 < len(ids) {
		page["nextPageToken"] = ids[i+1]
	}
	f.answer(w, page)
}

func (f *Fake) write(w http.ResponseWriter, r *http.Request, id string) {
	if r.URL.Query().Get("sendUpdates") != "none" {
		f.t.Error("guests would be told")
	}
	body := Event{}
	if r.Method != http.MethodDelete {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			f.t.Error(err)
		}
	}
	if r.Method == http.MethodPost {
		id, _ = body["id"].(string)
		if f.events[id] != nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
		f.put(id, body)
	} else {
		old := f.events[id]
		if old == nil {
			w.WriteHeader(http.StatusGone)
			return
		}
		if r.Header.Get("If-Match") != old["etag"] {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		delete(f.events, id)
		if r.Method == http.MethodPatch {
			merged := maps.Clone(old)
			maps.Copy(merged, body)
			f.put(id, merged)
		}
	}
	f.writes++
	if f.lose {
		f.lose = false
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	f.answer(w, body)
}

func (f *Fake) answer(w http.ResponseWriter, body any) {
	if err := json.NewEncoder(w).Encode(body); err != nil {
		f.t.Error(err)
	}
}

func (f *Fake) token(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(r.FormValue("assertion"), ".")
	if len(parts) != 3 {
		f.t.Error("bad assertion")
		return
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		f.t.Error(err)
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&f.key.PublicKey, crypto.SHA256, sum[:], signature); err != nil {
		f.t.Error(err)
	}
	scope := `/auth/calendar.events"`
	if f.ReadOnly {
		scope = `/auth/calendar.events.readonly"`
	}
	claims, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !strings.Contains(string(claims), `"iss":"daisy@robot.test"`) || !strings.Contains(string(claims), scope) {
		f.t.Error(string(claims), err)
	}
	f.answer(w, map[string]any{"access_token": "access", "expires_in": 3600})
}
