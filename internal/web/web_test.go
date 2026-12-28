package web

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchAndFetch(t *testing.T) {
	var sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			if r.Header.Get("X-Subscription-Token") != "key" || r.URL.Query().Get("q") != "a & b" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = io.WriteString(w, `{"web":{"results":[{"title":"<strong>T</strong>","url":"https://x.test/","description":"d"}]}}`)
		case "/v2/scrape":
			body, _ := io.ReadAll(r.Body)
			sent = string(body)
			status := "200"
			if strings.Contains(sent, "missing") {
				status = "404"
			}
			_, _ = io.WriteString(w, `{"success":true,"data":{"markdown":"# hi","metadata":{"title":"Hi","statusCode":`+status+`}}}`)
		}
	}))
	defer srv.Close()
	c := &Client{BraveKey: "key", BraveURL: srv.URL + "/search", FirecrawlURL: srv.URL + "/"}
	hits, err := c.Search(context.Background(), "a & b")
	if err != nil || len(hits) != 1 || hits[0].Title != "T" {
		t.Fatal(hits, err)
	}
	page, err := c.Fetch(context.Background(), "https://x.test/p")
	if err != nil || page.Title != "Hi" || page.Text != "# hi" || !strings.Contains(sent, `"url":"https://x.test/p"`) {
		t.Fatal(page, err, sent)
	}
	if _, err := c.Fetch(context.Background(), "https://x.test/missing"); err == nil {
		t.Fatal("404 accepted")
	}
	c.BraveKey = "wrong"
	if _, err := c.Search(context.Background(), "a & b"); err == nil || strings.Contains(err.Error(), "wrong") {
		t.Fatal(err)
	}
	var none *Client
	if none.CanSearch() || none.CanFetch() {
		t.Fatal("nil client")
	}
}
