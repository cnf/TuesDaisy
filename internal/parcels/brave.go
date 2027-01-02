package parcels

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
)

const (
	braveAPI = "https://api.search.brave.com/res/v1/web"
	braveID  = "brave"
	maxLink  = 500
)

// brave only finds the courier of a number, with a link to its page. What it
// documents has no state of the parcel.
type brave struct {
	caller
	pause time.Duration // between its two requests
}

// Brave is the search engine of that name, or nil if there is no key. It belongs
// last, as it does not follow. The address is only given by tests.
func Brave(key, base string) Service {
	if key == "" {
		return nil
	}
	pause := time.Duration(0)
	if base == "" {
		base, pause = braveAPI, 1100*time.Millisecond // some plans take one a second
	}
	return &brave{newCaller(base, "X-Subscription-Token", key), pause}
}

func (s *brave) id() string   { return braveID }
func (s *brave) name() string { return "Brave" }
func (s *brave) onlyLinks()   {}

func (s *brave) look(context.Context, string) (Status, error) {
	return Status{}, errors.New("it does not follow parcels")
}

type braveMatch struct {
	Number  string `json:"tracking_number"`
	URL     string `json:"tracking_url"`
	Text    string `json:"description"`
	Courier struct {
		Name string `json:"name"`
	} `json:"courier"`
}

func (s *brave) add(ctx context.Context, p Parcel) (Status, error) {
	var hint struct {
		Rich struct {
			Hint struct {
				Key string `json:"callback_key"`
			} `json:"hint"`
		} `json:"rich"`
	}
	if err := s.ask(ctx, "/search?"+url.Values{"q": {p.Number}, "count": {"1"}, "enable_rich_callback": {"1"}}.Encode(), &hint); err != nil {
		return Status{}, err
	}
	if hint.Rich.Hint.Key == "" {
		return Status{}, errCourier
	}
	select {
	case <-ctx.Done():
		return Status{}, ctx.Err()
	case <-time.After(s.pause):
	}
	var got struct {
		Results []struct {
			// Left as it is, since other kinds of results have other forms.
			Tracker json.RawMessage `json:"packagetracker"`
		} `json:"results"`
	}
	if err := s.ask(ctx, "/rich?"+url.Values{"callback_key": {hint.Rich.Hint.Key}}.Encode(), &got); err != nil {
		return Status{}, err
	}
	for _, r := range got.Results {
		var found struct {
			Matched []braveMatch `json:"matched"`
		}
		if len(r.Tracker) == 0 || json.Unmarshal(r.Tracker, &found) != nil {
			continue
		}
		for _, m := range found.Matched {
			if link := webLink(m.URL); link != "" && bare(m.Number) == bare(p.Number) {
				return Status{Tracker: p.Number, Phase: Linked, Courier: short(m.Courier.Name), Last: short(m.Text), Link: link}, nil
			}
		}
	}
	return Status{}, errCourier
}

// bare is a number without what it may be written with.
func bare(number string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToUpper(r)
		}
		return -1
	}, number)
}

// webLink lets an address from outside through if it can only be a web page.
func webLink(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || len(raw) > maxLink {
		return ""
	}
	return u.String()
}

func (s *brave) ask(ctx context.Context, path string, into any) error {
	status, err := s.call(ctx, http.MethodGet, path, nil, into)
	if err != nil {
		return err
	}
	switch status {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusUnprocessableEntity:
		return errors.New("it refused the key")
	case http.StatusPaymentRequired:
		return ErrQuota
	case http.StatusTooManyRequests:
		return errBusy
	}
	return fmt.Errorf("%w: it answered %d", ErrUnreachable, status)
}
