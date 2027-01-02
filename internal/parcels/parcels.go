// Package parcels looks up how a parcel is doing, through Ship24.
package parcels

import (
	"bytes"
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
	service = "https://api.ship24.com/public/v1"
	timeout = 75 * time.Second // the first answer on a parcel can take a minute
	maxBody = 4 << 20
	maxText = 120
)

// Where a parcel can be. These are the service's own words.
const (
	Pending   = "pending" // nothing is known yet
	Announced = "info_received"
	Transit   = "in_transit"
	Out       = "out_for_delivery"
	Failed    = "failed_attempt"
	Pickup    = "available_for_pickup"
	Delivered = "delivered"
	Exception = "exception"
)

var (
	// ErrQuota means that no more parcels can be added for now.
	ErrQuota = errors.New("the parcels of this month's plan at Ship24 are used up")
	// ErrRefused means that the service does not take this parcel.
	ErrRefused = errors.New("Ship24 does not take that number")
	// ErrUnreachable means that there was no answer.
	ErrUnreachable = errors.New("Ship24 could not be reached")
	// ErrGone means that the service no longer has this parcel.
	ErrGone = errors.New("Ship24 no longer has it")
)

var (
	number   = regexp.MustCompile(`^[a-zA-Z0-9_/.-]{5,50}$`)
	postcode = regexp.MustCompile(`^[A-Za-z0-9 _./-]{1,32}$`)
	country  = regexp.MustCompile(`^[A-Z]{2}$`)
)

// Parcel is what the service needs to know of one.
type Parcel struct {
	ID       string // ours, so that adding it twice does not count twice
	Number   string
	Postcode string // where it goes, which some couriers ask for
	Country  string // two letters
}

// Clean checks and normalises a parcel.
func (p Parcel) Clean() (Parcel, error) {
	p.Number = strings.Join(strings.Fields(p.Number), "")
	p.Postcode, p.Country = strings.TrimSpace(p.Postcode), strings.ToUpper(strings.TrimSpace(p.Country))
	switch {
	case !number.MatchString(p.Number):
		return p, fmt.Errorf("%q is not a tracking number", p.Number)
	case p.Postcode != "" && !postcode.MatchString(p.Postcode):
		return p, fmt.Errorf("%q is not a postcode", p.Postcode)
	case p.Country != "" && !country.MatchString(p.Country):
		return p, fmt.Errorf("the country must be two letters, such as BE, not %q", p.Country)
	}
	return p, nil
}

// Status is how a parcel is doing.
type Status struct {
	Tracker  string // the service's ID, to ask again
	Phase    string
	Courier  string
	DueFrom  string // yyyy-mm-dd, with HH:MM if known, as local to where it goes
	DueTo    string
	Last     string // the courier's own words on the latest event
	LastTime string // as DueFrom
}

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

// Add has the service follow a parcel. This is what a plan counts.
func (c *Client) Add(ctx context.Context, p Parcel) (Status, error) {
	p, err := p.Clean()
	if err != nil {
		return Status{}, fmt.Errorf("%w: %w", ErrRefused, err)
	}
	body, err := json.Marshal(struct {
		Number   string `json:"trackingNumber"`
		ID       string `json:"clientTrackerId,omitempty"`
		Postcode string `json:"destinationPostCode,omitempty"`
		Country  string `json:"destinationCountryCode,omitempty"`
	}{p.Number, p.ID, p.Postcode, p.Country})
	if err != nil {
		return Status{}, err
	}
	return c.ask(ctx, http.MethodPost, "/trackers/track", body)
}

// Look asks how a parcel is doing that was added before. It costs nothing.
func (c *Client) Look(ctx context.Context, tracker string) (Status, error) {
	return c.ask(ctx, http.MethodGet, "/trackers/"+url.PathEscape(tracker)+"/results", nil)
}

type answer struct {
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

func (a answer) status() (out Status, err error) {
	if len(a.Data.Trackings) == 0 || a.Data.Trackings[0].Tracker.ID == "" {
		return out, errors.New("Ship24's answer has no parcel in it")
	}
	one := a.Data.Trackings[0]
	out = Status{Tracker: one.Tracker.ID, Phase: phase(one.Shipment.Milestone)}
	due := one.Shipment.Delivery
	out.DueFrom, out.DueTo = moment(due.Courier.From), moment(due.Courier.To)
	if out.DueFrom == "" && out.DueTo == "" {
		// This one is in UTC, so its hour says little.
		day := moment(due.Estimated)
		out.DueTo = day[:min(len(day), len(time.DateOnly))]
	}
	if len(one.Events) > 0 {
		e := one.Events[0]
		out.Last, out.LastTime, out.Courier = short(e.Status), moment(e.At), short(e.Courier)
		if where := short(e.Location); where != "" {
			out.Last = strings.TrimPrefix(out.Last+", "+where, ", ")
		}
	}
	return out, nil
}

func phase(milestone string) string {
	switch milestone {
	case Announced, Transit, Out, Failed, Pickup, Delivered, Exception:
		return milestone
	}
	return Pending
}

// moment reads a time as the clock there showed it, or gives "". A time at
// midnight, or one in UTC, only tells the day.
func moment(text string) string {
	if len(text) < len(time.DateOnly) {
		return ""
	}
	day := text[:len(time.DateOnly)]
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return ""
	}
	rest := strings.TrimPrefix(text[len(day):], "T")
	if len(rest) < 5 || strings.HasSuffix(rest, "Z") {
		return day
	}
	if _, err := time.Parse("15:04", rest[:5]); err != nil || rest[:5] == "00:00" {
		return day
	}
	return day + " " + rest[:5]
}

// short keeps text from outside to a line that cannot pose as markup.
func short(text string) string {
	text = strings.Join(strings.Fields(strings.NewReplacer("<", "(", ">", ")").Replace(text)), " ")
	if runes := []rune(text); len(runes) > maxText {
		text = string(runes[:maxText])
	}
	return text
}

func (c *Client) ask(ctx context.Context, method, path string, body []byte) (out Status, err error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return out, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if err := refusal(res); err != nil {
		return out, err
	}
	var got answer
	if err := json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(&got); err != nil {
		return out, fmt.Errorf("Ship24's answer: %w", err)
	}
	return got.status()
}

func refusal(res *http.Response) error {
	switch res.StatusCode {
	case http.StatusOK, http.StatusCreated:
		return nil
	case http.StatusBadRequest:
		return ErrRefused
	case http.StatusUnauthorized:
		return errors.New("Ship24 refused the key")
	case http.StatusForbidden:
		return ErrQuota
	case http.StatusNotFound:
		return ErrGone
	case http.StatusUnprocessableEntity:
		return errors.New("the Ship24 account has no 'per-shipment' plan; the free one will do")
	case http.StatusTooManyRequests:
		return errors.New("Ship24 wants fewer requests for now")
	}
	return fmt.Errorf("%w: it answered %s", ErrUnreachable, res.Status)
}
