// Package flights looks up how a flight is doing, through FlightByte.
package flights

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	service = "https://api.flightbyte.dev/v1"
	timeout = 20 * time.Second
	maxBody = 1 << 20
	maxText = 40
)

// ErrUnknown means the service has no such flight on that date. It only knows
// flights from a few days back to about two days ahead.
var ErrUnknown = errors.New("no such flight is known on that date; live details come about two days ahead")

var (
	number  = regexp.MustCompile(`^([A-Z][A-Z0-9]|[0-9][A-Z]|[A-Z]{3}) ?([0-9]{1,4}[A-Z]?)$`)
	airport = regexp.MustCompile(`^[A-Z]{3}$`)
)

// Client asks the service. A nil Client knows nothing.
type Client struct {
	key  string
	base string
	http http.Client
}

// New returns nil if there is no key. The address is only given by tests.
func New(key, base string) *Client {
	if key == "" {
		return nil
	}
	if base == "" {
		base = service
	}
	return &Client{key: key, base: base, http: http.Client{Timeout: timeout,
		// The key goes to the service and nowhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Use has another transport carry the requests.
func (c *Client) Use(t http.RoundTripper) {
	if c != nil {
		c.http.Transport = t
	}
}

// End is one end of a flight. Clock and Planned are local to the airport.
type End struct {
	Airport  string    `json:"airport"`
	City     string    `json:"city,omitempty"`
	At       time.Time `json:"at,omitzero"` // the best time known
	Clock    string    `json:"clock"`       // that time, as HH:MM
	Date     string    `json:"date"`
	Planned  string    `json:"planned"`
	Due      time.Time `json:"due,omitzero"` // the planned time
	Delay    int       `json:"delay"`        // minutes, below 0 if early
	Terminal string    `json:"terminal,omitempty"`
	Gate     string    `json:"gate,omitempty"`
	Belt     string    `json:"belt,omitempty"`
}

// Status is how a flight is doing.
type Status struct {
	Number    string    `json:"number"`
	Airline   string    `json:"airline,omitempty"`
	Phase     string    `json:"phase"`
	Cancelled bool      `json:"cancelled,omitempty"`
	Diverted  bool      `json:"diverted,omitempty"`
	From      End       `json:"from"`
	To        End       `json:"to"`
	Legs      []string  `json:"legs,omitempty"` // all of them, if the number flies several that day
	Checked   time.Time `json:"checked"`
}

// Left reports whether the plane has left the gate.
func (s Status) Left() bool {
	switch s.Phase {
	case "departed", "en_route", "landed", "arrived", "diverted", "redirected":
		return true
	}
	return false
}

type moment struct {
	UTC   time.Time `json:"utc"`
	Local string    `json:"local"`
}

func (m *moment) local() (date, clock string) {
	if m == nil {
		return "", ""
	}
	at, err := time.Parse("2006-01-02T15:04:05", m.Local)
	if err != nil {
		return "", ""
	}
	return at.Format(time.DateOnly), at.Format("15:04")
}

type endpoint struct {
	Airport struct {
		IATA string `json:"iata"`
		City string `json:"city"`
	} `json:"airport"`
	Terminal string             `json:"terminal"`
	Gate     string             `json:"gate"`
	Baggage  string             `json:"baggage"`
	Times    map[string]*moment `json:"times"`
	Delay    float64            `json:"delayMinutes"`
}

func (e endpoint) first(names ...string) *moment {
	for _, name := range names {
		if m := e.Times[name]; m != nil && !m.UTC.IsZero() {
			return m
		}
	}
	return nil
}

func (e endpoint) end() (out End, err error) {
	if !airport.MatchString(e.Airport.IATA) {
		return out, errors.New("the answer names no airport")
	}
	due := e.first("scheduledGate", "scheduledRunway")
	best := e.first("actualGate", "actualRunway", "estimatedGate", "estimatedRunway", "scheduledGate", "scheduledRunway")
	out = End{Airport: e.Airport.IATA, City: short(e.Airport.City), Terminal: short(e.Terminal), Gate: short(e.Gate), Belt: short(e.Baggage), Delay: int(e.Delay)}
	out.Date, out.Clock = best.local()
	_, out.Planned = due.local()
	if out.Clock == "" || out.Planned == "" {
		return out, errors.New("the answer has no times")
	}
	out.At, out.Due = best.UTC, due.UTC
	return out, nil
}

// short keeps text from outside to a few words that cannot pose as markup.
func short(text string) string {
	text = strings.Join(strings.Fields(strings.NewReplacer("<", "(", ">", ")").Replace(text)), " ")
	if runes := []rune(text); len(runes) > maxText {
		text = string(runes[:maxText])
	}
	return text
}

// Lookup asks for a flight by its number and the date it leaves, which is local
// to where it leaves from. From is that airport's code, or empty.
func (c *Client) Lookup(ctx context.Context, flight, date, from string) (Status, error) {
	m := number.FindStringSubmatch(strings.ToUpper(strings.TrimSpace(flight)))
	if m == nil {
		return Status{}, fmt.Errorf("%q is not a flight number, such as KL904", flight)
	}
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return Status{}, errors.New("the date must be yyyy-mm-dd")
	}
	address := c.base + "/flights/" + m[1] + "/" + m[2] + "/" + date
	if from = strings.ToUpper(strings.TrimSpace(from)); from != "" {
		if !airport.MatchString(from) {
			return Status{}, fmt.Errorf("%q is not an airport code, such as INV", from)
		}
		address += "?" + url.Values{"origin": {from}}.Encode()
	}
	var body answer
	if err := c.get(ctx, address, &body); err != nil {
		return Status{}, err
	}
	return body.status(m[1] + m[2])
}

type answer struct {
	Carrier struct {
		Name string `json:"name"`
	} `json:"carrier"`
	Departure endpoint `json:"departure"`
	Arrival   endpoint `json:"arrival"`
	Status    struct {
		Phase     string `json:"phase"`
		Cancelled bool   `json:"cancelled"`
		Diverted  bool   `json:"diverted"`
	} `json:"status"`
	Alternates []struct {
		From string `json:"departureIata"`
		To   string `json:"arrivalIata"`
	} `json:"alternates"`
	Fetched time.Time `json:"fetchedAt"`
}

func (a answer) status(flight string) (out Status, err error) {
	out = Status{Number: flight, Airline: short(a.Carrier.Name), Phase: short(a.Status.Phase), Checked: a.Fetched,
		Cancelled: a.Status.Cancelled || a.Status.Phase == "cancelled", Diverted: a.Status.Diverted}
	if out.From, err = a.Departure.end(); err != nil {
		return out, err
	}
	if out.To, err = a.Arrival.end(); err != nil {
		return out, err
	}
	if len(a.Alternates) > 1 {
		for _, l := range a.Alternates {
			out.Legs = append(out.Legs, short(l.From)+"-"+short(l.To))
		}
	}
	return out, nil
}

func (c *Client) get(ctx context.Context, address string, into any) (err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Api-Key", c.key)
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	switch res.StatusCode {
	case http.StatusOK:
		return json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(into)
	case http.StatusNotFound:
		return ErrUnknown
	case http.StatusUnauthorized, http.StatusForbidden:
		return errors.New("the flight service refused the key")
	case http.StatusTooManyRequests, http.StatusPaymentRequired:
		return errors.New("the flight service allows no more lookups for now")
	}
	return fmt.Errorf("the flight service answered %s", res.Status)
}
