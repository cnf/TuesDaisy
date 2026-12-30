package assistant

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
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
		at := leaves.Add(map[string]time.Duration{"E": -time.Hour, "L": time.Hour}[r.URL.Query().Get("pageCursor")])
		_, _ = fmt.Fprintf(w, `{"previousPageCursor":"E","nextPageCursor":"L","itineraries":[{"legs":[{"mode":"LONG_DISTANCE","routeShortName":"Fast","tripShortName":"1","agencyName":"Rail","from":{"name":"Aa","departure":%q,"track":"4"},"to":{"name":"Bb","arrival":%q}}]}]}`,
			at.UTC().Format(time.RFC3339), at.Add(time.Hour).UTC().Format(time.RFC3339))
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
	if !strings.Contains(got, "Fast 1, Rail: Aa 12:05 track 4 to Bb 13:05 (timetable)") || !strings.Contains(got, "Do not list them again") || id == "" {
		t.Fatal(got)
	}
	if got := f.do(t, "show_card", `{"title":"x","until":"never","trip":"j0"}`); !strings.Contains(got, "ask again") {
		t.Fatal(got)
	}
	// Nothing the model says about the times counts.
	if got := f.do(t, "show_card", `{"title":"wrong 99:99","until":"2027-06-07 13:00","text":"Window seat.","at":"2027-06-08 01:00","trip":"`+id+`"}`); !strings.HasPrefix(got, "on screen") {
		t.Fatal(got)
	}
	if c, err := f.Choice(); c != nil || err != nil {
		t.Fatal("still to pick from", c, err)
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

func TestPickATrain(t *testing.T) {
	f := setup(t)
	asked := withTrains(t, f, f.now.Add(5*time.Hour))
	search := func() Exchange {
		f.chat.then(call("train_search", args(`{"from":"A","to":"B"}`)), say("Take the first."))
		return f.send(t, "trains?")
	}
	look := func() *Choice {
		t.Helper()
		c, err := f.Choice()
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	search()
	c := look()
	if c == nil || len(c.Options) != 1 || c.Title != "A → B" || !c.Earlier || !c.Later {
		t.Fatalf("%+v", c)
	}
	f.send(t, "hi")
	if l := last(f.chat.seen[len(f.chat.seen)-1]); !strings.Contains(l, "to pick from") || !strings.Contains(l, c.Options[0].ID) {
		t.Fatal(l)
	}
	for _, later := range []bool{true, false} {
		if err := f.More(t.Context(), c.ID, later); err != nil {
			t.Fatal(err)
		}
	}
	if c = look(); len(c.Options) != 3 {
		t.Fatalf("%+v", c.Options)
	}
	// Three of the assistant's cards do not stop the user.
	f.show(t, `{"title":"a","until":"2027-06-07 18:00"}`, `{"title":"b","until":"2027-06-07 18:00"}`, `{"title":"c","until":"2027-06-07 18:00"}`)
	before, found := *asked, c.AsOf
	f.now = f.now.Add(4*time.Hour + 30*time.Minute) // the first has left
	first := c.Options[0].ID
	if c = look(); len(c.Options) != 2 {
		t.Fatalf("%+v", c.Options)
	}
	if err := f.Pick(first); !errors.Is(err, ErrNoChoice) {
		t.Fatal(err)
	}
	if err := f.Pick(c.Options[1].ID); err != nil {
		t.Fatal(err)
	}
	cards, err := f.Cards()
	i := slices.IndexFunc(cards, func(c Card) bool { return c.Trip != nil })
	if err != nil || i < 0 || cards[i].Trip.ID() != c.Options[1].ID || !cards[i].AsOf.Equal(found) || *asked != before {
		t.Fatalf("%+v %v", cards, err)
	}
	if look() != nil || !errors.Is(f.More(t.Context(), c.ID, true), ErrNoChoice) {
		t.Fatal("still there")
	}
}

func TestChoiceGoesAway(t *testing.T) {
	f := setup(t)
	withTrains(t, f, f.now.Add(5*time.Hour))
	search := func() Exchange {
		f.chat.then(call("train_search", args(`{"from":"A","to":"B"}`)), say("ok"))
		return f.send(t, "trains?")
	}
	gone := func(why string) {
		t.Helper()
		if c, err := f.Choice(); c != nil || err != nil {
			t.Error(why, c, err)
		}
	}
	search()
	c, err := f.Choice()
	if err != nil || c == nil {
		t.Fatal(c, err)
	}
	if err := f.Dismiss(c.ID); err != nil {
		t.Fatal(err)
	}
	gone("dismissed")
	out := search()
	if _, err := f.Forget(out.User.ID); err != nil {
		t.Fatal(err)
	}
	gone("forgotten")
	if left, _ := f.Store.Choice(); left.ID != "" {
		t.Error("forgotten, but kept")
	}
	search()
	f.now = f.now.Add(6 * time.Hour)
	gone("left")
}

func TestSuggestATrain(t *testing.T) {
	f := setup(t)
	withTrains(t, f, f.now.Add(5*time.Hour))
	f.do(t, "train_search", `{"from":"A","to":"B"}`)
	c, err := f.Choice()
	if err != nil || c == nil || c.Suggested != "" {
		t.Fatal(c, err)
	}
	if got := f.do(t, "suggest_option", `{"id":"j0"}`); !strings.HasPrefix(got, "error: ") {
		t.Fatal(got)
	}
	id := c.Options[0].ID
	if got := f.do(t, "suggest_option", `{"id":"`+id+`"}`); got != "marked as your pick" {
		t.Fatal(got)
	}
	// Looking further keeps the mark, and marking does not pick.
	if err := f.More(t.Context(), c.ID, true); err != nil {
		t.Fatal(err)
	}
	if c, err = f.Choice(); err != nil || len(c.Options) != 2 || c.Suggested != id || !strings.Contains(c.lines(), "(your pick)") {
		t.Fatalf("%+v %v", c, err)
	}
	if got := f.titles(t); got != "" {
		t.Fatal(got)
	}
	// A pick that has left is no longer one.
	f.now = f.now.Add(5 * time.Hour)
	if c, err = f.Choice(); err != nil || len(c.Options) != 1 || c.Suggested != "" {
		t.Fatalf("%+v %v", c, err)
	}
}
