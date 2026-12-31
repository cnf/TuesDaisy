package main

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/archive"
	"tuesdaisy/internal/assistant"
	"tuesdaisy/internal/google"
	"tuesdaisy/internal/google/googletest"
	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/server"
	"tuesdaisy/internal/store"
	"tuesdaisy/internal/web"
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
		"TUESDAISY_HOME_ASSISTANT_TOKEN": "hush", "TUESDAISY_HOME_ASSISTANT_SLEEP": "a.b=hush", "TUESDAISY_GOOGLE_KEY": "", "TUESDAISY_GOOGLE_CALENDAR": "", "TUESDAISY_CONFIG": "",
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
	if err := asst.Connected().Calendars.Refresh(t.Context(), asst.Now()); err == nil {
		t.Fatal("the calendars were read")
	}
	if _, err := asst.Home.Read(t.Context()); err == nil {
		t.Fatal("home was read")
	}
	_, _ = asst.Web.Fetch(t.Context(), "https://x.test")
	h, err := (&server.Server{Store: db, Archive: arch, Assistant: asst, Services: func() []server.Service { return services(asst) }}).Handler()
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

func TestWritableCalendars(t *testing.T) {
	fake, _ := googletest.New(t)
	path := filepath.Join(t.TempDir(), "config.toml")
	set := func(id, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("TUESDAISY_CONFIG", path)
		t.Setenv("TUESDAISY_GOOGLE_KEY", fake.Key)
		t.Setenv("TUESDAISY_GOOGLE_CALENDAR", id)
	}
	one := func(name, id, more string) string {
		return "[calendars." + name + "]\ntype = \"google\"\nid = \"" + id + "\"\nkey_env = \"TUESDAISY_GOOGLE_KEY\"\nfor = \"x\"\n" + more
	}
	set("a", one("family", "b", "ask = \"never\"\n"))
	_, got, err := calendars()
	if err != nil || len(got) != 2 || got[0].Name != "google" || got[0].Direct || got[1].Name != "family" || !got[1].Direct {
		t.Fatal(got, err)
	}
	set("", one("family", "b", ""))
	if _, got, err := calendars(); err != nil || len(got) != 1 || got[0].Direct {
		t.Fatal(got, err)
	}
	for _, text := range []string{one("family", "a", ""), one("google", "b", "")} {
		set("a", text)
		if _, _, err := calendars(); err == nil || !strings.Contains(err.Error(), "twice") {
			t.Fatal(err)
		}
	}
	t.Setenv("DAV_PASSWORD", "hush")
	const dav = "[calendars.us]\ntype = \"caldav\"\nuser = \"me\"\npassword_env = \"DAV_PASSWORD\"\ncalendar = \"Family\"\nfor = \"us\"\n"
	set("a", dav+"url = \"https://x.test\"\n")
	if _, got, err := calendars(); err != nil || len(got) != 2 || got[1].Name != "us" {
		t.Fatal(got, err)
	} else if s := outsideServices(got); s[1].Name != "CalDAV calendar us" || s[1].Dashboard != "" || s[0].Name != "Google Calendar" {
		t.Fatal(s)
	}
	set("a", dav+"url = \"http://x.test\"\n")
	if _, _, err := calendars(); err == nil || !strings.Contains(err.Error(), "https://") {
		t.Fatal(err)
	}
	t.Setenv("TRIPS", "https://x.test/hush.ics")
	t.Setenv("TUESDAISY_CALENDAR_URL", "Work=https://x.test/work.ics")
	const trips = "[calendars.trips]\ntype = \"ics\"\nurl_env = \"TRIPS\"\nfor = \"my flights\"\n"
	set("", trips+dav+"url = \"https://x.test\"\naccess = \"read\"\n")
	feeds, got, err := calendars()
	if err != nil || strings.Join(feeds.Names(), " ") != "Work trips" || len(got) != 1 || !got[0].ReadOnly {
		t.Fatal(feeds.Names(), got, err)
	}
	if s := outsideServices(got); s[0].Detail != "she cannot change it" {
		t.Fatal(s)
	}
	set("", one("family", "b", "ask = \"smart\"\n"))
	if _, got, err = calendars(); err != nil || !got[0].Smart || got[0].Direct || !strings.Contains(outsideServices(got)[0].Detail, "after a check") {
		t.Fatal(got, err)
	}
	fake.ReadOnly = true
	set("", one("family", "me@mail.test", "access = \"read\"\n"))
	if _, got, err = calendars(); err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
	got[0].Writable.(*google.Client).API = fake.URL
	if err := got[0].Refresh(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TUESDAISY_CALENDAR_URL", "Work=https://x.test/hush.ics")
	set("", trips)
	if _, _, err := calendars(); err == nil || strings.Contains(err.Error(), "hush") {
		t.Fatal(err)
	}
	set("", "")
	// As it is after the last calendar was moved to the page.
	t.Setenv("TUESDAISY_CALENDAR_URL", "")
	if feeds, got, err := calendars(); err != nil || feeds != nil || len(got) != 0 {
		t.Fatal(feeds, got, err)
	}
}

func TestMailAccounts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[mail.me]\nserver = \"127.0.0.1:1\"\nuser = \"hush\"\npassword_env = \"POST\"\ncheck = \"brief\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TUESDAISY_CONFIG", path)
	t.Setenv("POST", "hush")
	t.Setenv("TUESDAISY_MODEL_URL", "http://x.test/v1")
	t.Setenv("TUESDAISY_MODEL", "m")
	for _, name := range []string{"TUESDAISY_GOOGLE_KEY", "TUESDAISY_GOOGLE_CALENDAR", "TUESDAISY_CALENDAR_URL", "TUESDAISY_HOME_ASSISTANT_URL"} {
		t.Setenv(name, "")
	}
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	asst, _, err := newAssistant(db, &archive.Archive{Store: db})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := asst.Connected().Mail[0].List(t.Context(), mail.Query{}); err == nil || strings.Contains(err.Error(), "hush") {
		t.Fatal(err)
	}
	all, _, err := db.Usage(time.Now())
	if err != nil || all["mail me"].Problem != "could not be reached" {
		t.Fatal(all, err)
	}
	if s := mailServices(asst.Connected().Mail); len(s) != 1 || !s[0].On || s[0].ID != "mail me" || !strings.Contains(s[0].Detail, "brief") {
		t.Fatal(s)
	}
}

// Whatever is not set up says where to go, and the docs have that place.
func TestServicesSayHowToSetThemUp(t *testing.T) {
	for _, name := range []string{"TUESDAISY_MODEL_URL", "TUESDAISY_MODEL", "TUESDAISY_FIRECRAWL_URL", "TUESDAISY_HOME_ASSISTANT_URL", "TUESDAISY_TAILSCALE"} {
		t.Setenv(name, "")
	}
	notInAnchor := regexp.MustCompile(`[^a-z0-9 -]`)
	for _, s := range services(&assistant.Assistant{Web: &web.Client{}}) {
		if s.On {
			continue
		}
		file, anchor, ok := strings.Cut(strings.TrimPrefix(s.Guide, guides), "#")
		if !ok || !strings.HasPrefix(s.Guide, guides) {
			t.Errorf("%s has no guide: %q", s.Name, s.Guide)
			continue
		}
		text, err := os.ReadFile(filepath.Join("docs", file))
		if errors.Is(err, fs.ErrNotExist) {
			if _, err := os.Stat("docs"); err != nil {
				t.Skip("the docs are not here, as in the Nix build")
			}
		}
		if err != nil {
			t.Error(s.Name, err)
			continue
		}
		found := false
		for line := range strings.Lines(string(text)) {
			title, heading := strings.CutPrefix(strings.TrimLeft(strings.TrimSpace(line), "#"), " ")
			title = strings.ReplaceAll(notInAnchor.ReplaceAllString(strings.ToLower(title), ""), " ", "-")
			found = found || (heading && strings.HasPrefix(line, "#") && title == anchor)
		}
		if !found {
			t.Errorf("%s: docs/%s has no heading for #%s", s.Name, file, anchor)
		}
	}
}
