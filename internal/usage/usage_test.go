package usage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"tuesdaisy/internal/store"
)

func TestMeter(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	now := time.Date(2027, 5, 31, 23, 0, 0, 0, time.Local)
	code := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
	defer srv.Close()
	m := &Meter{Store: db, Now: func() time.Time { return now }}
	c := http.Client{Transport: m.Transport("a", 404)}
	get := func(ctx context.Context, address string) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			t.Fatal(err)
		}
		if res, err := c.Do(req); err == nil {
			_ = res.Body.Close()
		}
	}
	look := func() store.Usage {
		t.Helper()
		all, _, err := db.Usage(now)
		if err != nil {
			t.Fatal(err)
		}
		return all["a"]
	}
	get(t.Context(), srv.URL)
	now = now.Add(2 * time.Hour) // a new day and month
	code = 404
	get(t.Context(), srv.URL)
	if u := look(); u.Today != 1 || u.Month != 1 || u.Failed != 0 || !u.OK.Equal(now) || u.Problem != "" {
		t.Fatalf("%+v", u)
	}
	now = now.Add(24 * time.Hour)
	code = 502
	get(t.Context(), srv.URL+"/?key=secret")
	if u := look(); u.Today != 1 || u.Month != 2 || u.Failed != 1 || !u.Bad.Equal(now) || u.Problem != "answered 502 Bad Gateway" {
		t.Fatalf("%+v", u)
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	get(stopped, srv.URL)
	if u := look(); u.Month != 3 || u.Failed != 1 {
		t.Fatalf("giving up counts as a failure: %+v", u)
	}
	srv.Close()
	get(t.Context(), srv.URL+"/?key=secret")
	if u := look(); u.Problem != "could not be reached" || u.Failed != 2 {
		t.Fatalf("%+v", u)
	}
	_, since, err := db.Usage(now)
	if err != nil || since != "2027-05-31" {
		t.Fatal(since, err)
	}
	now = now.AddDate(2, 0, 0)
	get(t.Context(), srv.URL)
	if _, since, _ := db.Usage(now); since != now.Format(time.DateOnly) {
		t.Fatal("old days are kept:", since)
	}
}
