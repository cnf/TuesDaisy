package parcels

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// As in Ship24's published description of its API, with made-up content.
const sample = `{"data":{"trackings":[{"tracker":{"trackerId":"26148317-7502","trackingNumber":"ZZ12345","isTracked":true},
"shipment":{"statusCode":null,"statusCategory":null,"statusMilestone":"out_for_delivery","delivery":{"estimatedDeliveryDate":"2027-01-05T18:00:00","courierEstimatedDeliveryDate":{"from":"2027-01-05T14:00:00","to":"2027-01-05T16:00:00+01:00"},"service":null},"recipient":null},
"events":[{"status":"On the <b>van","occurrenceDatetime":"2027-01-05T08:12:57","location":"Ghent","courierCode":"zz-post","statusMilestone":"out_for_delivery"},
{"status":"Sorted","occurrenceDatetime":"2027-01-04","location":null,"courierCode":null,"statusMilestone":"in_transit"}],"statistics":{}}]}}`

func TestClient(t *testing.T) {
	code, body, asked, sent := 201, sample, "", ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		asked, sent = r.Method+" "+r.URL.String()+" "+r.Header.Get("Authorization"), string(data)
		if code == http.StatusFound {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()
	c := New(Ship24("secret", srv.URL))
	got, err := c.Add(t.Context(), Parcel{ID: "b1", Number: " ZZ 12345 ", Postcode: "9000", Country: "be"})
	if err != nil || asked != "POST /trackers/track Bearer secret" || sent != `{"trackingNumber":"ZZ12345","clientTrackerId":"b1","destinationPostCode":"9000","destinationCountryCode":"BE"}` {
		t.Fatal(asked, sent, err)
	}
	if want := (Status{"26148317-7502", Out, "zz-post", "2027-01-05 14:00", "2027-01-05 16:00", "On the (b)van, Ghent", "2027-01-05 08:12", ""}); got != want {
		t.Fatalf("%+v", got)
	}
	code = 200
	if _, err := c.Look(t.Context(), "a/../b"); err != nil || asked != "GET /trackers/a%2F..%2Fb/results Bearer secret" {
		t.Fatal(asked, err)
	}
	asked = ""
	for _, bad := range []Parcel{{Number: "1234"}, {Number: "ZZ12345?x"}, {Number: "ZZ12345", Postcode: "<"}, {Number: "ZZ12345", Country: "Belgium"}} {
		if _, err := c.Add(t.Context(), bad); !errors.Is(err, ErrRefused) || asked != "" {
			t.Error(bad, asked, err)
		}
	}
	for status, want := range map[int]error{400: ErrRefused, 403: ErrQuota, 404: ErrGone, 500: ErrUnreachable, 302: ErrUnreachable, 401: nil, 422: nil, 429: nil} {
		code = status
		_, err := c.Look(t.Context(), "x")
		if err == nil || (want != nil && !errors.Is(err, want)) || strings.Contains(asked, "elsewhere") || strings.Contains(err.Error(), "secret") {
			t.Error(status, asked, err)
		}
	}
	for _, body = range []string{`{}`, `{"data":{"trackings":[]}}`, `<html>`} {
		code = 200
		if _, err := c.Look(t.Context(), "x"); err == nil {
			t.Error("passed:", body)
		}
	}
	// A parcel that nothing is known of.
	body = `{"data":{"trackings":[{"tracker":{"trackerId":"r"},"shipment":{"statusMilestone":"something new","delivery":{"estimatedDeliveryDate":null,"courierEstimatedDeliveryDate":null}},"events":[]}]}}`
	if got, err := c.Look(t.Context(), "r"); err != nil || got != (Status{Tracker: "r", Phase: Pending}) {
		t.Error(got, err)
	}
	if New(Ship24("", "")) != nil {
		t.Error("a client without a key")
	}
}

func TestUsage(t *testing.T) {
	asked := 0
	body := `{"data":{"quotas":[{"plan":{"type":"per-call"},"quota":{"limit":100,"used":9}},{"plan":{"name":"Free","type":"per-shipment"},"period":{"start":"2027-01-01T00:00:00.000Z","end":"2027-02-01T00:00:00.000Z"},"quota":{"limit":10,"used":3,"remaining":7},"overage":null}]}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.Method+r.URL.Path != "GET/quotas" {
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()
	c := New(Ship24("secret", srv.URL))
	for range 3 {
		if got, err := c.Usage(t.Context(), ship24ID); err != nil || got.Used != 3 || got.Limit != 10 || got.Until.Month() != 2 || asked != 1 {
			t.Fatal(got, asked, err)
		}
	}
	body = `{"data":{"quotas":[{"plan":{"type":"per-shipment"},"period":{"start":null,"end":null},"quota":{"limit":null,"used":3,"remaining":null}}]}}`
	if got, err := New(Ship24("secret", srv.URL)).Usage(t.Context(), ship24ID); err != nil || got != (Usage{Used: 3}) {
		t.Error(got, err)
	}
	body = `{"data":{"quotas":[]}}`
	if _, err := New(Ship24("secret", srv.URL)).Usage(t.Context(), ship24ID); err == nil {
		t.Error("no plan, and no error")
	}
}

func TestMoment(t *testing.T) {
	for text, want := range map[string]string{"": "", "soon": "", "2027-01-05": "2027-01-05", "2027-01-05T00:00:00": "2027-01-05", "2027-01-05T10:12:57.000Z": "2027-01-05", "2027-01-05T10:12:57+02:00": "2027-01-05 10:12", "2027-01-05 10:12:57": "2027-01-05 10:12", "2027-13-05T10:12": ""} {
		if got := moment(text); got != want {
			t.Errorf("%q: %q, not %q", text, got, want)
		}
	}
}
