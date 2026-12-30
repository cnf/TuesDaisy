package trains

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func ride(route, number, from, leaves, to, arrives, more string) string {
	return fmt.Sprintf(`{"mode":"REGIONAL_RAIL","displayName":"x","routeShortName":%q,"tripShortName":%q,"agencyName":"Rail <b>",`+
		`"from":{"name":%q,"tz":"Europe/Brussels","track":"5-6","departure":"2027-01-05T%s:00Z","scheduledDeparture":"2027-01-05T17:12:00Z"},`+
		`"to":{"name":%q,"tz":"Europe/London","arrival":"2027-01-05T%s:00Z"}%s}`, route, number, from, leaves, to, arrives, more)
}

func TestSearch(t *testing.T) {
	const walk = `{"mode":"WALK","from":{"name":"B"},"to":{"name":"B"}}`
	plan := `{"itineraries":[{"legs":[` + strings.Join([]string{
		// The same train, cut in two at the border.
		ride("Fast", "9560", "A", "17:17", "M", "17:50", "") + "," + ride("EC 9560", "9560", "M", "17:55", "B", "18:26", ""),
		ride("Fast", "9560", "A", "17:17", "B", "18:26", `,"realTime":true,"headsign":"Z <z>","intermediateStops":[{"name":"M","tz":"Europe/Brussels","arrival":"2027-01-05T17:49:00Z"}]`) + "," + walk,
		ride("Gone", "1", "A", "17:20", "B", "18:20", `,"cancelled":true`),
		ride("IC", "2", "A", "17:42", "M", "18:08", "") + "," + walk + "," + ride("IC", "3", "M", "18:10", "B", "19:16", ""),
		walk,
	}, `]},{"legs":[`) + `]}]}`
	var asked []string
	code := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path+" "+r.URL.Query().Get("time")+" "+r.URL.Query().Get("arriveBy"))
		if !strings.Contains(r.UserAgent(), "github.com/cnf/TuesDaisy") {
			t.Error("no contact:", r.UserAgent())
		}
		w.WriteHeader(code)
		switch {
		case r.URL.Path == "/v6/plan":
			_, _ = io.WriteString(w, plan)
		case r.URL.Query().Get("text") == "nowhere":
			_, _ = io.WriteString(w, `[{"id":"n","modes":["BUS"]}]`)
		default:
			_, _ = io.WriteString(w, `[{"id":"b","modes":["BUS"]},{"id":"s","name":"Station","tz":"Europe/London","modes":["BUS","REGIONAL_RAIL"]}]`)
		}
	}))
	defer srv.Close()
	c, err := New("transitous", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	found, err := c.Search(t.Context(), "A", "B", "2027-07-05 17:00", true)
	got := found.Journeys
	if err != nil || len(got) != 2 || found.From != "Station" || got[0].ID() == got[1].ID() {
		t.Fatalf("%+v %v", found, err)
	}
	if asked[2] != "/v6/plan 2027-07-05T16:00:00Z true" { // London, in summer
		t.Error(asked)
	}
	l := got[0].Legs[0]
	if len(got[0].Legs) != 1 || l.Train != "Fast 9560" || l.Operator != "Rail (b)" || l.Depart != "18:17" || l.PlannedDepart != "18:12" ||
		l.Arrive != "18:26" || l.PlannedArrive != "18:26" || !l.Live || l.Track != "5-6" || l.Toward != "Z (z)" || len(l.Stops) != 1 || l.Stops[0] != (Stop{"M", "18:49"}) || l.Date != "2027-01-05" {
		t.Errorf("%+v", l)
	}
	if len(got[1].Legs) != 2 || got[1].Legs[1].Live {
		t.Errorf("%+v", got[1])
	}
	for _, bad := range [][3]string{{"nowhere", "B", ""}, {"A", " ", ""}, {"A", "B", "tomorrow"}} {
		if _, err := c.Search(t.Context(), bad[0], bad[1], bad[2], false); err == nil {
			t.Error(bad)
		}
	}
	// What the next page repeats is not listed twice.
	plan = `{"itineraries":[{"legs":[` + ride("IC", "3", "A", "17:42", "B", "19:16", "") + `]},{"legs":[` + ride("IC", "5", "A", "18:42", "B", "20:16", "") + `]}],"nextPageCursor":"L2","previousPageCursor":"x"}`
	if _, err := c.More(t.Context(), found, true); err == nil {
		t.Error("there was no later page")
	}
	found.Earlier, found.Later = "E", "L"
	more, err := c.More(t.Context(), found, true)
	if err != nil || len(more.Journeys) != 3 || more.Later != "L2" || more.Earlier != "E" || asked[len(asked)-1] != "/v6/plan 2027-07-05T16:00:00Z true" {
		t.Errorf("%+v %v", more, err)
	}
	code = http.StatusInternalServerError
	if _, err := c.Search(t.Context(), "A", "B", "", false); err == nil {
		t.Error("an error passed")
	}
}

func TestOnlyWhenAskedFor(t *testing.T) {
	if c, err := New("", ""); c != nil || err != nil {
		t.Error(c, err)
	}
	if _, err := New("other", ""); err == nil {
		t.Error("an unknown service passed")
	}
}
