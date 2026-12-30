// Package home reads chosen entities from Home Assistant. It only ever reads.
package home

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"tuesdaisy/internal/store"
)

const (
	timeout = 10 * time.Second
	maxBody = 1 << 20
)

var entityID = regexp.MustCompile(`^[a-z0-9_]+\.[a-z0-9_]+$`)

// between are states that say nothing about whether the user sleeps: an alarm
// on its way to another state, or something that cannot be read.
var between = []string{"", "unknown", "unavailable", "arming", "pending", "triggered", "disarming"}

type watched struct {
	entity string
	asleep string // the state that means asleep; empty for a person
}

// Client reads one Home Assistant. A nil Client has nothing to read.
type Client struct {
	base    string
	token   string
	watched []watched
	http    http.Client
}

// New takes the address and an access token, the entities that tell whether the
// user sleeps as "entity=state" (comma separated, the state meaning asleep), and
// a person to follow, if any. It returns nil if nothing is set.
func New(address, token, sleep, person string) (*Client, error) {
	if address == "" && token == "" && sleep == "" && person == "" {
		return nil, nil
	}
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("the address must start with http:// or https://")
	}
	if token == "" {
		return nil, errors.New("an access token is needed")
	}
	list, err := parseWatched(sleep, person)
	if err != nil {
		return nil, err
	}
	c := &Client{base: strings.TrimSuffix(address, "/"), token: token, watched: list}
	c.http = http.Client{Timeout: timeout,
		// The token goes to the address given and nowhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return c, nil
}

// Use has another transport carry the requests.
func (c *Client) Use(t http.RoundTripper) {
	if c != nil {
		c.http.Transport = t
	}
}

func parseWatched(sleep, person string) (out []watched, err error) {
	for pair := range strings.SplitSeq(sleep, ",") {
		if pair = strings.TrimSpace(pair); pair == "" {
			continue
		}
		entity, state, _ := strings.Cut(pair, "=")
		if state == "" {
			return nil, fmt.Errorf("%q must be entity=state", pair)
		}
		out = append(out, watched{entity, state})
	}
	if person != "" {
		out = append(out, watched{entity: person})
	}
	if len(out) == 0 {
		return nil, errors.New("no entity to read is given")
	}
	for _, w := range out {
		if !entityID.MatchString(w.entity) {
			return nil, fmt.Errorf("%q is not an entity ID", w.entity)
		}
	}
	return out, nil
}

// Sources names what is read, as in the Source of its signals.
func (c *Client) Sources() (out []string) {
	if c == nil {
		return nil
	}
	for _, w := range c.watched {
		out = append(out, w.source())
	}
	return out
}

func (w watched) source() string { return "Home Assistant, " + w.entity }

// signal is what a state means, or "" for nothing.
func (w watched) signal(state string) string {
	switch {
	case w.asleep != "" && state == w.asleep:
		return store.Asleep
	case slices.Contains(between, state):
		return ""
	case w.asleep != "":
		return store.Awake
	case state == "home":
		return store.Home
	}
	return store.Away
}

// Read returns how things are now. One entity that fails does not stop the rest.
func (c *Client) Read(ctx context.Context) (out []store.Signal, err error) {
	if c == nil {
		return nil, nil
	}
	var failed []error
	for _, w := range c.watched {
		state, at, err := c.state(ctx, w.entity)
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", w.entity, err))
			continue
		}
		if name := w.signal(state); name != "" {
			out = append(out, store.Signal{Name: name, Source: w.source(), At: at})
		}
	}
	return out, errors.Join(failed...)
}

func (c *Client) state(ctx context.Context, entity string) (state string, at time.Time, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/states/"+entity, nil)
	if err != nil {
		return "", at, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	res, err := c.http.Do(req)
	if err != nil {
		return "", at, err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return "", at, errors.New("the access token was refused")
	case http.StatusNotFound:
		return "", at, errors.New("no such entity, or this token may not see it")
	default:
		return "", at, fmt.Errorf("server answered %s", res.Status)
	}
	var body struct {
		State   string    `json:"state"`
		Changed time.Time `json:"last_changed"`
	}
	err = json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(&body)
	return body.State, body.Changed, err
}
