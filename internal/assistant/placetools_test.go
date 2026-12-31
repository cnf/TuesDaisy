package assistant

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tuesdaisy/internal/places"
	"tuesdaisy/internal/store"
)

func feature(name, city, country, at string) string {
	return `{"properties":{"name":"` + name + `","city":"` + city + `","country":"` + country + `"},"geometry":{"coordinates":[` + at + `]}}`
}

// withMap has a map that knows a few places, and returns what it was asked.
func withMap(t *testing.T, f *fixture) *[]string {
	t.Helper()
	asked := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		*asked = append(*asked, q)
		found := ""
		switch {
		case strings.Contains(q, "Andrassy"):
			found = feature("Andrássy út", "Budapest", "Hungary", "19.06,47.51")
		case strings.Contains(q, "Leakey"):
			found = feature("Leakey's", "Inverness", "United Kingdom", "-4.2287,57.4803")
		case strings.Contains(q, "Clava"):
			found = feature("Balnuaran of Clava", "Culloden", "United Kingdom", "-4.0737,57.4731")
		case strings.HasPrefix(q, "Inverness"):
			found = feature("Inverness", "", "United Kingdom", "-4.2247,57.4778")
		case strings.Contains(q, "Gran"):
			found = feature("Grand Hotel", "Oslo", "Norway", "10.7,59.9")
		}
		_, _ = io.WriteString(w, `{"features":[`+found+`]}`)
	}))
	t.Cleanup(srv.Close)
	f.Places = places.New(srv.URL)
	return asked
}

func (f *fixture) place(t *testing.T, name string) store.Place {
	t.Helper()
	all, err := f.Store.Places()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range all {
		if p.Name == name {
			return p
		}
	}
	t.Fatal("not there:", name)
	return store.Place{}
}

func TestPlaceTools(t *testing.T) {
	f := setup(t)
	withMap(t, f)
	if got := f.do(t, "place_add", `{"name":"Andrassy Avenue","town":"Budapest","country":"Hungary","notes":"been before, wants to go again"}`); !strings.Contains(got, "pinned on the map at 'Andrássy út'") {
		t.Fatal(got)
	}
	p := f.place(t, "Andrassy Avenue")
	if p.Lat != 47.51 || p.Area != "Budapest" || p.Source == "" || p.Visited != "" {
		t.Fatal(p)
	}
	if got := f.do(t, "place_add", `{"name":"andrássy avenue","town":"Budapest"}`); !strings.Contains(got, "already") || !strings.Contains(got, p.ID) {
		t.Fatal(got)
	}
	// One that is not surely the same is not pinned, until she says which it is.
	if got := f.do(t, "place_add", `{"name":"Clava Cairns","town":"Inverness"}`); !strings.Contains(got, "not pinned") || !strings.Contains(got, "Balnuaran of Clava") {
		t.Fatal(got)
	}
	cairns := f.place(t, "Clava Cairns")
	if pinned(cairns) {
		t.Fatal(cairns)
	}
	if got := f.do(t, "place_change", `{"id":"`+cairns.ID+`","find":"Balnuaran of Clava","tags":"stones"}`); !strings.Contains(got, "changed") || !pinned(f.place(t, "Clava Cairns")) {
		t.Fatal(got)
	}
	f.do(t, "place_add", `{"name":"Leakey's","town":"Inverness","tags":"books"}`)
	if got := f.do(t, "place_add", `{"name":"Gran's bakery"}`); !strings.Contains(got, "not pinned") {
		t.Fatal(got)
	}
	got := f.do(t, "place_list", `{"near":"Inverness, Scotland"}`)
	if a, b := strings.Index(got, "Leakey's"), strings.Index(got, "Clava Cairns"); a < 0 || b < a || strings.Contains(got, "Budapest") || !strings.Contains(got, "9 km") {
		t.Fatal(got)
	}
	if got := f.do(t, "place_list", `{"query":"books INVERNESS"}`); !strings.Contains(got, "Leakey's") || strings.Contains(got, "Clava") {
		t.Fatal(got)
	}
	if got := f.do(t, "place_list", `{"near":"Atlantis"}`); !strings.Contains(got, "has no") {
		t.Fatal(got)
	}
	if got := f.writes(t, 8, 12, 0, "hi"); !strings.Contains(got, "4 to see: Hungary (1), United Kingdom (2), country not known (1)") {
		t.Fatal(got)
	}
	leakeys := f.place(t, "Leakey's").ID
	f.do(t, "place_change", `{"id":"`+leakeys+`","visited":"2027-06-08","tags":"none"}`)
	if got := f.do(t, "place_list", `{"status":"seen"}`); !strings.Contains(got, "been there on 2027-06-08") || strings.Contains(got, "tags") {
		t.Fatal(got)
	}
	for args, want := range map[string]string{
		`{"id":"l0","name":"x"}`:                      "no such place",
		`{"id":"` + leakeys + `"}`:                    "already",
		`{"id":"` + leakeys + `","name":"none"}`:      "needs a name",
		`{"id":"` + leakeys + `","visited":"Friday"}`: "yyyy-mm-dd",
	} {
		if got := f.do(t, "place_change", args); !strings.Contains(got, want) {
			t.Errorf("%s: %s", args, got)
		}
	}
}

func TestPlacesAfterTheWeb(t *testing.T) {
	f := setup(t)
	withWeb(t, f)
	withMap(t, f)
	f.do(t, "place_add", `{"name":"Leakey's","town":"Inverness"}`)
	if got := f.afterWeb(t, "place_add", `{"name":"Andrassy Avenue","town":"Budapest"}`); !strings.Contains(got, "approval") {
		t.Fatal(got)
	}
	p := f.proposals(t)[0]
	if !strings.HasPrefix(p.Text, "Keep the place: Andrassy Avenue") {
		t.Fatal(p.Text)
	}
	if err := f.Decide(p.ID, true); err != nil {
		t.Fatal(err)
	}
	f.place(t, "Andrassy Avenue")
	leakeys := f.place(t, "Leakey's")
	f.afterWeb(t, "place_change", `{"id":"`+leakeys.ID+`","notes":"closed"}`)
	waiting := f.proposals(t)[0]
	leakeys.Notes = "old books"
	if _, err := f.ChangePlace(leakeys.ID, leakeys); err != nil {
		t.Fatal(err)
	}
	if err := f.Decide(waiting.ID, true); !errors.Is(err, ErrOutdated) || f.place(t, "Leakey's").Notes != "old books" {
		t.Fatal(err)
	}
}

// The names are what the map gave for Andrassy Avenue on 2026-12-31.
func TestClosest(t *testing.T) {
	at := func(name string) places.Match {
		return places.Match{Name: name, Address: "Budapest, Hungary", Area: "Budapest"}
	}
	found := []places.Match{at("Budapest, including the Banks of the Danube, the Buda Castle Quarter and Andrássy Avenue"), at("Andrássy Avenue and the Underground")}
	if got := closest(found, "Andrassy Avenue", "Budapest"); got != 1 {
		t.Error(got)
	}
	if got := closest(found, "Andrassy Avenue", "Vienna"); got != -1 {
		t.Error("another town:", got)
	}
	if got := closest(found, "Castle Hotel", "Budapest"); got != -1 {
		t.Error("only vague words:", got)
	}
}

func TestPlacesSeen(t *testing.T) {
	f := setup(t)
	withMap(t, f)
	for _, p := range []store.Place{{Name: "Old Mill", Area: "Inverness", Visited: "2026-05-01"}, {Name: "New Cafe", Area: "Inverness", Visited: "2026-12-31"}, {Name: "Castle View", Area: "Inverness"}} {
		if _, err := f.AddPlace(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range []string{`{"query":"inverness"}`, `{"near":"Inverness"}`} {
		if got := f.do(t, "place_list", args); !strings.Contains(got, "Castle View") || strings.Contains(got, "Old Mill") || !strings.Contains(got, "2 more where they have been") {
			t.Error(args, got)
		}
	}
	got := f.do(t, "place_list", `{"near":"Inverness","status":"seen"}`)
	if a, b := strings.Index(got, "New Cafe"), strings.Index(got, "Old Mill"); a < 0 || b < a || strings.Contains(got, "Castle View") {
		t.Error("not the latest first:", got)
	}
	if got := f.do(t, "place_list", `{"status":"all"}`); !strings.Contains(got, "Castle View") || !strings.Contains(got, "Old Mill") {
		t.Error(got)
	}
}

// What was in a mail must not reach the map.
func TestMapClosedAfterMail(t *testing.T) {
	f := setup(t)
	asked := withMap(t, f)
	mailTurn := &turn{refs: map[string]string{}, readMail: true, readWeb: true}
	plan, err := f.planPlace(t.Context(), mailTurn, input{Name: "Leakey's"})
	if err != nil || !strings.Contains(plan.done, "closed after reading mail") {
		t.Fatal(plan, err)
	}
	if _, err := f.listPlaces(t.Context(), mailTurn, input{Near: "Inverness"}); err == nil || len(*asked) != 0 {
		t.Fatal(err, *asked)
	}
}

func TestForgetPlaceInChat(t *testing.T) {
	f := setup(t)
	withMap(t, f)
	f.do(t, "place_add", `{"name":"Leakey's","town":"Inverness"}`)
	f.chat.then(call("forget", args(`{"items":[%q]}`, f.place(t, "Leakey's").ID)), say("Gone."))
	if out := f.send(t, "forget that"); out.Forgot.Places != 1 {
		t.Fatal(out.Forgot)
	}
	if all, err := f.Store.Places(); err != nil || len(all) != 0 {
		t.Fatal(all, err)
	}
}

func TestCleanupSeesPlaces(t *testing.T) {
	f := setup(t)
	if _, err := f.AddPlace(store.Place{Name: "Leakey's", Area: "Inverness"}); err != nil {
		t.Fatal(err)
	}
	f.send(t, "hi")
	f.tidy.then(say(`{"add":[]}`))
	if _, err := f.Cleanup(t.Context(), "night"); err != nil {
		t.Fatal(err)
	}
	if got := last(f.tidy.seen[0]); !strings.Contains(got, "- Leakey's, Inverness") {
		t.Fatal(got)
	}
}
