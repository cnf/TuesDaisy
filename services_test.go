package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"tuesdaisy/internal/archive"
	"tuesdaisy/internal/server"
	"tuesdaisy/internal/store"
)

func TestServicesShowNoSecrets(t *testing.T) {
	outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, "hush")
	}))
	defer outside.Close()
	host := strings.TrimPrefix(outside.URL, "http://")
	for name, value := range map[string]string{
		"TUESDAISY_MODEL_URL": "http://me:hush@" + host + "/hush/v1", "TUESDAISY_MODEL": "m", "TUESDAISY_API_KEY": "hush",
		"TUESDAISY_CALENDAR_URL": "TripIt=" + outside.URL + "/hush.ics," + outside.URL + "/hush2.ics", "TUESDAISY_FIRECRAWL_URL": outside.URL + "/?key=hush",
		"TUESDAISY_BRAVE_API_KEY": "hush", "TUESDAISY_FLIGHTBYTE_KEY": "hush", "TUESDAISY_HOME_ASSISTANT_URL": outside.URL + "/hush",
		"TUESDAISY_HOME_ASSISTANT_TOKEN": "hush", "TUESDAISY_HOME_ASSISTANT_SLEEP": "a.b=hush", "TUESDAISY_GOOGLE_KEY": "", "TUESDAISY_GOOGLE_CALENDAR": "",
	} {
		t.Setenv(name, value)
	}
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	arch := &archive.Archive{Store: db, Dir: dir, Journal: filepath.Join(dir, "forget.jsonl")}
	asst, _, err := newAssistant(db, arch)
	if err != nil {
		t.Fatal(err)
	}
	if err := asst.Calendars.Refresh(t.Context(), asst.Now()); err == nil {
		t.Fatal("the calendars were read")
	}
	if _, err := asst.Home.Read(t.Context()); err == nil {
		t.Fatal("home was read")
	}
	_, _ = asst.Web.Fetch(t.Context(), "https://x.test")
	h, err := (&server.Server{Store: db, Archive: arch, Assistant: asst, Services: services(asst)}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://localhost/api/services", nil))
	if strings.Contains(w.Body.String(), "hush") {
		t.Fatal(w.Body)
	}
	var got struct {
		Services []struct {
			ID, Problem, Allowance, Detail, Dashboard string
			On                                        bool
			Month                                     int
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, s := range got.Services {
		if s.On {
			seen[s.ID] = s.Month
		}
		if s.Month > 0 && s.Problem != "answered 502 Bad Gateway" {
			t.Errorf("%+v", s)
		}
		if s.ID == "flightbyte" && s.Allowance != "0 of 120 free lookups used this month" {
			t.Error(s.Allowance)
		}
		if (s.ID == "home" || s.ID == "model") && s.Dashboard != outside.URL {
			t.Error(s.Dashboard)
		}
	}
	for id, want := range map[string]int{"model": 0, "calendar TripIt": 1, "calendar 2": 1, "firecrawl": 1, "home": 1, "brave": 0, "flightbyte": 0} {
		if n, on := seen[id]; !on || n != want {
			t.Errorf("%s: on %t, %d requests", id, on, n)
		}
	}
	if _, on := seen["google"]; on {
		t.Error("google is not set up")
	}
	if _, on := seen["pages"]; on {
		t.Error("the built-in reader is on beside Firecrawl")
	}
	asst.Web.FirecrawlURL = ""
	for _, s := range services(asst) {
		if (s.ID == "pages" && !s.On) || (s.ID == "firecrawl" && s.On) {
			t.Errorf("without Firecrawl: %+v", s)
		}
	}
}
