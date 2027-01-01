package assistant

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/model"
	"tuesdaisy/internal/places"
	"tuesdaisy/internal/store"
)

func TestTownOf(t *testing.T) {
	for location, want := range map[string]string{
		"Inverness": "Inverness",
		"The Ivy, 12 Church Street, Inverness, IV1 1EA, United Kingdom": "Inverness, United Kingdom",
		"Rue Haute 14a, 1000 Brussels, Belgium":                         "Brussels, Belgium",
		"Town House\nInverness IV1 1JJ\nScotland":                       "Inverness, Scotland",
		"Room 3":                   "",
		"https://meet.example/abc": "",
		"":                         "",
	} {
		if got := townOf(location); got != want {
			t.Errorf("%q: %q, not %q", location, got, want)
		}
	}
}

// withTowns has a map of towns, and returns what it was asked.
func withTowns(t *testing.T, f *fixture) *[]string {
	t.Helper()
	asked := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		*asked = append(*asked, q)
		at := map[string]string{"Ghent": "3.72,51.05", "Merelbeke": "3.75,51.0", "Nairn": "-3.87,57.58", "Culloden": "-4.13,57.49", "Lisbon": "-9.14,38.72"}
		name, _, _ := strings.Cut(q, ",")
		found := `{"properties":{"name":"A shop","osm_value":"books"},"geometry":{"coordinates":[0,0]}}`
		if at[name] != "" {
			found += `,{"properties":{"name":"` + name + `","osm_value":"town"},"geometry":{"coordinates":[` + at[name] + `]}}`
		}
		_, _ = io.WriteString(w, `{"features":[`+found+`]}`)
	}))
	t.Cleanup(srv.Close)
	f.Places = places.New(srv.URL)
	return asked
}

func (f *fixture) eventAt(t *testing.T, id, title, location, start string) {
	t.Helper()
	e, err := checkEvent(store.Event{Calendar: "shared", Title: title, Location: location, Start: start}, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	e.ID, e.UID = id, id
	if _, err := f.Store.PutEvent(e); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) keep(t *testing.T, all ...store.Place) {
	t.Helper()
	for _, p := range all {
		if _, err := f.AddPlace(p); err != nil {
			t.Fatal(err)
		}
	}
}

var (
	leakeys = store.Place{Name: "Leakey's", Area: "Inverness", Lat: 57.48, Lon: -4.2287}
	graven  = store.Place{Name: "Gravensteen", Area: "Ghent", Lat: 51.057, Lon: 3.72}
)

// brief runs the one of a day and returns what the model was given.
func (f *fixture) brief(t *testing.T, day int) string {
	t.Helper()
	f.at(day, 10, 1)
	n := len(f.chat.seen)
	f.chat.then(say("Morning."))
	f.run(0)
	if len(f.chat.seen) == n {
		t.Fatal("no brief on day", day)
	}
	return last(f.chat.seen[n])
}

func TestTripInBrief(t *testing.T) {
	f := withBrief(t)
	asked := withTowns(t, f)
	f.do(t, "change_setting", `{"key":"home_town","value":"Ghent, Belgium"}`)
	gone := leakeys
	gone.Name, gone.Visited = "Old Mill", "2027-01-01"
	f.keep(t, leakeys, graven, gone, store.Place{Name: "Unpinned Cave", Area: "Culloden"})
	f.eventAt(t, "e1", "Dentist", "Kouter 5, 9000 Ghent, Belgium", "2027-06-08 15:00")
	f.eventAt(t, "e2", "Plumber", "Dorp 1, 9820 Merelbeke, Belgium", "2027-06-08 16:00")
	f.eventAt(t, "e3", "Battlefield", "Visitor Centre, Culloden, Scotland", "2027-06-11 11:00")
	if got := f.brief(t, 8); strings.Contains(got, "Leakey's") || strings.Contains(got, "Gravensteen") {
		t.Fatal("too early, or at home:", got)
	}
	if slices.ContainsFunc(*asked, func(q string) bool { return strings.Contains(q, "Kouter") || strings.Contains(q, "Dorp") }) {
		t.Fatal("more than the town went out:", *asked)
	}
	got := f.brief(t, 9)
	if !strings.Contains(got, "Leakey's, Inverness") || !strings.Contains(got, "about 6 km away") || !strings.Contains(got, "Unpinned Cave") || strings.Contains(got, "Old Mill") || strings.Contains(got, "Gravensteen") {
		t.Fatal(got)
	}
	if strings.Contains(got, "57.4") {
		t.Fatal("a position went to the model:", got)
	}
	for _, day := range []int{10, 11} {
		if got := f.brief(t, day); strings.Contains(got, "Leakey's") {
			t.Fatal("twice for one trip:", day, got)
		}
	}
	f.eventAt(t, "e4", "Back again", "Culloden, Scotland", "2027-06-20 11:00")
	for day := 12; day < 18; day++ {
		f.brief(t, day)
	}
	if got := f.brief(t, 18); !strings.Contains(got, "Leakey's") {
		t.Fatal("not for the next trip:", got)
	}
}

// Someone who lives in two places by turns is on a trip in neither.
func TestTwoHomes(t *testing.T) {
	f := withBrief(t)
	withTowns(t, f)
	f.do(t, "change_setting", `{"key":"home_town","value":"Ghent, Belgium; Nairn, Scotland"}`)
	f.keep(t, leakeys, graven)
	f.eventAt(t, "e1", "Plumber", "Dorp 1, 9820 Merelbeke, Belgium", "2027-06-08 16:00")
	f.eventAt(t, "e2", "Battlefield", "Visitor Centre, Culloden, Scotland", "2027-06-08 18:00")
	if got := f.brief(t, 8); strings.Contains(got, "Leakey's") || strings.Contains(got, "Gravensteen") {
		t.Fatal(got)
	}
}

// Without a home town nothing in the calendar but flights goes to the map.
func TestTripWithoutHome(t *testing.T) {
	f := withBrief(t)
	asked := withTowns(t, f)
	f.keep(t, leakeys, graven)
	f.eventAt(t, "e1", "Doctor", "Merelbeke, Belgium", "2027-06-08 15:00")
	f.eventAt(t, "e2", "Weekend in Inverness", "", "2027-06-10")
	got := f.brief(t, 8)
	if !strings.Contains(got, "Leakey's, Inverness") || strings.Contains(got, "Gravensteen") || strings.Contains(got, "km away") || len(*asked) != 0 {
		t.Fatal(got, *asked)
	}
	search := &trips{}
	flight := calendar.Event{Title: "ZQ123 BRU to LIS", Location: "Brussels (BRU)", Flight: calendar.Flight{Number: "ZQ123", ToCity: "Lisbon"}}
	if text, town := search.goal(flight); text != "Lisbon" || town != "Lisbon" {
		t.Fatal(text, town)
	}
}

// A brief that failed has not told anything, and a map that is down is no reason
// to go without one.
func TestTripWhenThingsFail(t *testing.T) {
	f := withBrief(t)
	f.Places = places.New("http://127.0.0.1:1")
	f.do(t, "change_setting", `{"key":"home_town","value":"Ghent"}`)
	f.keep(t, leakeys)
	f.eventAt(t, "e1", "Weekend", "Inverness, Scotland", "2027-06-09")
	f.at(8, 10, 1)
	n := len(f.chat.seen)
	f.chat.then(func(model.Request) (model.Message, error) { return model.Message{}, errors.New("down") })
	f.run(0)
	f.chat.then(say("Morning."))
	f.run(5 * time.Minute)
	if len(f.chat.seen) != n+2 || !strings.Contains(last(f.chat.seen[n+1]), "Leakey's") {
		t.Fatal(len(f.chat.seen)-n, last(f.chat.seen[len(f.chat.seen)-1]))
	}
}

func TestTripWhenTheyWriteFirst(t *testing.T) {
	f := withBrief(t)
	withTowns(t, f)
	f.keep(t, leakeys)
	f.eventAt(t, "e1", "Weekend", "Inverness", "2027-06-09")
	if got := f.writes(t, 8, 9, 0, "morning"); !strings.Contains(got, briefs) || !strings.Contains(got, "Leakey's") {
		t.Fatal(got)
	}
	if got := f.brief(t, 9); strings.Contains(got, "Leakey's") {
		t.Fatal("twice:", got)
	}
}

func TestHomeTown(t *testing.T) {
	f := setup(t)
	for value, want := range map[string]string{"Ghent,  Belgium": "is now Ghent, Belgium", "none": "is now " + notSet, " ; ": "is now " + notSet, "Ghent ;Nairobi, Kenya;": "is now Ghent; Nairobi, Kenya", "a;b;c;d": "at most", strings.Repeat("x", 101): "at most"} {
		if got := f.do(t, "change_setting", `{"key":"home_town","value":"`+value+`"}`); !strings.Contains(got, want) {
			t.Error(value, got)
		}
	}
}
