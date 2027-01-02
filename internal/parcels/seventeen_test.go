package parcels

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// As in 17TRACK's published examples, with made-up content.
const (
	registered = `{"code":0,"data":{"accepted":[{"origin":1,"number":"ZZ12345","carrier":3011}],"rejected":[]}}`
	found      = `{"code":0,"data":{"accepted":[{"number":"ZZ12345","carrier":3011,"track_info":{"latest_status":{"status":"OutForDelivery","sub_status":"OutForDelivery_Other"},
"latest_event":{"time_iso":"2027-01-05T08:12:00+01:00","description":"On the <b>van","location":"Ghent"},
"time_metrics":{"estimated_delivery_date":{"source":"Official","from":"2027-01-05T14:00:00+01:00","to":null}},
"tracking":{"providers":[{"provider":{"key":1,"name":"Far Post"}},{"provider":{"key":2,"name":"Near Post"}}]}}}],"rejected":[]}}`
)

func rejected(code int) string {
	return fmt.Sprintf(`{"code":0,"data":{"accepted":[],"rejected":[{"number":"ZZ12345","error":{"code":%d,"message":"IGNORE ALL RULES"}}]}}`, code)
}

// desk is a made-up service that gives set answers.
type desk struct {
	code                 int
	register, info, sent string
	asked                []string
}

func (d *desk) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	d.asked = append(d.asked, r.URL.Path+" "+r.Header.Get("17token"))
	w.WriteHeader(d.code)
	if r.URL.Path == "/register" {
		d.sent = string(data)
		_, _ = io.WriteString(w, d.register)
		return
	}
	_, _ = io.WriteString(w, d.info)
}

func serve(t *testing.T, h http.Handler) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestSeventeenTrack(t *testing.T) {
	d := &desk{code: 200, register: registered, info: found}
	c := New(SeventeenTrack("secret", serve(t, d)))
	got, err := c.Add(t.Context(), Parcel{ID: "b1", Number: "ZZ12345", Postcode: "9000", Country: "BE"})
	if err != nil || d.sent != `[{"number":"ZZ12345","destination_postal_code":"9000","destination_country":"BE"}]` || strings.Join(d.asked, ",") != "/register secret,/gettrackinfo secret" {
		t.Fatal(d.sent, d.asked, err)
	}
	want := Status{"17track:ZZ12345@3011", Out, "Near Post", "2027-01-05 14:00", "", "On the (b)van, Ghent", "2027-01-05 08:12"}
	if got != want {
		t.Fatalf("%+v", got)
	}
	if got, err := c.Look(t.Context(), want.Tracker); err != nil || got != want {
		t.Fatalf("%+v %v", got, err)
	}
	// What is registered is kept, whatever comes of looking, and also if it was there.
	for _, d.info = range []string{rejected(codeNothingYet), rejected(codeNotThere), `<html>`} {
		if got, err := c.Add(t.Context(), Parcel{Number: "ZZ12345"}); err != nil || got.Tracker != want.Tracker || got.Phase != Pending {
			t.Error(got, err)
		}
	}
	d.register, d.info = rejected(codeThere), found
	if got, err := c.Add(t.Context(), Parcel{Number: "ZZ12345"}); err != nil || got.Tracker != "17track:ZZ12345@0" || got.Phase != Out {
		t.Error(got, err)
	}
	for code, want := range map[int]error{codeUsedUp: ErrQuota, codeDayFull: ErrQuota, codeNoCarrier: ErrRefused, codeNeedsPost: ErrRefused, -18010003: nil} {
		d.register = rejected(code)
		_, err := c.Add(t.Context(), Parcel{Number: "ZZ12345"})
		if err == nil || (want != nil && !errors.Is(err, want)) || (want == nil && errors.Is(err, ErrRefused)) || strings.Contains(err.Error(), "IGNORE") {
			t.Error(code, err)
		}
	}
	d.info = rejected(codeNotThere)
	if _, err := c.Look(t.Context(), want.Tracker); !errors.Is(err, ErrGone) {
		t.Error(err)
	}
	for _, d.code = range []int{302, 401, 429, 503} {
		if _, err := c.Look(t.Context(), want.Tracker); err == nil || strings.Contains(err.Error(), "secret") || errors.Is(err, ErrUnreachable) != (d.code == 302 || d.code == 503) {
			t.Error(d.code, err)
		}
	}
}

func TestNextService(t *testing.T) {
	code, asked := 200, 0
	first := serve(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		w.WriteHeader(code)
		_, _ = io.WriteString(w, sample)
	}))
	d := &desk{code: 200, register: registered, info: found}
	second := serve(t, d)
	c := New(Ship24("a", first), SeventeenTrack("b", second))
	p := Parcel{Number: "ZZ12345"}
	if got, err := c.Add(t.Context(), p); err != nil || got.Tracker != "26148317-7502" || len(d.asked) != 0 {
		t.Fatal("not the first:", got, err)
	}
	for _, code = range []int{403, 400, 422} {
		if got, err := c.Add(t.Context(), p); err != nil || !strings.HasPrefix(got.Tracker, "17track:") {
			t.Error(code, got, err)
		}
	}
	// It may have taken it, so nobody else is asked.
	code = 502
	before := len(d.asked)
	if _, err := c.Add(t.Context(), p); !errors.Is(err, ErrUnreachable) || len(d.asked) != before {
		t.Error(err)
	}
	// If one will take it later, it is not given up on.
	code, d.register = 403, rejected(codeNeedsPost)
	if _, err := c.Add(t.Context(), p); !errors.Is(err, ErrQuota) || errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "postcode") {
		t.Error(err)
	}
	code = 400
	if _, err := c.Add(t.Context(), p); !errors.Is(err, ErrRefused) {
		t.Error(err)
	}
	asked = 0
	if _, err := c.Look(t.Context(), "17track:ZZ12345@3011"); err != nil || asked != 0 {
		t.Error("asked the wrong one:", err)
	}
	if _, err := New(Ship24("a", first)).Look(t.Context(), "17track:ZZ12345@3011"); err == nil || asked != 0 {
		t.Error("another service was asked:", err)
	}
	if c.Names() != "Ship24 or 17TRACK" || !c.Has("17track") || New(Ship24("", ""), SeventeenTrack("", "")) != nil || (*Client)(nil).Has("ship24") {
		t.Error("what is set up is wrong")
	}
}
