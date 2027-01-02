package parcels

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

const (
	ship24API = "https://api.ship24.com/public/v1"
	ship24ID  = "ship24"
)

type ship24 struct{ caller }

// Ship24 is the service of that name, or nil if there is no key. The address is
// only given by tests.
func Ship24(key, base string) Service {
	if key == "" {
		return nil
	}
	if base == "" {
		base = ship24API
	}
	return &ship24{newCaller(base, "Authorization", "Bearer "+key)}
}

func (s *ship24) id() string   { return ship24ID }
func (s *ship24) name() string { return "Ship24" }

func (s *ship24) add(ctx context.Context, p Parcel) (Status, error) {
	body, err := json.Marshal(struct {
		Number   string `json:"trackingNumber"`
		ID       string `json:"clientTrackerId,omitempty"`
		Postcode string `json:"destinationPostCode,omitempty"`
		Country  string `json:"destinationCountryCode,omitempty"`
	}{p.Number, p.ID, p.Postcode, p.Country})
	if err != nil {
		return Status{}, err
	}
	return s.ask(ctx, http.MethodPost, "/trackers/track", body)
}

func (s *ship24) look(ctx context.Context, tracker string) (Status, error) {
	return s.ask(ctx, http.MethodGet, "/trackers/"+url.PathEscape(tracker)+"/results", nil)
}

type ship24Answer struct {
	Data struct {
		Trackings []struct {
			Tracker struct {
				ID string `json:"trackerId"`
			} `json:"tracker"`
			Shipment struct {
				Milestone string `json:"statusMilestone"`
				Delivery  struct {
					Estimated string `json:"estimatedDeliveryDate"`
					Courier   struct {
						From string `json:"from"`
						To   string `json:"to"`
					} `json:"courierEstimatedDeliveryDate"`
				} `json:"delivery"`
			} `json:"shipment"`
			Events []struct { // newest first
				Status   string `json:"status"`
				Location string `json:"location"`
				At       string `json:"occurrenceDatetime"`
				Courier  string `json:"courierCode"`
			} `json:"events"`
		} `json:"trackings"`
	} `json:"data"`
}

func (a ship24Answer) status() (out Status, err error) {
	if len(a.Data.Trackings) == 0 || a.Data.Trackings[0].Tracker.ID == "" {
		return out, errNoParcel
	}
	one := a.Data.Trackings[0]
	out = Status{Tracker: one.Tracker.ID, Phase: ship24Phase(one.Shipment.Milestone)}
	due := one.Shipment.Delivery
	out.DueFrom, out.DueTo = moment(due.Courier.From), moment(due.Courier.To)
	if out.DueFrom == "" && out.DueTo == "" {
		// This one is in UTC, so its hour says little.
		day := moment(due.Estimated)
		out.DueTo = day[:min(len(day), len(time.DateOnly))]
	}
	if len(one.Events) > 0 {
		e := one.Events[0]
		out.Last, out.LastTime, out.Courier = happened(e.Status, e.Location), moment(e.At), short(e.Courier)
	}
	return out, nil
}

func ship24Phase(milestone string) string {
	switch milestone {
	case Announced, Transit, Out, Failed, Pickup, Delivered, Exception:
		return milestone
	}
	return Pending
}

func (s *ship24) ask(ctx context.Context, method, path string, body []byte) (Status, error) {
	var got ship24Answer
	status, err := s.call(ctx, method, path, body, &got)
	if err != nil {
		return Status{}, err
	}
	switch status {
	case http.StatusOK, http.StatusCreated:
		return got.status()
	case http.StatusBadRequest:
		return Status{}, ErrRefused
	case http.StatusUnauthorized:
		return Status{}, errors.New("it refused the key")
	case http.StatusForbidden:
		return Status{}, ErrQuota
	case http.StatusNotFound:
		return Status{}, ErrGone
	case http.StatusUnprocessableEntity:
		return Status{}, errors.New("the account has no 'Tracking API, per-shipment' plan; the free one will do")
	case http.StatusTooManyRequests:
		return Status{}, errBusy
	}
	return Status{}, fmt.Errorf("%w: it answered %d", ErrUnreachable, status)
}
