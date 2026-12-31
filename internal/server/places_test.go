package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tuesdaisy/internal/places"
)

func TestPlaces(t *testing.T) {
	s, h := setup(t, &fake{}, 1000)
	if w := do(h, "GET", "/api/places/find?q=x", ""); w.Code != 502 {
		t.Fatal(w.Code, w.Body)
	}
	photon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"features":[{"properties":{"name":"Leakey's","city":"Inverness"},"geometry":{"coordinates":[-4.2,57.4]}}]}`)
	}))
	defer photon.Close()
	s.Assistant.Places = places.New(photon.URL)
	const leakeys = `{"name":" Leakey's ","area":"Inverness","lat":57.4,"lon":-4.2,"tags":"books, Books,, Scotland","notes":"old books\nand a stove"}`
	w := do(h, "POST", "/api/places", leakeys)
	var got struct{ Place struct{ ID, Tags string } }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 || got.Place.Tags != "books, Scotland" {
		t.Fatal(w.Code, w.Body, err)
	}
	path := "/api/places/" + got.Place.ID
	for _, one := range []struct {
		method, path, body string
		code               int
		want               string
	}{
		{"GET", "/api/places/find?q=leakeys", "", 200, `"lat":57.4`},
		{"GET", "/api/places/find?q=+", "", 400, ""},
		{"GET", "/api/places", "", 200, `old books\nand a stove`},
		{"POST", "/api/places", leakeys, 400, "already"},
		{"POST", "/api/places", `{"name":" "}`, 400, "name"},
		{"POST", "/api/places", `{"name":"x","link":"javascript:alert(1)"}`, 400, "https://"},
		{"POST", "/api/places", `{"name":"x","visited":"soon"}`, 400, "yyyy-mm-dd"},
		{"POST", "/api/places", `{"name":"x","lat":91}`, 400, "position"},
		{"POST", "/api/places", `nonsense`, 400, ""},
		{"PUT", path, `{"name":"Leakey's Bookshop","visited":"2027-01-02"}`, 200, `"visited":"2027-01-02"`},
		{"PUT", "/api/places/l0", `{"name":"x"}`, 404, ""},
		{"DELETE", "/api/places/l0", "", 404, ""},
		{"DELETE", path, "", 200, ""},
		{"GET", "/api/places", "", 200, `{"places":[]}`},
	} {
		if w := do(h, one.method, one.path, one.body); w.Code != one.code || !strings.Contains(w.Body.String(), one.want) {
			t.Errorf("%s %s %s: %d %s", one.method, one.path, one.body, w.Code, w.Body)
		}
	}
}
