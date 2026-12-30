package flights

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const sample = `{"status":{"phase":"scheduled","delayed":true,"cancelled":false,"diverted":false},
"carrier":{"iata":"ZQ","name":"Aurora <b>Air"},"fetchedAt":"2027-01-05T10:00:00.000Z",
"departure":{"gate":"4","terminal":null,"delayMinutes":40,"airport":{"iata":"INV","city":"Inverness"},
 "times":{"actualGate":null,"estimatedGate":{"utc":"2027-01-05T13:55:00.000Z","local":"2027-01-05T13:55:00.000"},"scheduledGate":{"utc":"2027-01-05T13:15:00.000Z","local":"2027-01-05T13:15:00.000"}}},
"arrival":{"baggage":"5","delayMinutes":35,"airport":{"iata":"AMS","city":"Amsterdam"},
 "times":{"estimatedGate":{"utc":"2027-01-05T15:25:00.000Z","local":"2027-01-05T16:25:00.000"},"scheduledGate":{"utc":"2027-01-05T14:50:00.000Z","local":"2027-01-05T15:50:00.000"}}},
"alternates":[{"departureIata":"INV","arrivalIata":"AMS"},{"departureIata":"AMS","arrivalIata":"OSL"}]}`

func TestLookup(t *testing.T) {
	code, body, asked := 200, sample, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.String() + " " + r.Header.Get("x-api-key")
		if code == http.StatusFound {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()
	c := New("secret", srv.URL)
	got, err := c.Lookup(t.Context(), " zq 904 ", "2027-01-05", "inv")
	if err != nil || asked != "/flights/ZQ/904/2027-01-05?origin=INV secret" {
		t.Fatal(asked, err)
	}
	if got.Number != "ZQ904" || got.Airline != "Aurora (b)Air" || got.From.Clock != "13:55" || got.From.Planned != "13:15" || got.From.Delay != 40 ||
		got.From.Gate != "4" || got.To.Clock != "16:25" || got.To.Belt != "5" || len(got.Legs) != 2 || got.Left() {
		t.Fatalf("%+v", got)
	}
	for flight, want := range map[string]string{"U21234": "/flights/U2/1234/", "3U8881": "/flights/3U/8881/", "KLM904": "/flights/KLM/904/"} {
		if _, err := c.Lookup(t.Context(), flight, "2027-01-05", ""); err != nil || !strings.HasPrefix(asked, want) {
			t.Error(flight, asked, err)
		}
	}
	asked = ""
	for _, bad := range [][3]string{{"../x", "2027-01-05", ""}, {"1234", "2027-01-05", ""}, {"ZQ1", "tomorrow", ""}, {"ZQ1", "2027-01-05", "Inverness"}} {
		if _, err := c.Lookup(t.Context(), bad[0], bad[1], bad[2]); err == nil || asked != "" {
			t.Error(bad, asked)
		}
	}
	code = 404
	if _, err := c.Lookup(t.Context(), "ZQ1", "2027-01-05", ""); !errors.Is(err, ErrUnknown) {
		t.Error(err)
	}
	for _, code = range []int{302, 401, 429, 502} {
		if _, err := c.Lookup(t.Context(), "ZQ1", "2027-01-05", ""); err == nil || strings.Contains(asked, "elsewhere") || strings.Contains(err.Error(), "secret") {
			t.Error(code, asked, err)
		}
	}
	code, body = 200, `{}`
	if _, err := c.Lookup(t.Context(), "ZQ1", "2027-01-05", ""); err == nil {
		t.Error("an empty answer passed")
	}
	if New("", "") != nil {
		t.Error("a client without a key")
	}
}
