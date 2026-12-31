package assistant

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/places"
	"tuesdaisy/internal/store"
)

func withHere(t *testing.T, f *fixture) *[]string {
	t.Helper()
	asked := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, r.URL.Path+"?"+r.URL.RawQuery)
		found := ""
		if r.URL.Path == "/reverse" {
			found = feature("Inverness", "", "United Kingdom", "-4.2257,57.479")
		} else if strings.Contains(r.URL.Query().Get("q"), "Leakey") {
			found = feature("Leakey's", "Inverness", "United Kingdom", "-4.2287,57.4803")
		}
		_, _ = io.WriteString(w, `{"features":[`+found+`]}`)
	}))
	t.Cleanup(srv.Close)
	f.Places = places.New(srv.URL)
	return asked
}

func TestHere(t *testing.T) {
	f := setup(t)
	asked := withHere(t, f)
	f.keep(t, store.Place{Name: "Clava Cairns", Lat: 57.4731, Lon: -4.0737}, graven)
	if got := f.do(t, "place_list", `{"near":"here"}`); !strings.Contains(got, "not known") {
		t.Fatal(got)
	}
	if err := f.SetHere(91, 0); !errors.Is(err, ErrPlace) {
		t.Fatal(err)
	}
	if err := f.SetHere(57.480312, -4.228745); err != nil {
		t.Fatal(err)
	}
	got := f.do(t, "place_list", `{"near":"here"}`)
	if !strings.Contains(got, "Clava Cairns") || !strings.Contains(got, "9 km") || strings.Contains(got, "Gravensteen") || len(*asked) != 0 {
		t.Fatal(got, *asked)
	}
	if got := f.do(t, "town_here", `{}`); !strings.Contains(got, "Inverness, United Kingdom") {
		t.Fatal(got)
	}
	if q := (*asked)[0]; !strings.Contains(q, "lat=57.48&") || !strings.Contains(q, "lon=-4.23") {
		t.Fatal("not rounded:", q)
	}
	f.do(t, "place_add", `{"name":"Leakey's","here":true,"visited":"2027-06-07"}`)
	if p := f.place(t, "Leakey's"); p.Lat != 57.4803 || p.Area != "Inverness" {
		t.Fatal(p)
	}
	f.do(t, "place_add", `{"name":"Nice bench","here":true}`)
	if p := f.place(t, "Nice bench"); p.Lat != 57.480312 || p.Area != "Inverness" {
		t.Fatal(p)
	}
	if near, err := f.NearHere(); err != nil || len(near) != 3 || near[2].Name != "Clava Cairns" {
		t.Fatal(near, err)
	}
	for _, r := range f.chat.seen {
		for _, m := range r.Messages {
			if strings.Contains(m.Content, "57.4") || strings.Contains(m.Content, "4.22") {
				t.Fatal("a position went to the model:", m.Content)
			}
		}
	}
	f.now = f.now.Add(hereLasts + time.Minute)
	if _, err := f.NearHere(); !errors.Is(err, ErrNoHere) || f.hereLine() != "" {
		t.Fatal("still known:", err)
	}
}
