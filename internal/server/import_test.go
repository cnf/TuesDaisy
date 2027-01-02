package server

import (
	"strings"
	"testing"

	"tuesdaisy/internal/applemaps"
)

func TestImport(t *testing.T) {
	s, h := setup(t, &fake{}, 1000)
	s.Assistant.Apple = applemaps.New()
	// A guide "Trip" with one place, "Mill".
	const link = `{"link":"https://maps.apple.com/guides?user=CgRUcmlwEgYqBE1pbGw"}`
	for _, one := range []struct {
		path, body string
		code       int
		want       string
	}{
		{"/api/places/guide", link, 200, `"name":"Trip"`},
		{"/api/places/guide", `{"link":"https://example.org/"}`, 400, "Share"},
		{"/api/places/guide", `{"link":"https://maps.apple.com/place?coordinate=1,2&name=Mill"}`, 200, `"single":true`},
		{"/api/places/guide", `x`, 400, ""},
		{"/api/places/import", `{"guide":"Trip","item":{"name":"Mill","lat":0,"lon":0}}`, 200, `"added":true`},
		{"/api/places/import", `{"guide":"Trip","item":{"name":""}}`, 400, "name"},
	} {
		if w := do(h, "POST", one.path, one.body); w.Code != one.code || !strings.Contains(w.Body.String(), one.want) {
			t.Errorf("%s %s: %d %s", one.path, one.body, w.Code, w.Body)
		}
	}
}
