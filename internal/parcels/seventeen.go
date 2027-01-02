package parcels

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

const (
	seventeenAPI = "https://api.17track.net/track/v2.4"
	seventeenID  = "17track"
)

// The service's codes for why it does not do something.
const (
	codeNeedsCountry = -18010018 // and postcode
	codeNeedsPost    = -18010019
	codeNeedsPhone   = -18010020
	codeNeedsDate    = -18010022
	codeThere        = -18019901 // registered before
	codeNotThere     = -18019902
	codeNoCarrier    = -18019903
	codeDayFull      = -18019907
	codeUsedUp       = -18019908
	codeNothingYet   = -18019909
	codeNotNow       = -18019911 // not for this carrier
)

type seventeen struct{ caller }

// SeventeenTrack is the service of that name, or nil if there is no key. The
// address is only given by tests.
func SeventeenTrack(key, base string) Service {
	if key == "" {
		return nil
	}
	if base == "" {
		base = seventeenAPI
	}
	return &seventeen{newCaller(base, "17token", key)}
}

func (s *seventeen) id() string   { return seventeenID }
func (s *seventeen) name() string { return "17TRACK" }

type seventeenItem struct {
	Number   string `json:"number"`
	Carrier  int    `json:"carrier,omitempty"`
	Postcode string `json:"destination_postal_code,omitempty"`
	Country  string `json:"destination_country,omitempty"`
}

type seventeenError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type seventeenParcel struct {
	Number  string `json:"number"`
	Carrier int    `json:"carrier"`
	Info    struct {
		Status struct {
			Status string `json:"status"`
		} `json:"latest_status"`
		Event struct {
			At          string `json:"time_iso"`
			Description string `json:"description"`
			Location    string `json:"location"`
		} `json:"latest_event"`
		Metrics struct {
			Due struct {
				From string `json:"from"`
				To   string `json:"to"`
			} `json:"estimated_delivery_date"`
		} `json:"time_metrics"`
		Tracking struct {
			Providers []struct {
				Provider struct {
					Name string `json:"name"`
				} `json:"provider"`
			} `json:"providers"`
		} `json:"tracking"`
	} `json:"track_info"`
}

// add registers a parcel, which is what the plan counts, and looks at once. What
// that finds can take some minutes to come in.
func (s *seventeen) add(ctx context.Context, p Parcel) (Status, error) {
	got, err := s.post(ctx, "/register", seventeenItem{Number: p.Number, Postcode: p.Postcode, Country: p.Country})
	var no seventeenError
	if err != nil && (!errors.As(err, &no) || no.Code != codeThere) {
		return Status{}, err
	}
	tracker := p.Number + "@" + strconv.Itoa(got.Carrier)
	out, err := s.look(ctx, tracker)
	if err != nil {
		// It is registered, so that must not get lost.
		return Status{Tracker: tracker, Phase: Pending}, nil
	}
	return out, nil
}

func (s *seventeen) look(ctx context.Context, tracker string) (Status, error) {
	number, code, _ := strings.Cut(tracker, "@")
	carrier, _ := strconv.Atoi(code) // without one it finds the only one there is
	got, err := s.post(ctx, "/gettrackinfo", seventeenItem{Number: number, Carrier: carrier})
	var no seventeenError
	if errors.As(err, &no) && no.Code == codeNothingYet {
		return Status{Tracker: tracker, Phase: Pending}, nil
	}
	if err != nil {
		return Status{}, err
	}
	out := Status{Tracker: tracker, Phase: seventeenPhase(got.Info.Status.Status)}
	out.DueFrom, out.DueTo = moment(got.Info.Metrics.Due.From), moment(got.Info.Metrics.Due.To)
	out.Last, out.LastTime = happened(got.Info.Event.Description, got.Info.Event.Location), moment(got.Info.Event.At)
	if all := got.Info.Tracking.Providers; len(all) > 0 {
		out.Courier = short(all[len(all)-1].Provider.Name)
	}
	return out, nil
}

func seventeenPhase(status string) string {
	switch status {
	case "InfoReceived":
		return Announced
	case "InTransit":
		return Transit
	case "OutForDelivery":
		return Out
	case "DeliveryFailure":
		return Failed
	case "AvailableForPickup":
		return Pickup
	case "Delivered":
		return Delivered
	case "Exception", "Expired": // the latter: under way for very long
		return Exception
	}
	return Pending
}

// Error says why in our words, as theirs are outside text.
func (e seventeenError) Error() string {
	switch e.Code {
	case codeNeedsCountry, codeNeedsPost:
		return "this courier needs the postcode and country it goes to"
	case codeNeedsPhone:
		return "this courier needs a phone number, which Daisy does not pass on"
	case codeNeedsDate:
		return "this courier needs the day it was sent, which Daisy does not pass on"
	case codeNoCarrier:
		return "the courier is not recognised"
	}
	return fmt.Sprintf("code %d", e.Code)
}

// Unwrap tells which kind it is.
func (e seventeenError) Unwrap() error {
	switch e.Code {
	case codeDayFull, codeUsedUp:
		return ErrQuota
	case codeNotThere:
		return ErrGone
	case codeNeedsCountry, codeNeedsPost, codeNeedsPhone, codeNeedsDate, codeNoCarrier, codeNotNow:
		return ErrRefused
	}
	return nil
}

func (s *seventeen) post(ctx context.Context, path string, item seventeenItem) (out seventeenParcel, err error) {
	body, err := json.Marshal([]seventeenItem{item})
	if err != nil {
		return out, err
	}
	var got struct {
		Code int `json:"code"`
		Data struct {
			Accepted []seventeenParcel `json:"accepted"`
			Rejected []struct {
				Error seventeenError `json:"error"`
			} `json:"rejected"`
			Errors []seventeenError `json:"errors"`
		} `json:"data"`
	}
	status, err := s.call(ctx, http.MethodPost, path, body, &got)
	switch {
	case err != nil:
		return out, err
	case status == http.StatusUnauthorized:
		return out, errors.New("it refused the key")
	case status == http.StatusTooManyRequests:
		return out, errBusy
	case status != http.StatusOK:
		return out, fmt.Errorf("%w: it answered %d", ErrUnreachable, status)
	case len(got.Data.Accepted) > 0:
		return got.Data.Accepted[0], nil
	case len(got.Data.Rejected) > 0:
		return out, kind(got.Data.Rejected[0].Error)
	case len(got.Data.Errors) > 0:
		return out, kind(got.Data.Errors[0])
	case got.Code != 0:
		return out, kind(seventeenError{Code: got.Code})
	}
	return out, errNoParcel
}

// kind puts what it comes down to before the detail.
func kind(e seventeenError) error {
	if is := e.Unwrap(); is != nil {
		return fmt.Errorf("%w: %w", is, e)
	}
	return e
}
