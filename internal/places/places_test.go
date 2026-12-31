package places

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

const answer = `{"features":[
{"properties":{"osm_value":"books","name":"Leakey's","street":"Church Street","city":"Inverness","country":"United Kingdom","postcode":"IV1 1EY"},"geometry":{"coordinates":[-4.2286717,57.4802821]}},
{"properties":{"osm_value":"yes","housenumber":"14","street":"High Street","county":"Highland"},"geometry":{"coordinates":[-4,57]}},
{"properties":{"osm_value":"x"},"geometry":{"coordinates":[1,2]}},
{"properties":{"name":"nowhere"},"geometry":{"coordinates":[]}}]}`

func TestFind(t *testing.T) {
	status, body := http.StatusOK, answer
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") != "leakey's & co" || r.Header.Get("User-Agent") != agent {
			t.Error(r.URL, r.Header)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()
	c := New(srv.URL)
	got, err := c.Find(t.Context(), "leakey's & co")
	if err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
	if want := (Match{"Leakey's", "books", "Church Street, IV1 1EY Inverness, United Kingdom", "Inverness", "United Kingdom", 57.4802821, -4.2286717}); got[0] != want {
		t.Fatal(got[0])
	}
	if got[1].Name != "High Street 14" || got[1].Kind != "" || got[1].Area != "Highland" {
		t.Fatal(got[1])
	}
	body = "nonsense"
	if _, err := c.Find(t.Context(), "leakey's & co"); err == nil {
		t.Fatal("nonsense is accepted")
	}
	status = http.StatusTooManyRequests
	if _, err := c.Find(t.Context(), "leakey's & co"); err == nil {
		t.Fatal("a refusal is accepted")
	}
	c = nil
	if _, err := c.Find(t.Context(), "x"); err == nil {
		t.Fatal("found without a client")
	}
}

func TestTown(t *testing.T) {
	near, towns := "", ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		found := near
		if r.URL.Query().Get("layer") == "city" {
			found = towns
		}
		_, _ = io.WriteString(w, `{"features":[`+found+`]}`)
	}))
	defer srv.Close()
	c := New(srv.URL)
	const stein = `{"properties":{"name":"Stein","country":"Germany"},"geometry":{"coordinates":[11,49]}}`
	for _, one := range []struct{ near, towns, want string }{
		// A postcode without a town, and a house without a name.
		{`{"properties":{"name":"90439","county":"X"}},{"properties":{"city":"Nuremberg","country":"Germany"}}`, stein, "Nuremberg"},
		{`{"properties":{"name":"a hill","county":"X"}}`, stein, "Stein"},
		{"", "", ""},
	} {
		near, towns = one.near, one.towns
		got, ok, err := c.Town(t.Context(), 49.45, 11.05)
		if err != nil || ok != (one.want != "") || got.Name != one.want {
			t.Error(one, got, ok, err)
		}
	}
}
