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

	"tuesdaisy/internal/caldav/caldavtest"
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
	if all := m.Calendars(); len(all) != 1 || all[0].Ask != "always" || !slices.Equal(worked, []string{"writable family"}) {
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

// A second calendar of an account needs no password, but another account does.
func TestSameAccount(t *testing.T) {
	m, _ := setup(t)
	f, _ := caldavtest.New(t, "x")
	in := family(f)
	if err := m.AddCalendar(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	in.Name, in.Calendar, in.Access, in.Ask, in.Secret = "days-off", "Holidays", "read", "", ""
	other, link := in, in
	other.User = "someone@else.test"
	link.Type = "ics"
	for _, one := range []Calendar{other, link} {
		if err := m.AddCalendar(t.Context(), one); !errors.Is(err, ErrInput) {
			t.Error(one.Type, err)
		}
	}
	if found, err := m.Find(t.Context(), in); err != nil || len(found) != 2 {
		t.Fatal(found, err)
	}
	if err := m.AddCalendar(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	if n := again(m); len(n.Calendars()) != 2 || len(n.Assistant.Connected().Outside) != 2 {
		t.Fatal("not both there after a restart:", n.Calendars())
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

func TestGoogleCalendar(t *testing.T) {
	m, _ := setup(t)
	fake, _ := googletest.New(t)
	m.API = fake.URL
	in := Calendar{CalendarSettings{Name: "google", Type: config.Google, ID: "me@mail.test", For: "mine", Access: "write"}, fake.Key}
	if err := m.AddCalendar(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	in.Secret, in.Ask = "", "smart"
	if err := m.ChangeCalendar(t.Context(), in); err != nil || !m.Assistant.Connected().Outside[0].Smart {
		t.Fatal("the kept key was not used:", err)
	}
	in.Secret = "nonsense"
	if err := m.ChangeCalendar(t.Context(), in); !errors.Is(err, ErrInput) || strings.Contains(err.Error(), "nonsense") {
		t.Fatal(err)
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
