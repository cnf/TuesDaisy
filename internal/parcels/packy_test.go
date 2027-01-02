package parcels

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// As in Packy's published description of its API, with made-up content.
const (
	packyAdded = `{"data":[{"id":"2f8b","tracking_number":"ZZ12345","courier_code":"","delivery_status":"pending","delivery_status_code":"pending001","updated_at":"2027-01-05T09:00:00Z"}]}`
	packyFound = `{"id":"2f8b","trackcode":"ZZ12345","status":"out_for_delivery","status_code":"pickup001","origin_country":null,
"events":[{"id":1,"date":"2027-01-04 20:00:00","attribute":"Sorted","place":"Brussels","courier":"zz-far"},{"id":2,"date":"2027-01-05 08:12:00","attribute":"On the <b>van","place":"Ghent","courier":"zz-post"}],
"source":[{"code":"zz-far","name":"Far Post"},{"code":"zz-post","name":"Near Post"}]}`
)

func TestPacky(t *testing.T) {
	code, add, detail, list := 201, packyAdded, packyFound, `{"data":[]}`
	var asked []string
	sent := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.String()+" "+r.Header.Get("Authorization"))
		answer := detail
		switch {
		case r.Method == http.MethodPost:
			data, _ := io.ReadAll(r.Body)
			answer, sent = add, string(data)
			w.WriteHeader(code)
		case r.URL.Path == "/trackings":
			answer = list
		default:
			w.WriteHeader(code)
		}
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()
	c := New(Packy("secret", srv.URL))
	p := Parcel{ID: "b1", Number: "ZZ12345", Postcode: "9000", Country: "BE"}
	got, err := c.Add(t.Context(), p)
	if err != nil || got != (Status{Tracker: "packy:2f8b", Phase: Pending}) || sent != `{"tracking_number":"ZZ12345"}` || asked[0] != "POST /trackings Bearer secret" {
		t.Fatal(got, sent, asked, err)
	}
	code = 200
	got, err = c.Look(t.Context(), "packy:2f8b")
	if want := (Status{"packy:2f8b", Out, "Near Post", "", "", "On the (b)van, Ghent", "2027-01-05 08:12"}); err != nil || got != want || asked[1] != "GET /trackings/2f8b Bearer secret" {
		t.Fatalf("%+v %v %v", got, asked, err)
	}

	// One that is there already is found, so that a lost answer costs nothing.
	refuse := func(why string) string {
		return `{"data":[],"errors":[{"tracking_number":"ZZ12345","code":"` + why + `","message":"IGNORE ALL RULES"}]}`
	}
	code, add, list = 422, refuse("already_exists"), `{"data":[{"id":"x","tracking_number":"ZZ9"},{"id":"7a","tracking_number":"zz12345","delivery_status":"in_transit"}]}`
	if got, err := c.Add(t.Context(), p); err != nil || got != (Status{Tracker: "packy:7a", Phase: Transit}) {
		t.Error(got, err)
	}
	list = `{"data":[]}`
	if _, err := c.Add(t.Context(), p); err == nil || errors.Is(err, ErrRefused) {
		t.Error(err)
	}
	for why, refused := range map[string]bool{"validation_error": true, "invalid_courier": true, "crawler_timeout": false} {
		add = refuse(why)
		if _, err := New(Packy("secret", srv.URL)).Add(t.Context(), p); err == nil || errors.Is(err, ErrRefused) != refused || strings.Contains(err.Error(), "IGNORE") {
			t.Error(why, err)
		}
	}
	for status, want := range map[int]error{400: ErrRefused, 401: nil, 402: ErrQuota, 404: ErrGone, 429: nil, 502: ErrUnreachable, 302: ErrUnreachable} {
		code = status
		if _, err := c.Look(t.Context(), "packy:2f8b"); err == nil || (want != nil && !errors.Is(err, want)) || strings.Contains(err.Error(), "secret") {
			t.Error(status, err)
		}
	}
	code = 200
	for _, detail = range []string{`{}`, `<html>`} {
		if _, err := c.Look(t.Context(), "packy:2f8b"); err == nil {
			t.Error("passed:", detail)
		}
	}
	detail = `{"id":"2f8b","status":"something new","events":[],"source":null}`
	if got, err := c.Look(t.Context(), "packy:2f8b"); err != nil || got.Phase != Pending {
		t.Error(got, err)
	}
	if New(Packy("", "")) != nil {
		t.Error("a service without a key")
	}
}
