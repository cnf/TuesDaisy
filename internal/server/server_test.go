package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/archive"
	"tuesdaisy/internal/assistant"
	"tuesdaisy/internal/model"
	"tuesdaisy/internal/store"
)

type fake struct {
	err  error
	seen []model.Message
}

func (f *fake) Reply(_ context.Context, r model.Request) (model.Message, error) {
	f.seen = r.Messages
	return model.Message{Role: "assistant", Content: "answer"}, f.err
}

func setup(t *testing.T, f *fake, chars int) (*Server, http.Handler) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	arch := &archive.Archive{Store: db, Dir: filepath.Join(dir, "backups"), Journal: filepath.Join(dir, "forget.jsonl")}
	asst := &assistant.Assistant{Store: db, Archive: arch, Chat: f, Tidy: &fake{err: errors.New("no cleanup here")}, ContextChars: chars, Now: time.Now}
	t.Cleanup(asst.Wait)
	s := &Server{Store: db, Archive: arch, Assistant: asst}
	h, err := s.Handler()
	if err != nil {
		t.Fatal(err)
	}
	return s, h
}

func do(h http.Handler, method, path, body string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://localhost:8484"+path, strings.NewReader(body))
	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i] == "Host" {
			r.Host = headers[i+1]
		}
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func search(t *testing.T, h http.Handler, q string) []store.Message {
	t.Helper()
	var out struct{ Messages []store.Message }
	if err := json.Unmarshal(do(h, "GET", "/api/search?q="+q, "").Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Messages
}

func TestSendSearchForget(t *testing.T) {
	f := &fake{}
	_, h := setup(t, f, 1000)
	if w := do(h, "POST", "/api/messages", `{"content":"Café in Lisbon"}`); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	last := f.seen[len(f.seen)-1]
	if f.seen[0].Role != "system" || last.Role != "user" || !strings.HasSuffix(last.Content, "] Café in Lisbon") {
		t.Fatalf("sent to model: %+v", f.seen)
	}
	hits := search(t, h, "cafe+lisb")
	if len(hits) != 1 {
		t.Fatalf("search: %+v", hits)
	}
	for _, q := range []string{"%22", "AND", "a+OR+(", "*", "-x", ""} {
		if w := do(h, "GET", "/api/search?q="+q, ""); w.Code != 200 {
			t.Errorf("q=%s: %d %s", q, w.Code, w.Body)
		}
	}
	if w := do(h, "DELETE", "/api/messages/"+hits[0].ID, ""); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if len(search(t, h, "lisbon")) != 0 {
		t.Fatal("still found")
	}
	if w := do(h, "DELETE", "/api/messages/"+hits[0].ID, ""); w.Code != 404 {
		t.Fatal(w.Code)
	}
}

func TestModelFailureKeepsUserMessage(t *testing.T) {
	s, h := setup(t, &fake{err: errors.New("upstream down")}, 1000)
	w := do(h, "POST", "/api/messages", `{"content":"hello"}`)
	if w.Code != 502 || !strings.Contains(w.Body.String(), "upstream down") {
		t.Fatal(w.Code, w.Body)
	}
	if n, _ := s.Store.Count(); n != 1 {
		t.Fatal("messages:", n)
	}
	var list struct {
		Waiting struct{ Unanswered string }
	}
	if err := json.Unmarshal(do(h, "GET", "/api/messages", "").Body.Bytes(), &list); err != nil || list.Waiting.Unanswered == "" {
		t.Fatal(list, err)
	}
	if w := do(h, "POST", "/api/messages/"+list.Waiting.Unanswered+"/retry", ""); w.Code != 502 {
		t.Fatal(w.Code, w.Body)
	}
	if w := do(h, "POST", "/api/messages/other/retry", ""); w.Code != 409 {
		t.Fatal(w.Code, w.Body)
	}
}

func TestWindow(t *testing.T) {
	f := &fake{}
	_, h := setup(t, f, 20)
	for _, text := range []string{"first message", "second message", strings.Repeat("x", 100)} {
		do(h, "POST", "/api/messages", `{"content":"`+text+`"}`)
	}
	// Over budget, the latest message still goes in, alone.
	if len(f.seen) != 2 || !strings.Contains(f.seen[1].Content, "xxx") {
		t.Fatalf("%+v", f.seen)
	}
	do(h, "POST", "/api/messages", `{"content":"hi"}`)
	if len(f.seen) != 2 || f.seen[1].Role != "user" {
		t.Fatalf("window must start with a user turn: %+v", f.seen)
	}
}

func TestCalendarFeedHasOnlyTheSharedCalendar(t *testing.T) {
	s, h := setup(t, &fake{}, 1000)
	event := func(id, calendar, title string) store.Event {
		return store.Event{ID: id, UID: id, Calendar: calendar, Title: title, Start: "2027-06-19", End: "2027-06-19"}
	}
	change := store.Change{AddEvents: []store.Event{event("e1", "own", "private hunch"), event("e2", "shared", "dentist")}}
	if err := s.Store.Apply(change, time.Now()); err != nil {
		t.Fatal(err)
	}
	w := do(h, "GET", "/calendar.ics", "")
	body := w.Body.String()
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/calendar") || !strings.Contains(body, "SUMMARY:dentist") || strings.Contains(body, "hunch") {
		t.Fatal(w.Code, body)
	}
}

func TestRefusals(t *testing.T) {
	_, h := setup(t, &fake{}, 1000)
	body := `{"content":"x"}`
	for name, c := range map[string]struct {
		headers []string
		want    int
	}{
		"cross origin":  {[]string{"Origin", "http://evil.example"}, 403},
		"cross site":    {[]string{"Sec-Fetch-Site", "cross-site"}, 403},
		"rebound host":  {[]string{"Host", "evil.example:8484"}, 403},
		"tailscale ip":  {[]string{"Host", "100.91.100.100:8484", "Origin", "http://100.91.100.100:8484"}, 200},
		"magicdns name": {[]string{"Host", "laptop.tail1234.ts.net:8484"}, 200},
		"short name":    {[]string{"Host", "laptop:8484"}, 200},
	} {
		if got := do(h, "POST", "/api/messages", body, c.headers...).Code; got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
	if w := do(h, "POST", "/api/messages", `{"content":"  "}`); w.Code != 400 {
		t.Error("empty:", w.Code)
	}
}

func TestLocalOnly(t *testing.T) {
	_, h := setup(t, &fake{}, 1000)
	h = LocalOnly(h)
	for name, c := range map[string]struct {
		headers []string
		want    int
	}{
		"direct":              {nil, 200},
		"local proxy":         {[]string{"X-Forwarded-For", "127.0.0.1"}, 200},
		"tailscale serve":     {[]string{"Host", "laptop.tail1234.ts.net", "X-Forwarded-For", "100.64.0.7"}, 403},
		"its name only":       {[]string{"Host", "Laptop.Tail1234.TS.net."}, 403},
		"another machine":     {[]string{"X-Forwarded-For", "100.64.0.7"}, 403},
		"posing as local":     {[]string{"X-Forwarded-For", "127.0.0.1, 100.64.0.7"}, 403},
		"unreadable forwards": {[]string{"X-Forwarded-For", "unknown"}, 403},
	} {
		if got := do(h, "GET", "/api/messages", "", c.headers...).Code; got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

func TestCards(t *testing.T) {
	s, h := setup(t, &fake{}, 1000)
	if got := strings.TrimSpace(do(h, "GET", "/api/cards", "").Body.String()); got != `{"cards":[]}` {
		t.Fatal(got)
	}
	now := time.Now()
	if _, err := s.Store.PutTrigger(store.Trigger{ID: "t1", Kind: "remind", Text: "laundry", At: now.Add(time.Hour), Created: now, Status: store.Pending}); err != nil {
		t.Fatal(err)
	}
	if got := do(h, "GET", "/api/cards", "").Body.String(); !strings.Contains(got, `"title":"laundry"`) || strings.Contains(got, `"end"`) {
		t.Fatal(got)
	}
	for _, want := range []int{200, 404} {
		if w := do(h, "DELETE", "/api/cards/t1", ""); w.Code != want {
			t.Fatal(w.Code, w.Body)
		}
	}
}

func TestRepeatsInFeedAndTimers(t *testing.T) {
	s, h := setup(t, &fake{}, 1000)
	start := time.Now().Add(time.Hour).Truncate(time.Second)
	for _, calendar := range []string{"shared", "own"} {
		if _, err := s.Store.PutEvent(store.Event{ID: "e" + calendar, UID: "e" + calendar, Calendar: calendar, Title: calendar + " thing",
			Start: start.Format(time.RFC3339), End: start.Format(time.RFC3339), Repeat: "FREQ=DAILY;COUNT=3", Remind: true, Created: start}); err != nil {
			t.Fatal(err)
		}
	}
	feed := do(h, "GET", "/calendar.ics", "").Body.String()
	if strings.Count(feed, "SUMMARY:shared thing") != 3 || strings.Contains(feed, "own thing") {
		t.Fatal(feed)
	}
	var out struct{ Reminders []assistant.Reminder }
	if err := json.Unmarshal(do(h, "GET", "/api/timers", "").Body.Bytes(), &out); err != nil || len(out.Reminders) != 2 || !out.Reminders[0].At.Equal(start) {
		t.Fatal(out, err)
	}
}

func TestDecide(t *testing.T) {
	s, h := setup(t, &fake{}, 1000)
	now := time.Now()
	for _, id := range []string{"p1", "p2"} {
		change := `{"Add":[{"id":"n` + id + `","kind":"fact","text":"fact ` + id + `"}]}`
		if _, err := s.Store.PutProposal(store.Proposal{ID: id, Created: now, Expires: now.Add(time.Hour), Text: "Remember: fact " + id, Change: change, Status: store.Pending}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		method, path string
		headers      []string
		want         int
	}{
		{"GET", "p1/approve", nil, 404},
		{"POST", "p1/approve", []string{"Sec-Fetch-Site", "cross-site"}, 403},
		{"POST", "p1/approve", nil, 200},
		{"POST", "p1/approve", nil, 409},
		{"POST", "p2/reject", nil, 200},
		{"POST", "p3/approve", nil, 404},
	} {
		if w := do(h, c.method, "/api/proposals/"+c.path, "", c.headers...); w.Code != c.want {
			t.Fatal(c, w.Code, w.Body)
		}
	}
	notes, err := s.Store.Notes()
	if err != nil || len(notes) != 1 || notes[0].Text != "fact p1" {
		t.Fatal(notes, err)
	}
	if got := do(h, "GET", "/api/messages", "").Body.String(); !strings.Contains(got, `"status":"rejected"`) || strings.Contains(got, `"change"`) {
		t.Fatal(got)
	}
}
