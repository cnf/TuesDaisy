package assistant

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"tuesdaisy/internal/applemaps"
	"tuesdaisy/internal/places"
	"tuesdaisy/internal/store"
)

type roundTrip func(*http.Request) string

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Status: "200 OK", Header: http.Header{}, Body: io.NopCloser(strings.NewReader(f(r))), Request: r}, nil
}

// The same guide can be imported twice at once, as from two tabs.
func TestImportTwiceAtOnce(t *testing.T) {
	f := setup(t)
	withHere(t, f)
	f.Apple = applemaps.New()
	f.Apple.Pause = 0
	f.Apple.Use(roundTrip(func(*http.Request) string {
		return `<meta property="place:location:latitude" content="57.4803"><meta property="place:location:longitude" content="-4.2286"><meta property="og:title" content="Leakey's">`
	}))
	var all sync.WaitGroup
	var added atomic.Int32
	for range 8 {
		all.Go(func() {
			_, isNew, err := f.ImportPlace(t.Context(), "Books", applemaps.Item{ID: "123"})
			if err != nil {
				t.Error(err)
			}
			if isNew {
				added.Add(1)
			}
		})
	}
	all.Wait()
	if kept, err := f.Store.Places(); err != nil || len(kept) != 1 || added.Load() != 1 {
		t.Fatal(len(kept), added.Load(), err)
	}
}

func TestImportPlace(t *testing.T) {
	f := setup(t)
	withHere(t, f)
	asked := 0
	f.Apple = applemaps.New()
	f.Apple.Pause = 0
	f.Apple.Use(roundTrip(func(*http.Request) string {
		asked++
		return `<meta property="place:location:latitude" content="57.4803"><meta property="place:location:longitude" content="-4.2286"><meta property="og:title" content="Leakey’s Bookshop">`
	}))
	item := applemaps.Item{ID: "123"}
	p, added, err := f.ImportPlace(t.Context(), "Books, old", item)
	if err != nil || !added || p.Area != "Inverness" || p.Tags != "Books old" || p.Link != "https://maps.apple.com/place?auid=123" {
		t.Fatal(p, added, err)
	}
	p.Notes = "mine"
	if _, err := f.ChangePlace(p.ID, p); err != nil {
		t.Fatal(err)
	}
	if again, added, err := f.ImportPlace(t.Context(), "Books", item); err != nil || added || again.Notes != "mine" || again.Tags != "Books old, Books" || asked != 1 {
		t.Fatal(again, added, err, asked)
	}
	if again, _, err := f.ImportPlace(t.Context(), "books", item); err != nil || again.Tags != "Books old, Books" || f.place(t, p.Name) != again {
		t.Fatal("the same tag twice, or not kept:", again, err)
	}
	// One that was added by hand, a few steps away.
	f.keep(t, store.Place{Name: "Nice bench", Lat: 57.49, Lon: -4.2})
	bench := applemaps.Item{Match: places.Match{Name: "nice Bench", Lat: 57.4901, Lon: -4.2001}}
	if _, added, err := f.ImportPlace(t.Context(), "", bench); err != nil || added {
		t.Fatal(added, err)
	}
	bench.Lat = 58
	if _, added, err := f.ImportPlace(t.Context(), "", bench); err != nil || !added {
		t.Fatal(added, err)
	}
	// One of which only the name is known.
	mill := applemaps.Item{Match: places.Match{Name: "Mill"}}
	for _, first := range []bool{true, false} {
		if _, added, err := f.ImportPlace(t.Context(), "", mill); err != nil || added != first {
			t.Fatal(first, added, err)
		}
	}
}
