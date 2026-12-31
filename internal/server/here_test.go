package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tuesdaisy/internal/places"
)

func TestHere(t *testing.T) {
	s, h := setup(t, &fake{}, 1000)
	photon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"features":[{"properties":{"name":"Leakey's","city":"Inverness"},"geometry":{"coordinates":[-4.2,57.4]}}]}`)
	}))
	defer photon.Close()
	s.Assistant.Places = places.New(photon.URL)
	do(h, "POST", "/api/places", `{"name":"Old Mill","lat":57.41,"lon":-4.2}`)
	for _, one := range []struct {
		method, path, body string
		code               int
		want               string
	}{
		{"GET", "/api/here/spots", "", 409, "I'm here"},
		{"POST", "/api/here", `{"lat":57.4}`, 400, "lon"},
		{"POST", "/api/here", `{"lat":99,"lon":0}`, 400, "position"},
		{"POST", "/api/here", `{"lat":57.4,"lon":-4.2}`, 200, `"name":"Old Mill"`},
		{"GET", "/api/here/spots", "", 200, "Leakey's"},
		{"DELETE", "/api/here", "", 200, ""},
		{"GET", "/api/here/spots", "", 409, ""},
	} {
		if w := do(h, one.method, one.path, one.body); w.Code != one.code || !strings.Contains(w.Body.String(), one.want) {
			t.Errorf("%s %s %s: %d %s", one.method, one.path, one.body, w.Code, w.Body)
		}
	}
}
