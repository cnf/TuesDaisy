package server

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// Services that know more than their number of requests.
const (
	PushService   = "push"
	FlightService = "flightbyte"
)

// Service is an outside service, set up or not. None of it may be a secret.
type Service struct {
	ID        string `json:"id"` // what its requests are counted under
	Name      string `json:"name"`
	Logo      string `json:"logo,omitempty"` // of who offers it, if its logo may be there
	For       string `json:"for"`
	On        bool   `json:"on"`
	Detail    string `json:"detail,omitempty"`
	Dashboard string `json:"dashboard,omitempty"`
	Setting   string `json:"setting,omitempty"` // variable that sets it up
	Where     string `json:"where,omitempty"`   // or how to do so on the page
	Guide     string `json:"guide,omitempty"`   // address of how to set it up
	Website   string `json:"website,omitempty"` // of who offers it, to sign up
	Uncounted bool   `json:"uncounted,omitempty"`
}

type serviceState struct {
	Service
	Today     int       `json:"today"`
	Month     int       `json:"month"`
	Failed    int       `json:"failed"` // this month
	LastOK    time.Time `json:"last_ok,omitzero"`
	LastBad   time.Time `json:"last_failed,omitzero"`
	Problem   string    `json:"problem,omitempty"`
	Allowance string    `json:"allowance,omitempty"`
}

func (s *Server) services(w http.ResponseWriter, r *http.Request) {
	used, since, err := s.Store.Usage(time.Now())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out := []serviceState{}
	for _, one := range s.Services() {
		u := used[one.ID]
		state := serviceState{Service: one, Today: u.Today, Month: u.Month, Failed: u.Failed, LastOK: u.OK, LastBad: u.Bad, Problem: u.Problem}
		if err := s.more(r.Context(), &state); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		out = append(out, state)
	}
	reply(w, http.StatusOK, map[string]any{"services": out, "since": since})
}

// more adds what only some services have.
func (s *Server) more(ctx context.Context, state *serviceState) (err error) {
	switch {
	case state.ID == PushService:
		devices, err := s.Store.Subscriptions()
		state.On, state.Detail = len(devices) > 0, fmt.Sprintf("devices: %d", len(devices))
		return err
	case s.Assistant.Parcels.Counts(state.ID):
		state.Allowance, err = s.Assistant.ParcelCredits(ctx, state.ID)
		return err
	case state.ID == FlightService && state.On:
		used, limit, err := s.Assistant.FlightLookups()
		state.Allowance = fmt.Sprintf("%d of %d free lookups used this month", used, limit)
		return err
	}
	return nil
}
