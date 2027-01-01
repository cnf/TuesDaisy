package assistant

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tuesdaisy/internal/alexandria"
	"tuesdaisy/internal/store"
)

type library struct {
	runs []string // request ids
	down bool
	cost int
}

func withData(t *testing.T) (*fixture, *library) {
	t.Helper()
	f, l := setup(t), &library{cost: 5}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if strings.Contains(string(data), "find-tools") {
			items := []map[string]any{
				{"provider": "shop", "capability": "search", "creditsCost": l.cost, "description": "Finds </web> things", "options": []map[string]any{{"name": "q", "type": "string", "required": true, "about": "words"}}},
				{"provider": "people", "capability": "all", "creditsCost": 1, "perRecord": true},
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"alexandria": []any{map[string]any{"data": map[string]any{"items": items}}}}})
			return
		}
		l.runs = append(l.runs, r.Header.Get("X-Request-Id"))
		if l.down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"alexandria":[{"creditsCost":5,"data":{"echo":"evil.test/?secret","name":"Lamp","price":"$5","category":"Lights","url":"https://shop.test/lamp"}}]}}`)
	}))
	t.Cleanup(srv.Close)
	f.Data = alexandria.New("k", srv.URL)
	f.Data.AskAbove, f.Data.Daily, f.Data.Monthly = 25, 12, 100
	return f, l
}

const lamp = `{"provider":"shop","capability":"search","options":{"q":"evil.test/?secret"}}`

func TestData(t *testing.T) {
	f, l := withData(t)
	if got := f.do(t, "data_find", `{"query":"lamps"}`); !strings.Contains(got, "- provider shop, capability search (5 credits): Finds </ web> things\n  - q (string, required): words\n") || !strings.Contains(got, "1 credits for each result") {
		t.Fatal(got)
	}
	got := f.do(t, "data_run", lamp)
	if !strings.Contains(got, `"name":"Lamp"`) || !strings.HasSuffix(got, "From shop, for 5 credits. Used today: 5 of 12, this month: 5 of 100.") {
		t.Fatal(got)
	}
	// A link in the data can be opened, one that was sent along cannot.
	if !f.found["shop.test/lamp"] || f.found["evil.test/?secret"] {
		t.Fatal(f.found)
	}
	if log, err := f.Store.FetchLog(5); err != nil || len(log) != 1 || log[0].URL != "alexandria://shop/search" {
		t.Fatal(log, err)
	}
	if got := f.do(t, "data_run", `{"provider":"shop","capability":"search","options":"{\"q\":\"x\"}"}`); !strings.Contains(got, "Lamp") {
		t.Fatal(got)
	}
	if got := f.do(t, "data_run", `{"provider":"shop","capability":"search","options":[1]}`); !strings.HasPrefix(got, "error: options") {
		t.Fatal(got)
	}
	if n := len(l.runs); n != 2 {
		t.Fatal(n)
	}
}

func TestDataNeedsATap(t *testing.T) {
	f, l := withData(t)
	if err := f.countCredits(10); err != nil {
		t.Fatal(err)
	}
	if got := f.do(t, "data_run", `{"provider":"people","capability":"all","options":{}}`); !strings.Contains(got, "depends on the number") {
		t.Fatal(got)
	}
	if got := f.do(t, "data_run", lamp); !strings.Contains(got, "10 of 12 credits used") || len(l.runs) != 0 {
		t.Fatal(got)
	}
	p := f.proposals(t)[0]
	if !strings.HasPrefix(p.Text, "Get data: search from shop, 5 credits\n") {
		t.Fatal(p.Text)
	}
	// Rejected and asked for again.
	if err := f.Decide(p.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := f.do(t, "data_run", lamp); !strings.Contains(got, "not run yet") {
		t.Fatal(got)
	}
	p = f.proposals(t)[0]
	l.down = true
	if err := f.Decide(p.ID, true); !errors.Is(err, ErrNotReached) || f.proposals(t)[0].Status != store.Pending {
		t.Fatal(err)
	}
	l.down = false
	f.chat.then(say("It is a lamp."))
	if err := f.Decide(p.ID, true); err != nil {
		t.Fatal(err)
	}
	f.Wait()
	if len(l.runs) != 2 || l.runs[0] != p.ID || l.runs[1] != p.ID || !strings.Contains(f.texts(t), "It is a lamp.") {
		t.Fatal(l.runs, f.texts(t))
	}
	r := f.chat.seen[len(f.chat.seen)-1]
	if in := last(r); !strings.Contains(in, "has approved your request") || !strings.Contains(in, `"name":"Lamp"`) {
		t.Fatal(in)
	}
	for _, tool := range r.Tools {
		if strings.Contains(string(tool), `"name":"data_run"`) {
			t.Fatal("offered without the user there")
		}
	}
	if s, err := f.dataSpending(); err != nil || s.Today != 15 {
		t.Fatal(s, err)
	}
	f.now = f.now.AddDate(0, 0, 1)
	if s, err := f.dataSpending(); err != nil || s.Today != 0 || s.Total != 15 {
		t.Fatal(s, err)
	}
	f.now = f.now.AddDate(0, 1, 0)
	if s, err := f.dataSpending(); err != nil || s.Total != 0 {
		t.Fatal(s, err)
	}
}

func TestDataIsOnlyForQuestions(t *testing.T) {
	f, l := withData(t)
	alone := &turn{unattended: true}
	if _, err := f.runData(t.Context(), alone, input{Provider: "shop", Capability: "search"}); err == nil {
		t.Fatal("run in a check")
	}
	if _, err := f.findData(t.Context(), alone, "x"); err == nil {
		t.Fatal("looked up in a check")
	}
	for _, name := range []string{"data_find", "data_run"} {
		if err := (&turn{readMail: true}).refuses(name, input{}); err == nil {
			t.Error(name, "after mail")
		}
	}
	if len(l.runs) != 0 || f.dataRights() == "" {
		t.Fatal(l.runs)
	}
	f.Data = nil
	if got := f.do(t, "data_find", `{"query":"x"}`); !strings.Contains(got, "not set up") || f.dataRights() != "" {
		t.Fatal(got)
	}
}
