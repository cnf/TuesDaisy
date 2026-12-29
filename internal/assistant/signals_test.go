package assistant

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/home"
	"tuesdaisy/internal/store"
)

func (f *fixture) signal(t *testing.T, source, name string, day, hour, minute int) {
	t.Helper()
	at := time.Date(2027, 6, day, hour, minute, 0, 0, time.Local)
	if _, err := f.Store.AddSignal(store.Signal{ID: store.NewID("s"), At: at, Name: name, Source: source}); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) briefAt(t *testing.T, want string) {
	t.Helper()
	got, err := f.NextBrief()
	if err != nil || got.Format(stamp) != want {
		t.Helper()
		t.Fatal(got, err)
	}
}

func TestGettingUpBringsTheBrief(t *testing.T) {
	f := withBrief(t)
	f.signal(t, "alarm", store.Asleep, 8, 1, 0)
	f.signal(t, "alarm", store.Awake, 8, 7, 30)
	f.at(8, 7, 44)
	if got := f.run(0); len(got) != 0 {
		t.Fatal("early:", got)
	}
	f.briefAt(t, "Tue 2027-06-08 07:45")
	if got := f.run(time.Minute); len(got) != 1 || f.timers(t)[0].At.Local().Format("15:04") != "07:45" {
		t.Fatal(got, f.timers(t))
	}
	// A nap brings no other, nor does the set time.
	f.signal(t, "alarm", store.Asleep, 8, 13, 0)
	f.signal(t, "alarm", store.Awake, 8, 17, 0)
	for _, hour := range []int{10, 18, 23} {
		f.at(8, hour, 0)
		if got := f.run(0); len(got) != 0 {
			t.Fatal(hour, got)
		}
	}
	f.briefAt(t, "Wed 2027-06-09 10:00")
}

func TestWhatDoesNotCountAsGettingUp(t *testing.T) {
	for name, c := range map[string]struct {
		signals []any
		want    string
	}{
		"up in the night":       {[]any{store.Asleep, 0, 0, store.Awake, 3, 30}, "10:00"},
		"back to bed":           {[]any{store.Asleep, 1, 0, store.Awake, 6, 0, store.Asleep, 6, 10}, "10:00"},
		"up again after that":   {[]any{store.Asleep, 1, 0, store.Awake, 6, 0, store.Asleep, 6, 10, store.Awake, 7, 0}, "07:15"},
		"hardly slept":          {[]any{store.Asleep, 3, 0, store.Awake, 5, 0}, "10:00"},
		"nothing about sleep":   {[]any{store.Awake, 7, 0}, "10:00"},
		"up just before it":     {[]any{store.Asleep, 1, 0, store.Awake, 9, 55}, "10:00"},
		"other signals between": {[]any{store.Asleep, 1, 0, store.Away, 2, 0, store.Awake, 7, 0}, "07:15"},
	} {
		t.Run(name, func(t *testing.T) {
			f := withBrief(t)
			for i := 0; i < len(c.signals); i += 3 {
				f.signal(t, "alarm", c.signals[i].(string), 8, c.signals[i+1].(int), c.signals[i+2].(int))
			}
			f.at(8, 9, 56)
			f.briefAt(t, "Tue 2027-06-08 "+c.want)
		})
	}
}

func TestFirstSourceWins(t *testing.T) {
	f := withBrief(t)
	for _, source := range []string{"alarm", "phone"} {
		f.signal(t, source, store.Asleep, 8, 1, 0)
	}
	f.signal(t, "phone", store.Awake, 8, 8, 0)
	f.at(8, 8, 1)
	f.do(t, "change_setting", `{"key":"wake_delay","value":"soon"}`)
	f.briefAt(t, "Wed 2027-06-09 10:00") // writing has brought it
	f.signal(t, "alarm", store.Awake, 8, 8, 30)

	g := withBrief(t)
	if got := g.do(t, "change_setting", `{"key":"wake_delay","value":"-1"}`); !strings.HasPrefix(got, "error: ") {
		t.Fatal(got)
	}
	g.do(t, "change_setting", `{"key":"wake_delay","value":"40"}`)
	for _, source := range []string{"alarm", "phone"} {
		g.signal(t, source, store.Asleep, 8, 1, 0)
	}
	g.signal(t, "phone", store.Awake, 8, 8, 0)
	g.signal(t, "alarm", store.Awake, 8, 8, 30)
	g.at(8, 8, 31)
	g.briefAt(t, "Tue 2027-06-08 08:40")
}

func TestWritingWithSignals(t *testing.T) {
	f := withBrief(t)
	f.signal(t, "alarm", store.Asleep, 8, 4, 10)
	if got := f.writes(t, 8, 4, 30, "one more thing"); strings.Contains(got, asks) || strings.Contains(got, briefs) {
		t.Fatal("still up:", got)
	}
	f.signal(t, "alarm", store.Awake, 8, 8, 30)
	if got := f.writes(t, 8, 8, 35, "hi"); !strings.Contains(got, briefs) || strings.Contains(got, asks) {
		t.Fatal(got)
	}
	f.at(8, 10, 0)
	if got := f.run(0); len(got) != 0 {
		t.Fatal(got)
	}
	// No need to ask at an odd hour if the home knows.
	f.signal(t, "alarm", store.Asleep, 9, 0, 30)
	f.signal(t, "alarm", store.Awake, 9, 4, 30)
	if got := f.writes(t, 9, 4, 40, "early"); !strings.Contains(got, briefs) || strings.Contains(got, asks) {
		t.Fatal(got)
	}
	// Night mode left on: after some sleep it is morning anyway.
	f.signal(t, "alarm", store.Asleep, 10, 1, 0)
	if got := f.writes(t, 10, 9, 0, "hi"); !strings.Contains(got, briefs) {
		t.Fatal(got)
	}
}

func TestSignalsFromHomeAssistant(t *testing.T) {
	f := setup(t)
	state, up := "armed_night", true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !up {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		// Its clock runs ahead.
		_, _ = io.WriteString(w, `{"state":"`+state+`","last_changed":"2030-01-01T00:00:00Z"}`)
	}))
	defer srv.Close()
	var err error
	if f.Home, err = home.New(srv.URL, "k", "alarm_control_panel.a=armed_night", ""); err != nil {
		t.Fatal(err)
	}
	f.signal(t, "something no longer read", store.Away, 1, 0, 0)
	for _, state = range []string{"armed_night", "armed_night", "unavailable", "armed_night", "disarmed"} {
		f.now = f.now.Add(time.Minute)
		f.readSignals(t.Context())
	}
	got, err := f.Store.RecentSignals(10)
	if err != nil || len(got) != 3 || got[0].Name != store.Awake || !got[0].At.Equal(f.now) || got[1].Name != store.Asleep {
		t.Fatal(got, err)
	}
	f.send(t, "hi")
	if l := last(f.chat.seen[0]); !strings.Contains(l, "- awake since Mon 2027-06-07 12:05 (Home Assistant, alarm_control_panel.a)") || strings.Contains(l, "away") || strings.Contains(l, "out of date") {
		t.Fatal(l)
	}
	up = false
	f.readSignals(t.Context())
	f.send(t, "hi")
	if l := last(f.chat.seen[1]); !strings.Contains(l, "may be out of date") {
		t.Fatal(l)
	}
	if _, err := f.Forget(got[0].ID); err != nil {
		t.Fatal(err)
	}
	if left, _ := f.Store.RecentSignals(10); len(left) != 2 {
		t.Fatal(left)
	}
}
