package calendar

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-ical"

	"tuesdaisy/internal/store"
)

func brussels(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Brussels")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func ics(events ...string) string {
	out := "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:test\n"
	for i, e := range events {
		out += fmt.Sprintf("BEGIN:VEVENT\nDTSTAMP:20270101T000000Z\n%s\nEND:VEVENT\n", strings.ReplaceAll(e, "UID?", fmt.Sprint("UID:", i)))
	}
	return strings.ReplaceAll(out+"END:VCALENDAR\n", "\n", "\r\n")
}

func lines(events []Event) string {
	var b strings.Builder
	for _, e := range events {
		fmt.Fprintf(&b, "%s %s-%s %t %t\n", e.Title, e.Start.Format("01-02 15:04"), e.End.Format("01-02 15:04"), e.AllDay, e.Tentative)
	}
	return b.String()
}

func parse(t *testing.T, text string, from, to time.Time) []Event {
	t.Helper()
	cal, err := ical.NewDecoder(strings.NewReader(text)).Decode()
	if err != nil {
		t.Fatal(err)
	}
	out := expand(cal, from, to)
	Sort(out)
	return out
}

func TestExpand(t *testing.T) {
	loc := brussels(t)
	text := ics(
		// Weekly across the March clock change, one week skipped, one moved.
		"UID:w\nSUMMARY:standup\nDTSTART;TZID=Europe/Brussels:20270315T090000\nDTEND;TZID=Europe/Brussels:20270315T093000\nRRULE:FREQ=WEEKLY;COUNT=5\nEXDATE;TZID=Europe/Brussels:20270322T090000,20270405T090000",
		"UID:w\nSUMMARY:standup (moved)\nDTSTART;TZID=Europe/Brussels:20270330T140000\nDTEND;TZID=Europe/Brussels:20270330T150000\nRECURRENCE-ID;TZID=Europe/Brussels:20270329T090000",
		"UID?\nSUMMARY:trip\nDTSTART;VALUE=DATE:20270326\nDTEND;VALUE=DATE:20270329",
		"UID?\nSUMMARY:called off\nDTSTART:20270316T100000Z\nSTATUS:CANCELLED",
		"UID?\nSUMMARY:maybe <b>\\nlunch\nDTSTART;TZID=Romance Standard Time:20270317T120000\nDURATION:PT45M\nSTATUS:TENTATIVE",
		"UID?\nSUMMARY:long ago\nDTSTART:20200101T100000Z\nDTEND:20200101T110000Z",
	)
	got := lines(parse(t, text, time.Date(2027, 3, 1, 0, 0, 0, 0, loc), time.Date(2027, 5, 1, 0, 0, 0, 0, loc)))
	want := `standup 03-15 09:00-03-15 09:30 false false
maybe (b) lunch 03-17 12:00-03-17 12:45 false true
trip 03-26 00:00-03-29 00:00 true false
standup (moved) 03-30 14:00-03-30 15:00 false false
standup 04-12 09:00-04-12 09:30 false false
`
	if got != want {
		t.Fatalf("got:\n%s", got)
	}
}

func TestEncodeRoundTrip(t *testing.T) {
	loc := brussels(t)
	var events []Event
	for _, s := range []store.Event{
		{UID: "e1", Title: "Dentist, again; really", Location: "Ghent", Start: "2027-06-24T09:00:00+02:00", End: "2027-06-24T10:00:00+02:00", Tentative: true},
		{UID: "e2", Title: "Away", Start: "2027-07-01", End: "2027-07-03"},
	} {
		e, err := FromStored(s, loc)
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, e)
	}
	data, err := Encode(events, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"DTSTART:20270624T070000Z", "DTSTART;VALUE=DATE:20270701", "DTEND;VALUE=DATE:20270704", "UID:e1@assistant"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("no %q in:\n%s", want, data)
		}
	}
	back := parse(t, string(data), time.Date(2027, 6, 1, 0, 0, 0, 0, loc), time.Date(2027, 8, 1, 0, 0, 0, 0, loc))
	if lines(back) != lines(events) || back[0].Title != "Dentist, again; really" || back[0].Location != "Ghent" {
		t.Fatal(lines(back), lines(events))
	}
	empty, err := Encode(nil, time.Now())
	if err != nil || len(parse(t, string(empty), time.Time{}, time.Now())) != 0 {
		t.Fatal(string(empty), err)
	}
}

func TestEncodeUnknownEnd(t *testing.T) {
	e, err := FromStored(store.Event{UID: "e1", Title: "Dentist", Start: "2027-06-24T09:00:00+02:00", End: "2027-06-24T09:00:00+02:00"}, brussels(t))
	if err != nil {
		t.Fatal(err)
	}
	data, err := Encode([]Event{e}, time.Now())
	if err != nil || !strings.Contains(string(data), "DTEND:20270624T080000Z") {
		t.Fatal(string(data), err)
	}
}

func TestFeeds(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, ics("UID?\nSUMMARY:x\nDTSTART:20270610T100000Z"))
	}))
	defer srv.Close()
	now := time.Date(2027, 6, 7, 12, 0, 0, 0, time.UTC)
	week := func(f *Feeds) int { return len(f.Events(now, now.AddDate(0, 0, 7))) }

	if NewFeeds(" , ") != nil || NewFeeds("webcal://h/a").feeds[0].url != "https://h/a" {
		t.Fatal("links")
	}
	f := NewFeeds(srv.URL + "/private-token-1234")
	if f.Problem(now) == "" {
		t.Fatal("unread feed must be reported")
	}
	if err := f.Refresh(context.Background(), now); err != nil || week(f) != 1 || f.Problem(now) != "" {
		t.Fatal(err, week(f))
	}
	status = http.StatusNotFound
	err := f.Refresh(context.Background(), now.Add(3*time.Hour))
	if err == nil || week(f) != 1 || !strings.Contains(f.Problem(now.Add(3*time.Hour)), "out of date") {
		t.Fatal(err, week(f))
	}
	srv.Close()
	for _, e := range []error{err, f.Refresh(context.Background(), now), NewFeeds("http://[bad/private-token-1234").Refresh(context.Background(), now)} {
		if e == nil || strings.Contains(e.Error(), "private-token") {
			t.Fatal("link in error or no error:", e)
		}
	}
}
