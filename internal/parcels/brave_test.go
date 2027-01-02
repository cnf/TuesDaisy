package parcels

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// As in Brave's published description of its API, with made-up content.
const braveFound = `{"type":"rich","results":[{"type":"rich","subtype":"calculator","packagetracker":null},{"type":"rich","subtype":"packagetracker","packagetracker":{"matched":[
{"tracking_number":"OTHER","tracking_url":"https://other.test/","courier":{"name":"Other"}},
{"tracking_number":"ZZ 12345","tracking_url":"https://post.test/track?id=ZZ12345","description":"On <b>its way","courier":{"name":"Near Post","service":"x","code":"zz","domain":"post.test"}}]}}]}`

func TestBrave(t *testing.T) {
	code, hint, rich := 200, `{"rich":{"type":"rich","hint":{"vertical":"packagetracker","callback_key":"abc"}}}`, braveFound
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.String()+" "+r.Header.Get("X-Subscription-Token"))
		w.WriteHeader(code)
		if r.URL.Path == "/search" {
			_, _ = io.WriteString(w, hint)
			return
		}
		_, _ = io.WriteString(w, rich)
	}))
	defer srv.Close()
	fresh := func() *Client { return New(Brave("secret", srv.URL)) }
	p := Parcel{Number: "ZZ12345", Postcode: "9000"}
	got, err := fresh().Add(t.Context(), p)
	if want := (Status{Tracker: "brave:ZZ12345", Phase: Linked, Courier: "Near Post", Last: "On (b)its way", Link: "https://post.test/track?id=ZZ12345"}); err != nil || got != want {
		t.Fatalf("%+v %v", got, err)
	}
	if strings.Join(asked, ",") != "/search?count=1&enable_rich_callback=1&q=ZZ12345 secret,/rich?callback_key=abc secret" || !OnlyLink(got.Tracker) {
		t.Fatal(asked)
	}
	for _, rich = range []string{`{"results":[]}`, strings.ReplaceAll(braveFound, "https://post", "javascript://post"), strings.ReplaceAll(braveFound, "ZZ 12345", "ZZ 99"), `{"results":[{"packagetracker":"x"}]}`} {
		if got, err := fresh().Add(t.Context(), p); !errors.Is(err, ErrRefused) {
			t.Error(rich, got, err)
		}
	}
	hint = `{"web":{"results":[]}}`
	before := len(asked)
	if _, err := fresh().Add(t.Context(), p); !errors.Is(err, ErrRefused) || len(asked) != before+1 {
		t.Error(err, asked)
	}
	for status, want := range map[int]error{401: nil, 402: ErrQuota, 422: nil, 429: nil, 500: ErrUnreachable} {
		code = status
		if _, err := fresh().Add(t.Context(), p); err == nil || errors.Is(err, ErrRefused) || (want != nil && !errors.Is(err, want)) || strings.Contains(err.Error(), "secret") {
			t.Error(status, err)
		}
	}
	if New(Brave("", "")) != nil || fresh().Follows() || fresh().Counts(braveID) {
		t.Error("what it can do is wrong")
	}
}

// One that is only linked can be followed once a service takes it.
func TestFollowLater(t *testing.T) {
	first, last := &stand{called: ship24ID, err: ErrQuota}, Brave("k", "http://127.0.0.1:0")
	c := New(first, last)
	if _, err := c.Follow(t.Context(), Parcel{Number: "ZZ12345"}); !errors.Is(err, ErrQuota) || strings.Contains(err.Error(), "Brave") {
		t.Error("asked the one that only links:", err)
	}
	first.err = nil
	if got, err := c.Follow(t.Context(), Parcel{Number: "ZZ12345"}); err != nil || OnlyLink(got.Tracker) || !c.Follows() {
		t.Error(got, err)
	}
}
