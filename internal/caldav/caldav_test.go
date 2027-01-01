package caldav_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/caldav"
	"tuesdaisy/internal/caldav/caldavtest"
	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/store"
)

var now = time.Date(2027, 6, 7, 12, 0, 0, 0, time.UTC)

func event(uid string, lines ...string) string {
	return "BEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20270601T000000Z\r\n" + strings.Join(lines, "\r\n") + "\r\nEND:VEVENT"
}

func TestAddress(t *testing.T) {
	for _, bad := range []string{"http://caldav.test", "caldav.test", "https://me:pw@caldav.test", "ftp://localhost", ""} {
		if _, err := caldav.New("x", bad, "me", "pw", "Family"); err == nil {
			t.Error(bad)
		}
	}
}

func TestSetupProblems(t *testing.T) {
	f, _ := caldavtest.New(t, "family")
	for _, c := range []struct{ password, title, want string }{
		{"old", "Family", "app-specific password"},
		{"pw", "Famly", `there are: "Family", "Holidays"`},
		{"pw", "Reminders", "no calendar"},
		{"pw", "Holidays", "only be read"},
	} {
		client, err := f.Client("family", c.password, c.title)
		if err != nil {
			t.Fatal(err)
		}
		err = client.Refresh(t.Context(), now)
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "me@mail") || client.Problem(now, now, now) == "" {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

func TestReadOnlyCalendar(t *testing.T) {
	f, _ := caldavtest.New(t, "family")
	c, err := f.Client("holidays", "pw", "Holidays")
	if err != nil {
		t.Fatal(err)
	}
	c.ReadOnly = true
	if err := c.Refresh(t.Context(), now); err != nil || c.Problem(now, now, now) != "" {
		t.Fatal(err)
	}
}

func TestPasswordStaysOnTheServer(t *testing.T) {
	asked := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer other.Close()
	answer := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if answer == "" {
			http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
			return
		}
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	c, err := caldav.New("x", srv.URL, "me", "pw", "Family")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Refresh(t.Context(), now); err == nil || !strings.Contains(err.Error(), "sends us on") || asked {
		t.Fatal(err, asked)
	}
	answer = `<multistatus xmlns="DAV:"><response><href>/</href><propstat><prop><current-user-principal><href>http://caldav.test/me/</href></current-user-principal></prop><status>HTTP/1.1 200 OK</status></propstat></response></multistatus>`
	if err := c.Refresh(t.Context(), now); err == nil || !strings.Contains(err.Error(), "without https") {
		t.Fatal(err)
	}
}

func TestRead(t *testing.T) {
	f, c := caldavtest.New(t, "family")
	f.Put("a b.ics", event("a", "SUMMARY:Trip <b>", "DTSTART;VALUE=DATE:20270608", "DTEND;VALUE=DATE:20270610"))
	f.Put("yoga.ics", event("y", "SUMMARY:Yoga", "DTSTART;TZID=Europe/Brussels:20270601T180000", "DTEND;TZID=Europe/Brussels:20270601T190000", "RRULE:FREQ=WEEKLY", "EXDATE;TZID=Europe/Brussels:20270615T180000"),
		event("y", `SUMMARY:Yoga\, later`, "RECURRENCE-ID;TZID=Europe/Brussels:20270608T180000", "DTSTART;TZID=Europe/Brussels:20270608T200000", "DTEND;TZID=Europe/Brussels:20270608T210000"))
	if err := c.Refresh(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	got := c.Events(now, now.AddDate(0, 0, 16))
	if len(got) != 3 || got[0].ID != "family:a%20b.ics" || got[0].Title != "Trip (b)" || got[0].End.Day() != 10 || got[0].Calendar != "family" {
		t.Fatalf("%+v", got)
	}
	ids := map[string]string{}
	for _, e := range got {
		ids[e.ID] = e.Title
		if same, ok := c.Event(e.ID, time.UTC); !ok || !same.Start.Equal(e.Start) {
			t.Error(e.ID, same)
		}
	}
	if ids["family:yoga.ics#20270608T180000Z"] != "Yoga, later" || ids["family:yoga.ics#20270622T160000Z"] != "Yoga" {
		t.Fatal(ids)
	}
	if feed := c.Without([]calendar.Event{{UID: "y", Start: now, End: now.Add(time.Hour)}, {UID: "z", Start: now, End: now}}); len(feed) != 1 {
		t.Fatal(feed)
	}
	// One that makes no sense is told, and does not hide the rest.
	f.Put("bad.ics", "BEGIN:VEVENT")
	if err := c.Refresh(t.Context(), now); err == nil || len(c.Events(now, now.AddDate(0, 0, 16))) != 3 || !strings.Contains(c.Problem(now, now, now), "1 entries") {
		t.Fatal(err, c.Problem(now, now, now))
	}
	f.Fail(503)
	if err := c.Refresh(t.Context(), now); err == nil || len(c.Events(now, now.AddDate(0, 0, 16))) != 3 {
		t.Fatal(err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestWrite(t *testing.T) {
	f, c := caldavtest.New(t, "family")
	add := store.Remote{Op: "add", ID: "d1", Title: ptr("Dinner, late"), Location: ptr(""), Tentative: ptr(false), Start: "2027-06-13T19:00:00+02:00", End: "2027-06-13T21:00:00+02:00"}
	f.LoseAnswer()
	if err := c.Write(t.Context(), add); err == nil {
		t.Fatal("no error")
	}
	if err := c.Write(t.Context(), add); err != nil || f.Writes() != 1 {
		t.Fatal(err)
	}
	if text := f.Get("d1.ics"); !strings.Contains(text, "DTSTART:20270613T170000Z\n") || !strings.Contains(text, `SUMMARY:Dinner\, late`) || strings.Contains(text, "LOCATION") {
		t.Fatal(text)
	}
	f.Put("x.ics", event("x", "SUMMARY:Dentist", "LOCATION:Main street", "X-APPLE-STRUCTURED-LOCATION;VALUE=URI:geo:1,2", "SEQUENCE:3", "DESCRIPTION:bring papers", "DTSTART;TZID=Europe/Brussels:20270610T090000", "DURATION:PT30M",
		"BEGIN:VALARM\r\nACTION:DISPLAY\r\nDESCRIPTION:x\r\nTRIGGER:-PT15M\r\nEND:VALARM"))
	old, err := c.Get(t.Context(), "family:x.ics", time.UTC)
	if err != nil || old.Start != "2027-06-10T07:00:00Z" || old.End != "2027-06-10T07:30:00Z" || old.Title != "Dentist" {
		t.Fatal(old, err)
	}
	change := store.Remote{Op: "change", ID: "x.ics", ETag: old.ETag, Location: ptr("Ghent"), Start: "2027-06-11T09:00:00Z", End: "2027-06-11T09:30:00Z"}
	f.LoseAnswer()
	if err := c.Write(t.Context(), change); err == nil {
		t.Fatal("no error")
	}
	if err := c.Write(t.Context(), change); err != nil || f.Writes() != 2 {
		t.Fatal(err)
	}
	text := f.Get("x.ics")
	for _, want := range []string{"DTSTART;TZID=Europe/Brussels:20270611T110000\n", "DTEND;TZID=Europe/Brussels:20270611T113000\n", "LOCATION:Ghent\n", "SEQUENCE:4\n", "DESCRIPTION:bring papers\n", "TRIGGER:-PT15M\n"} {
		if !strings.Contains(text, want) {
			t.Error(want, text)
		}
	}
	if strings.Contains(text, "DURATION") || strings.Contains(text, "geo:") {
		t.Error(text)
	}
	// Edited by the user in the meantime.
	change.Location = ptr("Bruges")
	if err := c.Write(t.Context(), change); !errors.Is(err, calendar.ErrChanged) {
		t.Fatal(err)
	}
	if err := c.Write(t.Context(), store.Remote{Op: "remove", ID: "x.ics", ETag: old.ETag}); !errors.Is(err, calendar.ErrChanged) || f.Get("x.ics") == "" {
		t.Fatal(err)
	}
	// All day, and gone.
	old, err = c.Get(t.Context(), "family:x.ics", time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Write(t.Context(), store.Remote{Op: "change", ID: "x.ics", ETag: old.ETag, Start: "2027-06-15", End: "2027-06-16"}); err != nil {
		t.Fatal(err)
	}
	old, err = c.Get(t.Context(), "family:x.ics", time.UTC)
	if err != nil || old.Start != "2027-06-15" || old.End != "2027-06-16" {
		t.Fatal(old, err)
	}
	for range 2 {
		if err := c.Write(t.Context(), store.Remote{Op: "remove", ID: "x.ics", ETag: old.ETag}); err != nil || len(f.Names()) != 1 {
			t.Fatal(err)
		}
	}
}

func TestLeftToTheUser(t *testing.T) {
	f, c := caldavtest.New(t, "family")
	f.Put("yoga.ics", event("y", "DTSTART:20270608T180000Z", "RRULE:FREQ=WEEKLY"))
	f.Put("party.ics", event("p", "DTSTART:20270608T180000Z", "ATTENDEE:mailto:a@b.test"))
	for id, want := range map[string]string{"yoga.ics": "repeats", "yoga.ics#20270608T180000Z": "repeats", "party.ics": "guests", "none.ics": "no such event", "..": "no event", "a/b": "no event", "": "no event"} {
		if _, err := c.Get(t.Context(), "family:"+id, time.UTC); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", id, err)
		}
	}
}
