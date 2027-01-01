package caldav

import (
	"bytes"
	"cmp"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-ical"
)

const (
	timeout      = 30 * time.Second
	maxBody      = 20 << 20
	maxRedirects = 4
	agent        = "Tuesdaisy (+https://github.com/cnf/TuesDaisy)"

	head         = `<?xml version="1.0" encoding="utf-8"?>`
	spaces       = ` xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"`
	askPrincipal = head + `<d:propfind` + spaces + `><d:prop><d:current-user-principal/></d:prop></d:propfind>`
	askHome      = head + `<d:propfind` + spaces + `><d:prop><c:calendar-home-set/></d:prop></d:propfind>`
	askCalendars = head + `<d:propfind` + spaces + `><d:prop><d:resourcetype/><d:displayname/><c:supported-calendar-component-set/><d:current-user-privilege-set/></d:prop></d:propfind>`
	askEvents    = head + `<c:calendar-query` + spaces + `><d:prop><d:getetag/><c:calendar-data/></d:prop><c:filter><c:comp-filter name="VCALENDAR"><c:comp-filter name="VEVENT">` +
		`<c:time-range start="%s" end="%s"/></c:comp-filter></c:comp-filter></c:filter></c:calendar-query>`
)

type link struct {
	Href string `xml:"DAV: href"`
}

type properties struct {
	Principal link   `xml:"DAV: current-user-principal"`
	Home      link   `xml:"urn:ietf:params:xml:ns:caldav calendar-home-set"`
	Name      string `xml:"DAV: displayname"`
	Data      string `xml:"urn:ietf:params:xml:ns:caldav calendar-data"`
	Type      struct {
		Calendar *struct{} `xml:"urn:ietf:params:xml:ns:caldav calendar"`
	} `xml:"DAV: resourcetype"`
	Holds struct {
		Kinds []struct {
			Name string `xml:"name,attr"`
		} `xml:"urn:ietf:params:xml:ns:caldav comp"`
	} `xml:"urn:ietf:params:xml:ns:caldav supported-calendar-component-set"`
	Rights *struct {
		List []struct {
			All     *struct{} `xml:"DAV: all"`
			Write   *struct{} `xml:"DAV: write"`
			Content *struct{} `xml:"DAV: write-content"`
		} `xml:"DAV: privilege"`
	} `xml:"DAV: current-user-privilege-set"`
}

// events reports whether it is a calendar that holds events.
func (p properties) events() bool {
	kinds := p.Holds.Kinds
	return p.Type.Calendar != nil && (len(kinds) == 0 || slices.ContainsFunc(kinds, func(k struct {
		Name string `xml:"name,attr"`
	}) bool {
		return strings.EqualFold(k.Name, "VEVENT")
	}))
}

// readOnly reports whether the server says that we may not write.
func (p properties) readOnly() bool {
	if p.Rights == nil {
		return false
	}
	for _, r := range p.Rights.List {
		if r.All != nil || r.Write != nil || r.Content != nil {
			return false
		}
	}
	return true
}

type response struct {
	Href  string `xml:"DAV: href"`
	Parts []struct {
		Status string     `xml:"DAV: status"`
		Prop   properties `xml:"DAV: prop"`
	} `xml:"DAV: propstat"`
}

// found holds the properties that the server had.
func (r response) found() properties {
	for _, part := range r.Parts {
		if strings.Contains(part.Status, " 200") {
			return part.Prop
		}
	}
	return properties{}
}

// refused is an answer other than success.
type refused struct {
	status int
	text   string
}

func (r *refused) Error() string { return r.text }

// status is the HTTP status behind an error, or 0.
func status(err error) int {
	var r *refused
	if errors.As(err, &r) {
		return r.status
	}
	return 0
}

func gone(err error) bool {
	return status(err) == http.StatusNotFound || status(err) == http.StatusGone
}

func loopback(u *url.URL) bool {
	ip := net.ParseIP(u.Hostname())
	return u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())
}

// trusted refuses to send the password where it could be read on the way.
func (c *Client) trusted(u *url.URL) error {
	if u.Host == "" || (u.Scheme != "https" && (u.Scheme != "http" || !loopback(u) || !loopback(c.root))) {
		return errors.New("the server refers to an address without https")
	}
	return nil
}

func sameServer(a, b *url.URL) bool {
	port := func(u *url.URL) string {
		return cmp.Or(u.Port(), map[string]string{"https": "443", "http": "80"}[u.Scheme])
	}
	return a.Scheme == b.Scheme && strings.EqualFold(a.Hostname(), b.Hostname()) && port(a) == port(b)
}

type answer struct {
	at   *url.URL // after redirects
	etag string
	data []byte
}

// do does one request, and follows redirects on the same server.
func (c *Client) do(ctx context.Context, method string, to *url.URL, header map[string]string, body []byte) (answer, error) {
	for range maxRedirects {
		out, next, err := c.once(ctx, method, to, header, body)
		if err != nil || next == nil {
			return out, err
		}
		if !sameServer(to, next) {
			return out, fmt.Errorf("the server sends us on to %s; if that is right, put it in url", next.Host)
		}
		to = next
	}
	return answer{}, errors.New("the server keeps sending us on")
}

func (c *Client) once(ctx context.Context, method string, to *url.URL, header map[string]string, body []byte) (out answer, next *url.URL, err error) {
	if err := c.trusted(to); err != nil {
		return out, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, to.String(), bytes.NewReader(body))
	if err != nil {
		return out, nil, errors.New("the server refers to an address that makes no sense")
	}
	req.SetBasicAuth(c.user, c.password)
	req.Header.Set("User-Agent", agent)
	for name, value := range header {
		req.Header.Set(name, value)
	}
	res, err := c.http.Do(req)
	if err != nil {
		// A url.Error repeats the address, which names the account.
		var withURL *url.Error
		if errors.As(err, &withURL) {
			err = withURL.Err
		}
		return out, nil, err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if place := res.Header.Get("Location"); res.StatusCode/100 == 3 && place != "" {
		next, err = to.Parse(place)
		return out, next, err
	}
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return out, nil, &refused{res.StatusCode, "the server refused the name or password; iCloud needs an app-specific password"}
	case res.StatusCode/100 != 2:
		return out, nil, &refused{res.StatusCode, "the server answered " + res.Status}
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	return answer{at: to, etag: res.Header.Get("ETag"), data: data}, nil, err
}

// ask does a request that is answered with a list.
func (c *Client) ask(ctx context.Context, method string, to *url.URL, depth, body string) ([]response, *url.URL, error) {
	got, err := c.do(ctx, method, to, map[string]string{"Depth": depth, "Content-Type": "application/xml; charset=utf-8"}, []byte(body))
	if err != nil {
		return nil, nil, err
	}
	var list struct {
		XMLName   xml.Name   `xml:"DAV: multistatus"`
		Responses []response `xml:"DAV: response"`
	}
	if err := xml.Unmarshal(got.data, &list); err != nil {
		return nil, nil, errors.New("that is no CalDAV server, or its answer makes no sense")
	}
	return list.Responses, got.at, nil
}

// follow asks for a property that says where to go next.
func (c *Client) follow(ctx context.Context, from *url.URL, question, what string, pick func(properties) string) (*url.URL, error) {
	found, at, err := c.ask(ctx, "PROPFIND", from, "0", question)
	if err != nil {
		return nil, err
	}
	for _, r := range found {
		if href := strings.TrimSpace(pick(r.found())); href != "" {
			return at.Parse(href)
		}
	}
	return nil, fmt.Errorf("the server does not say where %s is; check url", what)
}

// find looks up the address of the calendar. iCloud has the calendars of each
// account on a server of its own, which it names on the way.
func (c *Client) find(ctx context.Context) (*url.URL, error) {
	c.mu.Lock()
	home := c.home
	c.mu.Unlock()
	if home != nil {
		return home, nil
	}
	found, at, err := c.shelf(ctx)
	if err != nil {
		return nil, err
	}
	if home, err = c.pick(found, at); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.home = home
	return home, nil
}

// shelf lists what the account has.
func (c *Client) shelf(ctx context.Context) ([]response, *url.URL, error) {
	account, err := c.follow(ctx, c.root, askPrincipal, "the account", func(p properties) string { return p.Principal.Href })
	if err != nil {
		return nil, nil, err
	}
	shelf, err := c.follow(ctx, account, askHome, "the list of calendars", func(p properties) string { return p.Home.Href })
	if err != nil {
		return nil, nil, err
	}
	return c.ask(ctx, "PROPFIND", shelf, "1", askCalendars)
}

// Found is a calendar that an account has.
type Found struct {
	Name     string `json:"name"`
	ReadOnly bool   `json:"read_only"` // for this account
}

// Calendars lists those with events. It does not matter which one the client is for.
func (c *Client) Calendars(ctx context.Context) ([]Found, error) {
	found, _, err := c.shelf(ctx)
	if err != nil {
		return nil, err
	}
	out := []Found{}
	for _, r := range found {
		if p := r.found(); p.events() {
			out = append(out, Found{strings.TrimSpace(p.Name), p.readOnly()})
		}
	}
	return out, nil
}

func (c *Client) pick(found []response, at *url.URL) (*url.URL, error) {
	var names []string
	var match []response
	for _, r := range found {
		p := r.found()
		if !p.events() {
			continue
		}
		name := strings.TrimSpace(p.Name)
		names = append(names, fmt.Sprintf("%q", name))
		if name == c.title {
			match = append(match, r)
		}
	}
	switch {
	case len(match) == 0:
		return nil, fmt.Errorf("there is no calendar %q; there are: %s", c.title, strings.Join(names, ", "))
	case len(match) > 1:
		return nil, fmt.Errorf("there are %d calendars called %q; rename one", len(match), c.title)
	case !c.ReadOnly && match[0].found().readOnly():
		return nil, fmt.Errorf("the calendar %q can only be read by this account; for that, set access to \"read\"", c.title)
	}
	home, err := at.Parse(strings.TrimSpace(match[0].Href))
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(home.Path, "/") {
		home.Path += "/"
		if home.RawPath != "" {
			home.RawPath += "/"
		}
	}
	return home, nil
}

// place is the address of something in the calendar.
func (c *Client) place(ctx context.Context, id string) (*url.URL, error) {
	if !validID(id) {
		return nil, fmt.Errorf("no event %q", id)
	}
	home, err := c.find(ctx)
	if err != nil {
		return nil, err
	}
	return url.Parse(home.String() + id)
}

func (c *Client) get(ctx context.Context, id string) (*ical.Calendar, string, error) {
	to, err := c.place(ctx, id)
	if err != nil {
		return nil, "", err
	}
	got, err := c.do(ctx, http.MethodGet, to, map[string]string{"Accept": ical.MIMEType}, nil)
	if err != nil {
		return nil, "", err
	}
	cal, err := ical.NewDecoder(bytes.NewReader(got.data)).Decode()
	if err != nil {
		return nil, "", errors.New("that event could not be read")
	}
	return cal, got.etag, nil
}

func (c *Client) put(ctx context.Context, id string, cal *ical.Calendar, condition, value string) error {
	to, err := c.place(ctx, id)
	if err != nil {
		return err
	}
	var b bytes.Buffer
	if err := ical.NewEncoder(&b).Encode(cal); err != nil {
		return err
	}
	_, err = c.do(ctx, http.MethodPut, to, map[string]string{"Content-Type": ical.MIMEType + "; charset=utf-8", condition: value}, b.Bytes())
	return err
}
