package parcels

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// stand is a made-up service that gives set answers.
type stand struct {
	called string
	err    error
	asked  int
}

func (s *stand) id() string            { return s.called }
func (s *stand) name() string          { return strings.ToUpper(s.called) }
func (s *stand) use(http.RoundTripper) {}

func (s *stand) add(context.Context, Parcel) (Status, error) {
	s.asked++
	return Status{Tracker: "r1", Phase: Transit}, s.err
}

func (s *stand) look(_ context.Context, tracker string) (Status, error) {
	s.asked++
	return Status{Tracker: tracker, Phase: Out}, s.err
}

func TestNextService(t *testing.T) {
	first, second := &stand{called: ship24ID}, &stand{called: "other"}
	c := New(first, nil, second)
	p := Parcel{Number: "ZZ12345"}
	if got, err := c.Add(t.Context(), p); err != nil || got.Tracker != "r1" || second.asked != 0 {
		t.Fatal("not the first:", got, err)
	}
	for i, no := range []error{ErrQuota, ErrRefused, errors.New("no plan")} {
		first.err = no
		if got, err := c.Add(t.Context(), Parcel{Number: fmt.Sprint("ZZ1234", i)}); err != nil || got.Tracker != "other:r1" {
			t.Error(first.err, got, err)
		}
	}
	// It may have taken it, so nobody else is asked.
	first.err, second.asked = fmt.Errorf("%w: it answered 502", ErrUnreachable), 0
	if _, err := c.Add(t.Context(), p); !errors.Is(err, ErrUnreachable) || second.asked != 0 {
		t.Error(err)
	}
	// If one will take it later, it is not given up on.
	first.err, second.err = ErrQuota, ErrRefused
	if _, err := c.Add(t.Context(), p); !errors.Is(err, ErrQuota) || errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "OTHER: ") {
		t.Error(err)
	}
	// Asking the one that refused again could cost a parcel each time.
	before := second.asked
	if _, err := c.Add(t.Context(), p); !errors.Is(err, ErrQuota) || second.asked != before {
		t.Error("asked again after a refusal:", err)
	}
	first.err = ErrRefused
	if _, err := c.Add(t.Context(), p); !errors.Is(err, ErrRefused) {
		t.Error(err)
	}
	// A parcel stays with the service that took it.
	first.asked, second.err = 0, nil
	if got, err := c.Look(t.Context(), "other:r1"); err != nil || got.Tracker != "other:r1" || first.asked != 0 {
		t.Error("asked the wrong one:", got, err)
	}
	if _, err := New(first).Look(t.Context(), "other:r1"); err == nil || first.asked != 0 {
		t.Error("another service was asked:", err)
	}
	if c.Names() != "SHIP24 or OTHER" || !c.Has("other") || New(Ship24("", "")) != nil || (*Client)(nil).Has(ship24ID) {
		t.Error("what is set up is wrong")
	}
}
