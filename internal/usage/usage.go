// Package usage counts the requests that go to each outside service.
package usage

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"slices"
	"time"

	"tuesdaisy/internal/store"
)

// Meter counts into the store.
type Meter struct {
	Store *store.Store
	Now   func() time.Time
}

type transport struct {
	meter   *Meter
	service string
	fine    []int
}

// Transport counts what goes through it under a service's name. The codes in
// fine are answers of that service that do not mean something is wrong.
func (m *Meter) Transport(service string, fine ...int) http.RoundTripper {
	return transport{m, service, fine}
}

// Note counts something that does not go over HTTP. The problem is in our own
// words, or empty.
func (m *Meter) Note(service, problem string) {
	if err := m.Store.CountRequest(service, m.Now(), problem == "", problem); err != nil {
		log.Printf("usage: %v", err)
	}
}

func (t transport) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := http.DefaultTransport.RoundTrip(req)
	now := t.meter.Now()
	problem := t.problem(res, err)
	ok := err == nil && problem == ""
	if err := t.meter.Store.CountRequest(t.service, now, ok, problem); err != nil {
		log.Printf("usage: %v", err)
	}
	return res, err
}

// problem says what went wrong in words of its own, as an address or an answer
// can hold a secret. It is empty if nothing did, or if we gave up ourselves.
func (t transport) problem(res *http.Response, err error) string {
	var slow net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return ""
	case errors.As(err, &slow) && slow.Timeout():
		return "took too long to answer"
	case err != nil:
		return "could not be reached"
	case res.StatusCode >= http.StatusBadRequest && !slices.Contains(t.fine, res.StatusCode):
		return fmt.Sprintf("answered %d %s", res.StatusCode, http.StatusText(res.StatusCode))
	}
	return ""
}
