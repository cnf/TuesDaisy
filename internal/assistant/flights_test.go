package assistant

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/flights"
)

// sky is a made-up flight service and a feed with one flight, ZQ904.
type sky struct {
	leaves, lands   time.Time
	delay           int
	gate, phase     string
	cancelled, down bool
	asked           []string
}

func (s *sky) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/feed" {
		utc := func(t time.Time) string { return t.UTC().Format("20060102T150405Z") }
		_, _ = io.WriteString(w, strings.ReplaceAll("BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:x\nBEGIN:VEVENT\nUID:1\nDTSTAMP:"+utc(s.leaves)+"\nDTSTART:"+utc(s.leaves)+"\nDTEND:"+utc(s.lands)+
			"\nSUMMARY:ZQ904 INV to AMS\nLOCATION:Inverness (INV)\nDESCRIPTION:"+s.leaves.UTC().Format("15:04")+"\\n[Flight] INV to AMS\\nAurora Air 904\\, Terminal \\, Gate \\n"+s.lands.UTC().Format("15:04")+
			"\\nArrive Amsterdam (AMS)\nEND:VEVENT\nEND:VCALENDAR\n", "\n", "\r\n"))
		return
	}
	s.asked = append(s.asked, r.URL.String())
	if s.down {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	at := func(t time.Time) string {
		return fmt.Sprintf(`{"utc":%q,"local":%q}`, t.UTC().Format(time.RFC3339), t.UTC().Format("2006-01-02T15:04:05"))
	}
	late := time.Duration(s.delay) * time.Minute
	_, _ = fmt.Fprintf(w, `{"carrier":{"name":"Aurora Air"},"status":{"phase":%q,"cancelled":%t},"departure":{"airport":{"iata":"INV","city":"Inverness"},"gate":%q,"delayMinutes":%d,"times":{"scheduledGate":%s,"estimatedGate":%s}},"arrival":{"airport":{"iata":"AMS"},"delayMinutes":%d,"times":{"scheduledGate":%s,"estimatedGate":%s}}}`,
		s.phase, s.cancelled, s.gate, s.delay, at(s.leaves), at(s.leaves.Add(late)), s.delay, at(s.lands), at(s.lands.Add(late)))
}

func withFlight(t *testing.T, f *fixture, in time.Duration) *sky {
	t.Helper()
	s := &sky{leaves: f.now.Add(in), lands: f.now.Add(in + 95*time.Minute), phase: "scheduled"}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	f.Flights = flights.New("k", srv.URL)
	f.change(func(c *Connections) { c.Calendars = calendar.NewFeeds("TripIt=" + srv.URL + "/feed") })
	if err := f.Connected().Calendars.Refresh(t.Context(), f.now); err != nil {
		t.Fatal(err)
	}
	return s
}

// fly lets time pass and returns what was sent.
func (f *fixture) fly(t *testing.T, d time.Duration) string {
	t.Helper()
	var sent []string
	f.Notify = func(_ context.Context, text string) { sent = append(sent, text[strings.Index(text, ": ")+2:]) }
	f.now = f.now.Add(d)
	if err := f.trackFlights(t.Context()); err != nil {
		t.Fatal(err)
	}
	return strings.Join(sent, "|")
}

func TestFlightNews(t *testing.T) {
	f := setup(t)
	s := withFlight(t, f, 5*time.Hour)
	clock := func(late int) string { return s.leaves.Add(time.Duration(late) * time.Minute).UTC().Format("15:04") }
	for i, step := range []struct {
		change func()
		pass   time.Duration
		want   string
	}{
		{func() {}, 0, ""},
		{func() { s.delay = 60 }, 30 * time.Minute, ""}, // not its turn yet
		{func() {}, 30 * time.Minute, "delayed 60 min, now leaves at " + clock(60) + "."},
		{func() { s.delay = 70 }, time.Hour, ""},
		{func() { s.gate = "4" }, time.Hour, "leaves from gate 4."},
		{func() { s.gate, s.delay = "", 5 }, time.Hour, "back on time, leaves at " + clock(5) + "."},
		{func() { s.gate = "6" }, 15 * time.Minute, "leaves from gate 6, no longer 4."},
		{func() { s.cancelled = true }, 15 * time.Minute, "cancelled."},
		{func() {}, 3 * time.Hour, ""},
	} {
		step.change()
		if got := f.fly(t, step.pass); got != step.want {
			t.Errorf("step %d: got %q, want %q", i, got, step.want)
		}
	}
	if want := "/flights/ZQ/904/" + s.leaves.UTC().Format(time.DateOnly) + "?origin=INV"; s.asked[0] != want {
		t.Error(s.asked[0])
	}
}

func TestFlightNewsIsNotRepeatedAfterARestart(t *testing.T) {
	f := setup(t)
	s := withFlight(t, f, 5*time.Hour)
	s.delay = 40
	if got := f.fly(t, 0); !strings.HasPrefix(got, "delayed 40") {
		t.Fatal(got)
	}
	f.flying = nil
	if got := f.fly(t, time.Minute); got != "" {
		t.Fatal(got)
	}
	f.flying, s.delay = nil, 80
	if got := f.fly(t, time.Minute); !strings.HasPrefix(got, "delayed 80") {
		t.Fatal(got)
	}
}

func TestLateFlightKeepsItsTicket(t *testing.T) {
	f := setup(t)
	s := withFlight(t, f, time.Hour)
	s.delay = 180
	f.fly(t, 0)
	f.now = f.now.Add(3 * time.Hour) // past the planned landing
	cards, err := f.Cards()
	if err != nil || len(cards) != 1 || cards[0].Live == nil || cards[0].Live.From.Delay != 180 || !cards[0].At.Equal(s.leaves.Add(3*time.Hour).UTC().Truncate(time.Second)) {
		t.Fatalf("%+v %v", cards, err)
	}
	s.phase = "arrived"
	f.fly(t, 0)
	before := len(s.asked)
	f.fly(t, 2*time.Hour)
	if len(s.asked) != before {
		t.Error("looked up after arrival")
	}
	f.now = f.now.Add(2 * time.Hour)
	if got := f.titles(t); got != "" {
		t.Fatal(got)
	}
}

func TestFlightLookupsAreFew(t *testing.T) {
	f := setup(t)
	s := withFlight(t, f, 24*time.Hour)
	for range 26 * 60 {
		if f.now.After(s.leaves) {
			s.phase = "en_route"
		}
		if f.now.After(s.lands) {
			s.phase = "arrived"
		}
		f.fly(t, time.Minute)
	}
	if n := len(s.asked); n < 15 || n > 35 {
		t.Errorf("%d lookups for one flight", n)
	}
	t.Logf("%d lookups for one flight", len(s.asked))
	// A service that is down is not asked every minute.
	g := setup(t)
	s = withFlight(t, g, 5*time.Hour)
	s.down = true
	for range 180 {
		g.now = g.now.Add(time.Minute)
		_ = g.trackFlights(t.Context())
	}
	if n := len(s.asked); n > 6 {
		t.Errorf("asked %d times while down", n)
	}
	// Tracking leaves some of the month for questions, and those end too.
	if err := g.Store.SetState(lookupsKey, g.now.Format("2006-01")+" 100"); err != nil {
		t.Fatal(err)
	}
	if g.spend(lookupsTracked) == nil || g.spend(lookupsAll) != nil {
		t.Error("tracking may not use the last ones")
	}
	g.now = g.now.AddDate(0, 1, 0)
	if err := g.spend(lookupsTracked); err != nil {
		t.Error(err)
	}
}

func TestAskAboutAFlight(t *testing.T) {
	f := setup(t)
	if got := f.do(t, "flight_status", `{"flight":"ZQ904","start":"2027-06-07"}`); !strings.Contains(got, "not set up") {
		t.Fatal(got)
	}
	s := withFlight(t, f, 5*time.Hour)
	s.delay, s.gate = 20, "4"
	ask := fmt.Sprintf(`{"flight":"zq 904","start":%q}`, s.leaves.UTC().Format(time.DateOnly))
	if got := f.do(t, "flight_status", ask); !strings.Contains(got, "ZQ904 Aurora Air: scheduled") || !strings.Contains(got, "delay 20 min), gate 4") {
		t.Fatal(got)
	}
	f.fly(t, 0)
	before := len(s.asked)
	f.do(t, "flight_status", ask)
	if len(s.asked) != before {
		t.Error("asked again for what was just looked up")
	}
}

func TestDepartureDateIsLocal(t *testing.T) {
	for _, c := range [][3]string{{"2027-01-05T13:15:00Z", "13:15", "2027-01-05"}, {"2027-01-05T23:30:00Z", "08:30", "2027-01-06"}, {"2027-01-05T03:00:00Z", "19:00", "2027-01-04"}} {
		at, err := time.Parse(time.RFC3339, c[0])
		if err != nil {
			t.Fatal(err)
		}
		if got := departs(calendar.Event{Start: at, Flight: calendar.Flight{Depart: c[1]}}); got != c[2] {
			t.Error(c, got)
		}
	}
}
