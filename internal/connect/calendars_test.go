package connect

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/assistant"
	"tuesdaisy/internal/caldav/caldavtest"
	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/config"
	"tuesdaisy/internal/google/googletest"
)

func (m *Manager) calendarNames() string {
	links := m.Assistant.Connected()
	out := links.Calendars.Names()
	for _, o := range links.Outside {
		out = append(out, o.Name)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func family(f *caldavtest.Fake) Calendar {
	return Calendar{CalendarSettings{Name: "family", Type: config.CalDAV, URL: f.URL, User: "me@mail.test", Calendar: "Family", For: "us", Access: "write"}, "pw"}
}

func tomorrow() string { return time.Now().AddDate(0, 0, 1).UTC().Format("20060102T150405Z") }

func TestCalDAVCalendar(t *testing.T) {
	m, _ := setup(t)
	f, _ := caldavtest.New(t, "x")
	f.Put("a.ics", "BEGIN:VEVENT", "UID:a", "DTSTAMP:20260101T000000Z", "DTSTART:"+tomorrow(), "SUMMARY:Dinner", "END:VEVENT")
	in := family(f)
	found, err := m.Find(t.Context(), in)
	if err != nil || len(found) != 2 || found[0].Name != "Family" || found[0].ReadOnly || found[1].Name != "Holidays" || !found[1].ReadOnly {
		t.Fatal(found, err)
	}
	var worked []string
	m.Worked = func(service string) { worked = append(worked, service) }
	if err := m.AddCalendar(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	links := m.Assistant.Connected()
	if len(links.Outside) != 1 || len(links.Outside[0].Events(time.Now(), time.Now().AddDate(0, 0, 3))) != 1 {
		t.Fatal("it is not read at once")
	}
	if all := m.Calendars(); len(all) != 1 || all[0].Ask != "always" || all[0].Left != "" || !slices.Equal(worked, []string{"writable family"}) {
		t.Fatal(all, worked)
	}
	again2 := in
	again2.Name = "other"
	for want, one := range map[string]Calendar{"a calendar \"family\" already": in, "as \"family\"": again2} {
		if err := m.AddCalendar(t.Context(), one); !errors.Is(err, ErrThere) || !strings.Contains(err.Error(), want) {
			t.Error(err)
		}
	}
	in.Secret, in.For = "", "all of us"
	if err := m.ChangeCalendar(t.Context(), in); err != nil {
		t.Fatal("the kept password was not used:", err)
	}
	elsewhere, user := in, in
	elsewhere.URL, user.User = "http://127.0.0.1:1", "else@mail.test"
	for _, one := range []Calendar{elsewhere, user} {
		if err := m.ChangeCalendar(t.Context(), one); !errors.Is(err, ErrInput) || !strings.Contains(err.Error(), "password") {
			t.Error(err)
		}
		if _, err := m.Find(t.Context(), one); !errors.Is(err, ErrInput) {
			t.Error(err)
		}
	}
	if n := again(m); n.calendarNames() != "family" || n.Assistant.Connected().Outside[0].For != "all of us" {
		t.Fatal("not there after a restart:", n.calendarNames())
	}
	if err := m.RemoveCalendar("family"); err != nil || m.calendarNames() != "" {
		t.Fatal(err)
	}
	if n := again(m); n.calendarNames() != "" {
		t.Fatal("back after a restart")
	}
}

func TestCalendarThatDoesNotWork(t *testing.T) {
	m, _ := setup(t)
	f, _ := caldavtest.New(t, "x")
	for want, change := range map[string]func(*Calendar){
		"refused":        func(c *Calendar) { c.Secret = appWord },
		"no calendar":    func(c *Calendar) { c.Calendar = "Nope" },
		"only be read":   func(c *Calendar) { c.Calendar = "Holidays" },
		"small letters":  func(c *Calendar) { c.Name = "own" },
		"what belongs":   func(c *Calendar) { c.For = "" },
		"https://":       func(c *Calendar) { c.URL = "http://x.test" },
		"enter the pass": func(c *Calendar) { c.Secret = " " },
	} {
		in := family(f)
		change(&in)
		if err := m.AddCalendar(t.Context(), in); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), appWord) {
			t.Errorf("%s: %v", want, err)
		}
	}
	f.Put("odd.ics", "no event")
	in := family(f)
	if err := m.AddCalendar(t.Context(), in); err != nil {
		t.Fatal("one odd entry keeps the calendar out:", err)
	}
}

// A calendar that was not touched keeps its copy when another one changes.
func TestOthersKeepTheirCopy(t *testing.T) {
	m, _ := setup(t)
	reads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reads++
		_, _ = io.WriteString(w, "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:x\r\nBEGIN:VEVENT\r\nUID:t\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:"+tomorrow()+"\r\nSUMMARY:Trip\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	}))
	defer srv.Close()
	trips := Calendar{CalendarSettings{Name: "trips", Type: config.ICS}, srv.URL + "/hush-hush.ics"}
	if err := m.AddCalendar(t.Context(), trips); err != nil {
		t.Fatal(err)
	}
	f, _ := caldavtest.New(t, "x")
	if err := m.AddCalendar(t.Context(), family(f)); err != nil {
		t.Fatal(err)
	}
	if got := m.Assistant.Connected().Calendars.Events(time.Now(), time.Now().AddDate(0, 0, 3)); len(got) != 1 || reads != 1 {
		t.Fatal(got, reads)
	}
	if got := m.Secrets.Censor("see " + trips.Secret); strings.Contains(got, "hush") {
		t.Fatal("the scanner does not know the link")
	}
	trips.Name = "again"
	if err := m.AddCalendar(t.Context(), trips); !errors.Is(err, ErrThere) || strings.Contains(err.Error(), "hush") {
		t.Fatal(err)
	}
	trips.Secret = srv.URL + "/other"
	srv.Close()
	if err := m.AddCalendar(t.Context(), trips); !errors.Is(err, ErrConnect) {
		t.Fatal(err)
	}
}

func TestMoveCalendars(t *testing.T) {
	m, _ := setup(t)
	fake, client := googletest.New(t)
	m.API = fake.URL
	links := calendar.NewFeeds("TripIt=" + fake.URL + "/no-calendar," + fake.URL + "/other")
	m.Base = assistant.Connections{Outside: []assistant.Outside{{Name: "google", Writable: client, For: "mine"}}, Calendars: links}
	m.Variables = []string{"KEY"}
	m.OldCalendars = []OldCalendar{
		{Settings: config.Calendar{Name: "google", Type: config.Google, ID: "me@mail.test", For: "mine", Secret: fake.Key}, Was: "google", Where: "Delete ID", Variable: "KEY"},
		{Settings: config.Calendar{Name: "tripit", Type: config.ICS, Secret: links.Links()[0].URL}, Was: "TripIt", Where: "Take it out"},
	}
	m.Open()
	if got := m.calendarNames(); got != "2 TripIt google" {
		t.Fatal(got)
	}
	if all := m.Calendars(); len(all) != 2 || !all[0].Old || all[0].Access != "write" || all[0].Ask != "always" || all[1].Name != "tripit" || all[1].Access != "read" {
		t.Fatal(all)
	}
	left, err := m.MoveCalendar(t.Context(), "google")
	if err != nil || left != "Delete ID, and then KEY from where you keep your secrets." {
		t.Fatal(left, err)
	}
	if o := m.Assistant.Connected().Outside; len(o) != 1 || o[0].Writable == assistant.Writable(client) {
		t.Fatal("it is there twice, or still the old one")
	}
	// What cannot be read stays where it was.
	if _, err := m.MoveCalendar(t.Context(), "tripit"); !errors.Is(err, ErrConnect) || m.calendarNames() != "2 TripIt google" {
		t.Fatal(err, m.calendarNames())
	}
	if err := m.RemoveCalendar("google"); !errors.Is(err, ErrThere) || !strings.Contains(err.Error(), "Delete ID") {
		t.Fatal(err)
	}
	if err := m.AddCalendar(t.Context(), Calendar{CalendarSettings{Name: "tripit", Type: config.ICS}, "https://x.test/a"}); !errors.Is(err, ErrThere) {
		t.Fatal(err)
	}
	changed := Calendar{CalendarSettings{Name: "google", Type: config.Google, ID: "me@mail.test", For: "mine", Access: "write", Ask: "smart"}, ""}
	if err := m.ChangeCalendar(t.Context(), changed); err != nil || !m.Assistant.Connected().Outside[0].Smart {
		t.Fatal("the kept key was not used:", err)
	}
}

// An older version cannot keep calendars, so it must not take the file. One with
// mail only it can still read.
func TestVersionOfTheFile(t *testing.T) {
	m, in := setup(t)
	version := func() string {
		data, err := m.File.Load()
		if err != nil {
			t.Fatal(err)
		}
		return string(data[:12])
	}
	if err := m.Add(t.Context(), in); err != nil || version() != `{"version":1` {
		t.Fatal(version(), err)
	}
	f, _ := caldavtest.New(t, "x")
	if err := m.AddCalendar(t.Context(), family(f)); err != nil || version() != `{"version":2` {
		t.Fatal(version(), err)
	}
	if n := again(m); len(n.names()) != 1 || n.calendarNames() != "family" {
		t.Fatal(n.names(), n.calendarNames())
	}
}
