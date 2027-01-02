package parcels

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
)

var (
	errBusy     = errors.New("it wants fewer requests for now")
	errNoParcel = errors.New("its answer has no parcel in it")
	errCourier  = fmt.Errorf("%w: the courier is not recognised", ErrRefused)
)

// Service follows parcels. Trackers are its own.
type Service interface {
	id() string
	name() string
	add(ctx context.Context, p Parcel) (Status, error)
	look(ctx context.Context, tracker string) (Status, error)
	use(t http.RoundTripper)
}

// linking is a service that only finds the courier's page.
type linking interface{ onlyLinks() }

func follows(s Service) bool {
	_, only := s.(linking)
	return !only
}

// Client asks the services, the first one first. A nil Client has none.
type Client struct {
	services []Service

	mu      sync.Mutex
	refused map[string]error // by service and number, until a restart

	usageMu sync.Mutex
	seen    map[string]usageSeen
}

// New returns nil if all services are nil.
func New(services ...Service) *Client {
	services = slices.DeleteFunc(services, func(s Service) bool { return s == nil })
	if len(services) == 0 {
		return nil
	}
	return &Client{services: services, refused: map[string]error{}, seen: map[string]usageSeen{}}
}

// Use has other transports carry the requests, by the ID of the service.
func (c *Client) Use(transport func(id string) http.RoundTripper) {
	if c == nil {
		return
	}
	for _, s := range c.services {
		s.use(transport(s.id()))
	}
}

// Has reports whether the service with that ID is set up.
func (c *Client) Has(id string) bool {
	return c != nil && slices.ContainsFunc(c.services, func(s Service) bool { return s.id() == id })
}

// Named is a service that is set up.
type Named struct{ ID, Name string }

// Services lists them, the first one first.
func (c *Client) Services() (out []Named) {
	for _, s := range c.services {
		out = append(out, Named{s.id(), s.name()})
	}
	return out
}

// Names says who can get to see a parcel's number.
func (c *Client) Names() string {
	var out []string
	for _, s := range c.services {
		out = append(out, s.name())
	}
	return strings.Join(out, " or ")
}

// refusals is why no service took a parcel. It counts as what is, which decides
// whether trying again makes sense.
type refusals struct {
	text string
	is   error
}

func (r refusals) Error() string { return r.text }
func (r refusals) Unwrap() error { return r.is }

// Follows reports whether any service follows parcels, rather than only link to
// the courier.
func (c *Client) Follows() bool { return slices.ContainsFunc(c.services, follows) }

// OnlyLink reports whether a tracker is of a parcel that no service follows.
func OnlyLink(tracker string) bool { return strings.HasPrefix(tracker, braveID+":") }

// Add has a service follow a parcel, which its plan counts, or else finds the
// courier's page.
func (c *Client) Add(ctx context.Context, p Parcel) (Status, error) {
	return c.offer(ctx, p, c.services)
}

// Follow is Add with only the services that follow.
func (c *Client) Follow(ctx context.Context, p Parcel) (Status, error) {
	return c.offer(ctx, p, slices.DeleteFunc(slices.Clone(c.services), func(s Service) bool { return !follows(s) }))
}

// offer asks the next service only if one says no, not if it cannot be reached, as
// it may have taken the parcel.
func (c *Client) offer(ctx context.Context, p Parcel, services []Service) (Status, error) {
	p, err := p.Clean()
	if err != nil {
		return Status{}, fmt.Errorf("%w: %w", ErrRefused, err)
	}
	no := refusals{}
	for _, s := range services {
		got, err := c.try(ctx, s, p)
		if err == nil {
			got.Tracker = mark(s, got.Tracker)
			return got, nil
		}
		if errors.Is(err, ErrUnreachable) {
			return Status{}, fmt.Errorf("%s: %w", s.name(), err)
		}
		no.text = strings.TrimPrefix(no.text+"; "+s.name()+": "+err.Error(), "; ")
		// One that may take it later counts for more than one that never will.
		if no.is == nil || errors.Is(no.is, ErrRefused) {
			no.is = err
		}
	}
	if no.is == nil {
		return Status{}, errors.New("no service follows parcels")
	}
	return Status{}, no
}

// try adds a parcel, unless the service has refused it before: asking again can
// cost as much as a parcel does.
func (c *Client) try(ctx context.Context, s Service, p Parcel) (Status, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := s.id() + " " + p.Number + " " + p.Postcode + " " + p.Country
	if err := c.refused[key]; err != nil {
		return Status{}, err
	}
	got, err := s.add(ctx, p)
	if errors.Is(err, ErrRefused) {
		c.refused[key] = err
	}
	return got, err
}

// mark has a tracker say which service it is of. Ship24's are bare.
func mark(s Service, tracker string) string {
	if s.id() == ship24ID {
		return tracker
	}
	return s.id() + ":" + tracker
}

// Look asks how a parcel is doing that was added before. It costs nothing.
func (c *Client) Look(ctx context.Context, tracker string) (Status, error) {
	id, own, marked := strings.Cut(tracker, ":")
	if !marked {
		id, own = ship24ID, tracker
	}
	for _, s := range c.services {
		if s.id() != id {
			continue
		}
		got, err := s.look(ctx, own)
		if err != nil {
			return Status{}, fmt.Errorf("%s: %w", s.name(), err)
		}
		got.Tracker = mark(s, got.Tracker)
		return got, nil
	}
	return Status{}, fmt.Errorf("the service that follows it, %s, is no longer set up", id)
}

// caller sends requests with a key.
type caller struct {
	base, header, key string
	also              int // a status besides the good ones whose answer is read
	http              http.Client
}

func newCaller(base, header, key string) caller {
	return caller{base: base, header: header, key: key, http: http.Client{Timeout: timeout,
		// The key goes to the service and nowhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (c *caller) use(t http.RoundTripper) { c.http.Transport = t }

// call decodes an answer that went well or has the status also, and else returns
// only its status.
func (c *caller) call(ctx context.Context, method, path string, body []byte, into any) (status int, err error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set(c.header, c.key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusCreated && res.StatusCode != c.also {
		return res.StatusCode, nil
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(into); err != nil {
		return res.StatusCode, fmt.Errorf("its answer: %w", err)
	}
	return res.StatusCode, nil
}
