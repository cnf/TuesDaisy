package parcels

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

const (
	packyAPI   = "https://api-gw.parceltracking.app/v1"
	packyID    = "packy"
	packyPage  = 100
	packyPages = 10 // looked through for a parcel that is there already
)

type packy struct {
	caller
	charged func()
}

// Packy is the service of that name, or nil if there is no key. The address is
// only given by tests.
func Packy(key, base string) Service {
	if key == "" {
		return nil
	}
	if base == "" {
		base = packyAPI
	}
	s := &packy{caller: newCaller(base, "Authorization", "Bearer "+key), charged: func() {}}
	s.also = http.StatusUnprocessableEntity // says why a parcel was not added
	return s
}

func (s *packy) id() string   { return packyID }
func (s *packy) name() string { return "Packy" }

func (s *packy) onCharge(tell func()) { s.charged = tell }

var errCourier = fmt.Errorf("%w: the courier is not recognised", ErrRefused)

type packySummary struct {
	ID     string `json:"id"`
	Number string `json:"tracking_number"`
	Status string `json:"delivery_status"`
}

type packyParcel struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Events []struct {
		At      string `json:"date"`
		Text    string `json:"attribute"`
		Place   string `json:"place"`
		Courier string `json:"courier"`
	} `json:"events"`
	Source []struct {
		Code string `json:"code"`
		Name string `json:"name"`
	} `json:"source"`
}

// known asks whether the courier of a number is recognised. That is free, while
// adding one that is not costs as much as a parcel.
func (s *packy) known(ctx context.Context, number string) error {
	body, err := json.Marshal(map[string]string{"tracking_number": number})
	if err != nil {
		return err
	}
	var got json.RawMessage
	if err := s.ask(ctx, http.MethodPost, "/courier-detections", body, &got); errors.Is(err, ErrGone) {
		return errCourier // its way to say so
	} else if err != nil {
		return err
	}
	var couriers []struct{}
	if err := json.Unmarshal(got, &couriers); err != nil || len(couriers) == 0 {
		return errCourier
	}
	return nil
}

// add registers a parcel, which is what the plan counts. What the couriers say
// comes in later. It takes no postcode.
func (s *packy) add(ctx context.Context, p Parcel) (Status, error) {
	if err := s.known(ctx, p.Number); err != nil {
		return Status{}, err
	}
	body, err := json.Marshal(map[string]string{"tracking_number": p.Number})
	if err != nil {
		return Status{}, err
	}
	var got struct {
		Data   []packySummary `json:"data"`
		Errors []struct {
			Code string `json:"code"`
		} `json:"errors"`
	}
	if err := s.ask(ctx, http.MethodPost, "/trackings", body, &got); err != nil {
		return Status{}, err
	}
	if len(got.Data) > 0 && got.Data[0].ID != "" {
		s.charged()
		return Status{Tracker: got.Data[0].ID, Phase: phase(got.Data[0].Status)}, nil
	}
	if len(got.Errors) == 0 {
		return Status{}, errNoParcel
	}
	switch got.Errors[0].Code {
	case "already_exists":
		return s.find(ctx, p.Number)
	case "validation_error":
		return Status{}, ErrRefused
	case "invalid_courier":
		s.charged() // also for this
		return Status{}, errCourier
	}
	return Status{}, errors.New("it could not add the parcel")
}

// find looks up a parcel that was added before, such as when the answer got lost.
func (s *packy) find(ctx context.Context, number string) (Status, error) {
	for page := 1; page <= packyPages; page++ {
		var got struct {
			Data []packySummary `json:"data"`
		}
		if err := s.ask(ctx, http.MethodGet, fmt.Sprintf("/trackings?page=%d&limit=%d", page, packyPage), nil, &got); err != nil {
			return Status{}, err
		}
		for _, one := range got.Data {
			if strings.EqualFold(one.Number, number) && one.ID != "" {
				return Status{Tracker: one.ID, Phase: phase(one.Status)}, nil
			}
		}
		if len(got.Data) == 0 {
			break
		}
	}
	return Status{}, errors.New("it has the parcel already, but does not list it")
}

func (s *packy) look(ctx context.Context, tracker string) (Status, error) {
	var got packyParcel
	if err := s.ask(ctx, http.MethodGet, "/trackings/"+url.PathEscape(tracker), nil, &got); err != nil {
		return Status{}, err
	}
	if got.ID == "" {
		return Status{}, errNoParcel
	}
	out := Status{Tracker: tracker, Phase: phase(got.Status)}
	if len(got.Events) == 0 {
		return out, nil
	}
	// The order is not documented. Of two at the same time the first one stays.
	last := got.Events[0]
	for _, e := range got.Events[1:] {
		if e.At > last.At {
			last = e
		}
	}
	out.Last, out.LastTime, out.Courier = happened(last.Text, last.Place), moment(last.At), short(last.Courier)
	for _, c := range got.Source {
		if c.Code == last.Courier && c.Name != "" {
			out.Courier = short(c.Name)
		}
	}
	return out, nil
}

func (s *packy) ask(ctx context.Context, method, path string, body []byte, into any) error {
	status, err := s.call(ctx, method, path, body, into)
	if err != nil {
		return err
	}
	switch status {
	case http.StatusOK, http.StatusCreated, http.StatusUnprocessableEntity:
		return nil
	case http.StatusBadRequest:
		return ErrRefused
	case http.StatusUnauthorized:
		return errors.New("it refused the key")
	case http.StatusPaymentRequired:
		return ErrQuota
	case http.StatusNotFound:
		return ErrGone
	case http.StatusTooManyRequests:
		return errBusy
	}
	return fmt.Errorf("%w: it answered %d", ErrUnreachable, status)
}
