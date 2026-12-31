// Package places finds places on the map through Photon, a free service with data
// from OpenStreetMap. Its terms ask for fair use: https://photon.komoot.io/.
package places

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	service = "https://photon.komoot.io"
	agent   = "Tuesdaisy/0.1 (+https://github.com/cnf/TuesDaisy)"
	timeout = 15 * time.Second
	maxBody = 1 << 20
	most    = "8"
)

// Client asks the service. A nil Client finds nothing.
type Client struct {
	base string
	http http.Client
}

// New takes another address for tests only.
func New(base string) *Client {
	return &Client{base: cmp.Or(base, service), http: http.Client{Timeout: timeout}}
}

// Use has another transport carry the requests.
func (c *Client) Use(t http.RoundTripper) {
	if c != nil {
		c.http.Transport = t
	}
}

// Match is a place on the map.
type Match struct {
	Name    string  `json:"name"`
	Kind    string  `json:"kind,omitempty"`
	Address string  `json:"address,omitempty"`
	Area    string  `json:"area,omitempty"` // the town
	Country string  `json:"country,omitempty"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
}

type feature struct {
	Properties struct {
		Name     string `json:"name"`
		Kind     string `json:"osm_value"`
		Number   string `json:"housenumber"`
		Street   string `json:"street"`
		Postcode string `json:"postcode"`
		City     string `json:"city"`
		County   string `json:"county"`
		State    string `json:"state"`
		Country  string `json:"country"`
	} `json:"properties"`
	Geometry struct {
		Coordinates []float64 `json:"coordinates"` // longitude first
	} `json:"geometry"`
}

func join(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

func (f feature) match() (Match, bool) {
	p, at := f.Properties, f.Geometry.Coordinates
	street := join(" ", p.Street, p.Number)
	m := Match{Name: cmp.Or(p.Name, street), Area: cmp.Or(p.City, p.County, p.State), Country: p.Country}
	if len(at) != 2 || m.Name == "" {
		return m, false
	}
	m.Lon, m.Lat = at[0], at[1]
	// Some values say nothing about what it is.
	if p.Kind != "yes" && p.Kind != "house" {
		m.Kind = strings.ReplaceAll(p.Kind, "_", " ")
	}
	m.Address = join(", ", street, join(" ", p.Postcode, m.Area), p.Country)
	return m, true
}

// Find looks for places by name, best match first.
func (c *Client) Find(ctx context.Context, text string) ([]Match, error) {
	return c.ask(ctx, "/api/", url.Values{"q": {text}, "limit": {most}})
}

func at(lat, lon float64) url.Values {
	return url.Values{"lat": {strconv.FormatFloat(lat, 'f', -1, 64)}, "lon": {strconv.FormatFloat(lon, 'f', -1, 64)}}
}

// At looks for what is at a position, closest first.
func (c *Client) At(ctx context.Context, lat, lon float64) ([]Match, error) {
	q := at(lat, lon)
	q.Set("limit", most)
	found, err := c.ask(ctx, "/reverse", q)
	return slices.DeleteFunc(found, func(m Match) bool { return m.Kind == "postcode" }), err
}

// Town finds the town at a position, if there is one: that in the address of what
// is right there, else the closest. The middle of a city can be far away.
func (c *Client) Town(ctx context.Context, lat, lon float64) (Match, bool, error) {
	q := at(lat, lon)
	q.Set("limit", "5")
	found, err := c.features(ctx, "/reverse", q)
	if err != nil {
		return Match{}, false, err
	}
	for _, f := range found {
		if p := f.Properties; p.City != "" {
			return Match{Name: p.City, Area: p.City, Country: p.Country, Lat: lat, Lon: lon}, true, nil
		}
	}
	q.Set("limit", "1")
	q.Set("layer", "city")
	q.Set("radius", "15")
	towns, err := c.ask(ctx, "/reverse", q)
	if err != nil || len(towns) == 0 {
		return Match{}, false, err
	}
	return towns[0], true, nil
}

func (c *Client) ask(ctx context.Context, path string, q url.Values) (out []Match, err error) {
	found, err := c.features(ctx, path, q)
	for _, f := range found {
		if m, ok := f.match(); ok {
			out = append(out, m)
		}
	}
	return out, err
}

func (c *Client) features(ctx context.Context, path string, q url.Values) (out []feature, err error) {
	if c == nil {
		return nil, errors.New("finding places is not set up")
	}
	q.Set("lang", "en")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", agent)
	res, err := c.http.Do(req)
	if err != nil {
		return nil, errors.New("the map service could not be reached")
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the map service answered %s", res.Status)
	}
	var found struct {
		Features []feature `json:"features"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(&found); err != nil {
		return nil, errors.New("the map service gave an answer that makes no sense")
	}
	return found.Features, nil
}
