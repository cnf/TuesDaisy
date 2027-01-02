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
	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/config"
	"tuesdaisy/internal/connect"
	"tuesdaisy/internal/google"
	"tuesdaisy/internal/google/googletest"
	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/parcels"
	"tuesdaisy/internal/server"
	"tuesdaisy/internal/store"
	"tuesdaisy/internal/usage"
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
		"TUESDAISY_FIRECRAWL_URL": outside.URL + "/?key=hush",
		"TUESDAISY_BRAVE_API_KEY": "hush", "TUESDAISY_FLIGHTBYTE_KEY": "hush", "TUESDAISY_SHIP24_KEY": "hush", "TUESDAISY_PACKY_KEY": "hush", "TUESDAISY_HOME_ASSISTANT_URL": outside.URL + "/hush",
		"TUESDAISY_HOME_ASSISTANT_TOKEN": "hush", "TUESDAISY_HOME_ASSISTANT_SLEEP": "a.b=hush", "TUESDAISY_CONFIG": "",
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
	asst, meter, err := newAssistant(db, arch, "")
	if err != nil {
		t.Fatal(err)
	}
	// The page asks Ship24 how much is used, and a test must not.
	asst.Parcels = parcels.New(parcels.Ship24("hush", outside.URL), parcels.Packy("hush", outside.URL))
	links := assistant.Connections{Calendars: calendar.NewFeeds("TripIt=" + outside.URL + "/hush.ics," + outside.URL + "/hush2.ics")}
	countConnections(meter, links)
	asst.Connect(links)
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
		if s.ID == "packy" && !strings.HasPrefix(s.Allowance, "0 added this month") {
			t.Error(s.Allowance)
		}
		if (s.ID == "home" || s.ID == "model") && s.Dashboard != outside.URL {
			t.Error(s.Dashboard)
		}
	}
	for id, want := range map[string]int{"model": 0, "calendar TripIt": 1, "calendar 2": 1, "firecrawl": 1, "home": 1, "brave": 0, "flightbyte": 0, "ship24": 0, "packy": 0} {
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

func TestCalendarServices(t *testing.T) {
	fake, _ := googletest.New(t)
	show := func(c config.Calendar) (assistant.Outside, server.Service) {
		t.Helper()
		if err := c.Valid(); err != nil {
			t.Fatal(err)
		}
		o, err := connect.Outside(c)
		if err != nil {
			t.Fatal(err)
		}
		return o, outsideServices([]assistant.Outside{o})[0]
	}
	one := config.Calendar{Name: "family", Type: config.Google, ID: "me@mail.test", For: "x", Secret: fake.Key}
	if o, s := show(one); o.Direct || o.Smart || s.Name != "Google Calendar family" || !strings.Contains(s.Detail, "your tap") {
		t.Fatal(o, s)
	}
	one.Ask = config.AskNever
	if o, s := show(one); !o.Direct || !strings.Contains(s.Detail, "at once") {
		t.Fatal(o, s)
	}
	one.Ask = config.AskSmart
	if o, s := show(one); !o.Smart || o.Direct || !strings.Contains(s.Detail, "after a check") {
		t.Fatal(o, s)
	}
	fake.ReadOnly = true
	one.Ask, one.Access = "", "read"
	o, s := show(one)
	if !o.ReadOnly || s.Detail != "Daisy cannot change it" {
		t.Fatal(o, s)
	}
	o.Writable.(*google.Client).API = fake.URL
	if err := o.Refresh(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	dav := config.Calendar{Name: "us", Type: config.CalDAV, URL: "https://x.test", User: "me", Calendar: "Family", For: "us", Secret: "hush"}
	if _, s := show(dav); s.Name != "CalDAV calendar us" || s.Dashboard != "" {
		t.Fatal(s)
	}
	dav.URL = "http://x.test"
	if _, err := connect.Outside(dav); err == nil || !strings.Contains(err.Error(), "https://") {
		t.Fatal(err)
	}
}

func TestMailServices(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	box := connect.Account(config.Mail{Name: "me", Server: "127.0.0.1:1", User: "hush", Password: "hush", Folders: []string{"INBOX"}, Check: "brief"})
	countConnections(&usage.Meter{Store: db, Now: time.Now}, assistant.Connections{Mail: []*mail.Account{box}})
	if _, _, err := box.List(t.Context(), mail.Query{}); err == nil || strings.Contains(err.Error(), "hush") {
		t.Fatal(err)
	}
	all, _, err := db.Usage(time.Now())
	if err != nil || all["mail me"].Problem != "could not be reached" {
		t.Fatal(all, err)
	}
	if s := mailServices([]*mail.Account{box}); len(s) != 1 || !s[0].On || s[0].ID != "mail me" || !strings.Contains(s[0].Detail, "brief") {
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
