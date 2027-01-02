// Package applemaps reads places and guides that were shared from Apple Maps. The link holds
// the places: some in full, most as an ID that the public page of the place
// explains. The page of the guide itself is not for programs, by its robots.txt.
package applemaps

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"tuesdaisy/internal/places"
)

const (
	agent    = "Tuesdaisy/0.1 (+https://github.com/cnf/TuesDaisy)"
	host     = "maps.apple.com"
	timeout  = 20 * time.Second
	maxPage  = 4 << 20
	maxItems = 2000
	maxHops  = 4
)

// Errors that the user can do something about.
var (
	ErrLink = errors.New("that is not a link to a place or a guide of yours; in Apple Maps open it, tap Share and copy the link")
	ErrGone = errors.New("this place is not known to Apple Maps any more")
)

// Client asks Apple's public pages, one at a time.
type Client struct {
	Pause time.Duration // between two pages

	http http.Client
	mu   sync.Mutex
	last time.Time
}

// New returns a client that takes a second between pages.
func New() *Client {
	return &Client{Pause: time.Second, http: http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Use has another transport carry the requests.
func (c *Client) Use(t http.RoundTripper) {
	if c != nil {
		c.http.Transport = t
	}
}

// Item is a place in a guide. With an ID the rest is not known yet.
type Item struct {
	ID string `json:"id,omitempty"`
	places.Match
}

// Guide is what a link holds.
type Guide struct {
	Name   string `json:"name"`
	Items  []Item `json:"items"`
	Single bool   `json:"single,omitempty"` // a place that was shared by itself
}

// Page is the address of a place at Apple Maps.
func Page(id string) string {
	if placeID.MatchString(id) {
		return "https://" + host + "/place?place-id=" + id
	}
	return "https://" + host + "/place?auid=" + id
}

// placeID is the newer kind of ID. Words such as my-location are not places.
var placeID = regexp.MustCompile(`^I[0-9A-F]{1,16}$`)

func validID(id string) bool {
	_, err := strconv.ParseUint(id, 10, 64)
	return err == nil || placeID.MatchString(id)
}

// single takes one place out of a link. Without an ID the link itself has to say
// what and where it is, as such pages are not for programs.
func single(u *url.URL) (Item, bool) {
	if p := strings.Trim(u.Path, "/"); u.Host != host || (p != "" && p != "place") {
		return Item{}, false
	}
	q := u.Query()
	for _, key := range []string{"auid", "place-id"} {
		if id := q.Get(key); id != "" {
			return Item{ID: id}, validID(id)
		}
	}
	lat, lon, _ := strings.Cut(cmp.Or(q.Get("coordinate"), q.Get("ll")), ",")
	var out Item
	var err1, err2 error
	out.Lat, err1 = strconv.ParseFloat(strings.TrimSpace(lat), 64)
	out.Lon, err2 = strconv.ParseFloat(strings.TrimSpace(lon), 64)
	if err1 != nil || err2 != nil || !(math.Abs(out.Lat) <= 90 && math.Abs(out.Lon) <= 180) {
		return Item{}, false
	}
	out.Address = q.Get("address")
	street, _, _ := strings.Cut(out.Address, ",")
	out.Name = cmp.Or(strings.TrimSpace(q.Get("name")), strings.TrimSpace(q.Get("q")), strings.TrimSpace(street), "Dropped pin")
	return out, true
}

// ReadGuide takes the places out of a link, to a guide or to one place. Only a short link is looked up, to see
// where it leads.
func (c *Client) ReadGuide(ctx context.Context, text string) (Guide, error) {
	link := ""
	for word := range strings.FieldsSeq(text) {
		if strings.HasPrefix(word, "https://") {
			link = word
			break
		}
	}
	for range maxHops {
		u, err := url.Parse(link)
		if err != nil || u.Scheme != "https" || !known(u.Host) {
			return Guide{}, ErrLink
		}
		q := u.Query()
		for _, key := range []string{"user", "ug"} {
			if q.Get(key) != "" {
				return decode(q.Get(key))
			}
		}
		if one, ok := single(u); ok {
			return Guide{Items: []Item{one}, Single: true}, nil
		}
		if !short(u.Host) {
			return Guide{}, ErrLink
		}
		if link, err = c.leadsTo(ctx, u); err != nil {
			return Guide{}, err
		}
	}
	return Guide{}, ErrLink
}

func short(h string) bool { return h == "maps.apple" || strings.HasSuffix(h, ".maps.apple") }

func known(h string) bool { return h == host || h == "guides.apple.com" || short(h) }

func (c *Client) leadsTo(ctx context.Context, u *url.URL) (string, error) {
	res, err := c.get(ctx, u.String())
	if err != nil {
		return "", err
	}
	_ = res.Body.Close()
	to, err := res.Location()
	if err != nil {
		return "", ErrLink
	}
	return to.String(), nil
}

func (c *Client) get(ctx context.Context, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Accept-Language", "en")
	res, err := c.http.Do(req)
	if err != nil {
		return nil, errors.New("could not reach Apple Maps")
	}
	return res, nil
}

// field is one of a protocol buffer message.
type field struct {
	number uint64
	value  uint64 // a number, or the bits of a float
	data   []byte
}

func fields(b []byte) (out []field, err error) {
	number := func() uint64 {
		n, size := binary.Uvarint(b)
		if size <= 0 {
			err = ErrLink
			b = nil
			return 0
		}
		b = b[size:]
		return n
	}
	for len(b) > 0 && err == nil {
		key := number()
		f := field{number: key >> 3}
		size := uint64(0)
		switch key & 7 {
		case 0:
			f.value = number()
		case 1:
			size = 8
		case 2:
			size = number()
		case 5:
			size = 4
		default:
			return nil, ErrLink
		}
		if err != nil || size > uint64(len(b)) {
			return nil, ErrLink
		}
		f.data, b = b[:size], b[size:]
		if key&7 == 1 {
			f.value = binary.LittleEndian.Uint64(f.data)
		}
		out = append(out, f)
	}
	return out, err
}

func decode(text string) (g Guide, err error) {
	// A plus in a link reads as a space.
	text = strings.NewReplacer(" ", "+", "-", "+", "_", "/", "=", "").Replace(text)
	data, err := base64.RawStdEncoding.DecodeString(text)
	if err != nil {
		return g, ErrLink
	}
	all, err := fields(data)
	if err != nil {
		return g, err
	}
	for _, f := range all {
		switch f.number {
		case 1:
			g.Name = strings.ToValidUTF8(string(f.data), "")
		case 2:
			one, err := item(f.data)
			if err != nil {
				return g, err
			}
			if one.ID != "" || one.Name != "" {
				g.Items = append(g.Items, one)
			}
		}
	}
	if len(g.Items) == 0 || len(g.Items) > maxItems {
		return g, ErrLink
	}
	return g, nil
}

func item(data []byte) (out Item, err error) {
	all, err := fields(data)
	for _, f := range all {
		switch f.number {
		case 2:
			if f.value != 0 {
				out.ID = strconv.FormatUint(f.value, 10)
			}
		case 3:
			out.Address = strings.ToValidUTF8(string(f.data), "")
		case 4:
			at, err := fields(f.data)
			if err != nil {
				return out, err
			}
			for _, one := range at {
				switch one.number {
				case 1:
					out.Lat = math.Float64frombits(one.value)
				case 2:
					out.Lon = math.Float64frombits(one.value)
				}
			}
		case 5:
			out.Name = strings.ToValidUTF8(string(f.data), "")
		}
	}
	if out.Name == "" {
		out.Name, _, _ = strings.Cut(out.Address, ",")
	}
	return out, err
}

// Look finds what an ID stands for.
func (c *Client) Look(ctx context.Context, id string) (places.Match, error) {
	if c == nil {
		return places.Match{}, errors.New("reading Apple Maps is not set up")
	}
	if !validID(id) {
		return places.Match{}, ErrLink
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-ctx.Done():
		return places.Match{}, ctx.Err()
	case <-time.After(time.Until(c.last.Add(c.Pause))):
	}
	defer func() { c.last = time.Now() }()
	address := Page(id)
	for range maxHops {
		res, err := c.get(ctx, address)
		if err != nil {
			return places.Match{}, err
		}
		page, err := io.ReadAll(io.LimitReader(res.Body, maxPage))
		_ = res.Body.Close()
		if err != nil {
			return places.Match{}, errors.New("the answer of Apple Maps broke off")
		}
		if res.StatusCode/100 == 3 {
			to, err := res.Location()
			if err != nil || to.Scheme != "https" || to.Host != host {
				return places.Match{}, ErrGone
			}
			address = to.String()
			continue
		}
		if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone {
			return places.Match{}, ErrGone
		}
		if res.StatusCode != http.StatusOK {
			return places.Match{}, fmt.Errorf("the answer of Apple Maps was %s", res.Status)
		}
		return read(string(page), id)
	}
	return places.Match{}, ErrGone
}

var (
	metaTag = regexp.MustCompile(`<meta property="(og:title|place:location:latitude|place:location:longitude)" content="([^"]*)"`)
	props   = regexp.MustCompile(`(?s)<script id="shell-props"[^>]*>(.*?)</script>`)
)

func read(page, id string) (m places.Match, err error) {
	meta := map[string]string{}
	for _, one := range metaTag.FindAllStringSubmatch(page, -1) {
		meta[one[1]] = html.UnescapeString(one[2])
	}
	lat, err1 := strconv.ParseFloat(meta["place:location:latitude"], 64)
	lon, err2 := strconv.ParseFloat(meta["place:location:longitude"], 64)
	if err1 != nil || err2 != nil || meta["og:title"] == "" {
		return m, ErrGone
	}
	m.Name, m.Lat, m.Lon = meta["og:title"], lat, lon
	if data := props.FindStringSubmatch(page); data != nil {
		detail(data[1], id, &m)
	}
	return m, nil
}

// value is what is used of the many things a page tells about a place.
type value struct {
	Address struct {
		Lines    []string `json:"formattedAddressLines"`
		Locality string   `json:"getDisplayLocality"`
		Country  string   `json:"countryName"`
	} `json:"addressObject"`
	Entity struct {
		Category []struct {
			Name []struct {
				Text string `json:"stringValue"`
			} `json:"localizedName"`
		} `json:"localizedCategory"`
	} `json:"entity"`
}

// detail adds the address and kind. A place is good enough without them, so what
// does not have the usual form is passed over.
func detail(data, id string, m *places.Match) {
	var all struct {
		State struct {
			Places map[string]struct {
				Parts []json.RawMessage `json:"component"`
			} `json:"placeCache"`
		} `json:"initialState"`
	}
	if json.Unmarshal([]byte(data), &all) != nil {
		return
	}
	here, ok := all.State.Places[id]
	if !ok && len(all.State.Places) == 1 {
		for _, here = range all.State.Places { // under its other ID
		}
	}
	for _, raw := range here.Parts {
		var part struct {
			Values []value `json:"value"`
		}
		if json.Unmarshal(raw, &part) != nil {
			continue
		}
		for _, v := range part.Values {
			if a := v.Address; len(a.Lines) > 0 {
				m.Address, m.Area, m.Country = strings.Join(a.Lines, ", "), a.Locality, a.Country
			}
			for _, c := range v.Entity.Category {
				// The last one says most: a bar, and not dining.
				if len(c.Name) > 0 && c.Name[0].Text != "" {
					m.Kind = strings.ToLower(c.Name[0].Text)
				}
			}
		}
	}
}
