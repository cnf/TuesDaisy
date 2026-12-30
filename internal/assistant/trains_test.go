package assistant

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/trains"
)

// withTrains sets up a made-up service with one train, and counts what it is asked.
func withTrains(t *testing.T, f *fixture, leaves time.Time) *int {
	t.Helper()
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.URL.Path != "/v6/plan" {
			_, _ = io.WriteString(w, `[{"id":"s","modes":["REGIONAL_RAIL"]}]`)
			return
		}
		_, _ = fmt.Fprintf(w, `{"itineraries":[{"legs":[{"mode":"LONG_DISTANCE","routeShortName":"Fast","tripShortName":"1","agencyName":"Rail","from":{"name":"Aa","departure":%q,"track":"4"},"to":{"name":"Bb","arrival":%q}}]}]}`,
			leaves.UTC().Format(time.RFC3339), leaves.Add(time.Hour).UTC().Format(time.RFC3339))
	}))
	t.Cleanup(srv.Close)
	var err error
	if f.Trains, err = trains.New("transitous", srv.URL); err != nil {
		t.Fatal(err)
	}
	return &asked
}

func TestTrainTicket(t *testing.T) {
	f := setup(t) // 2027-06-07 12:00
	if got := f.do(t, "train_search", `{"from":"A","to":"B"}`); !strings.Contains(got, "not set up") {
		t.Fatal(got)
	}
	leaves := time.Date(2027, 6, 13, 12, 5, 0, 0, time.Local)
	withTrains(t, f, leaves)
	got := f.do(t, "train_search", `{"from":"A","to":"B","start":"2027-06-13 12:00"}`)
	id := regexp.MustCompile(`j[0-9a-f]{6,}`).FindString(got)
	if !strings.Contains(got, "Fast 1, Rail: Aa 12:05 track 4 to Bb 13:05 (timetable)") || !strings.Contains(got, trains.Sources) || !strings.Contains(got, "Markdown table") || id == "" {
		t.Fatal(got)
	}
	if got := f.do(t, "show_card", `{"title":"x","until":"never","trip":"j0"}`); !strings.Contains(got, "search again") {
		t.Fatal(got)
	}
	// Nothing the model says about the times counts.
	if got := f.do(t, "show_card", `{"title":"wrong 99:99","until":"2027-06-07 13:00","text":"Window seat.","at":"2027-06-08 01:00","trip":"`+id+`"}`); !strings.HasPrefix(got, "on screen") {
		t.Fatal(got)
	}
	cards, err := f.Cards()
	if err != nil || len(cards) != 1 {
		t.Fatal(cards, err)
	}
	c := cards[0]
	if c.Title != "Aa to Bb, 2027-06-13" || c.Trip == nil || c.Trip.Legs[0].Train != "Fast 1" || !c.At.Equal(leaves) || !c.Expires.Equal(leaves.Add(2*time.Hour)) || c.URL != trains.Sources || c.Text != "Window seat." {
		t.Fatalf("%+v", c)
	}
	f.send(t, "hi")
	if l := last(f.chat.seen[len(f.chat.seen)-1]); !strings.Contains(l, "Aa to Bb, 2027-06-13: Window seat. 2027-06-13 Fast 1, Rail: Aa 12:05") {
		t.Fatal(l)
	}
	if _, err := f.Archive.Backup(f.now); err != nil {
		t.Fatal(err)
	}
	g := setup(t)
	if _, err := g.Archive.Restore(backupOf(t, f)); err != nil {
		t.Fatal(err)
	}
	if back, err := g.Cards(); err != nil || len(back) != 1 || back[0].Trip == nil || back[0].Trip.Legs[0].Track != "4" {
		t.Fatal(back, err)
	}
}

func TestNoTrainSearchOnItsOwn(t *testing.T) {
	f := setup(t)
	asked := withTrains(t, f, f.now.Add(time.Hour))
	f.chat.then(call("schedule", args(`{"kind":"check","text":"look","in_minutes":5}`)), say("ok"))
	f.send(t, "check the train later")
	f.chat.then(call("train_search", args(`{"from":"A","to":"B"}`)), say("could not"))
	f.run(5 * time.Minute)
	all := f.results()
	if *asked != 0 || !strings.Contains(all[len(all)-1], "only be looked up when the user asks") {
		t.Fatal(*asked, all)
	}
}
