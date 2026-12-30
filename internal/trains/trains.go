// Package trains finds train journeys through Transitous, a service run by
// volunteers. Its rules: https://transitous.org/api/.
package trains

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	// Sources is the page they ask to link to.
	Sources = "https://transitous.org/sources/"

	service = "https://api.transitous.org/api"
	agent   = "Tuesdaisy/0.1 (+https://github.com/cnf/TuesDaisy)" // they ask for a name, version and contact
	timeout = 30 * time.Second
	maxBody = 8 << 20
	maxText = 60
	maxFind = 30 // journeys kept of one search
	stamp   = "2006-01-02 15:04"
)

// Client asks the service. A nil Client finds nothing.
type Client struct {
	base string
	http http.Client
}

// New takes the name of the service, of which there is one. It returns nil for
// none. The address is only given by tests.
func New(name, base string) (*Client, error) {
	switch name {
	case "":
		return nil, nil
	case "transitous":
		return &Client{base: cmp.Or(base, service), http: http.Client{Timeout: timeout}}, nil
	}
	return nil, fmt.Errorf("%q is not known; it can be transitous", name)
}

// Use has another transport carry the requests.
func (c *Client) Use(t http.RoundTripper) {
	if c != nil {
		c.http.Transport = t
	}
}

// Leg is a ride on one train. The clock times are local to each station.
type Leg struct {
	Train         string    `json:"train"`
	Operator      string    `json:"operator,omitempty"`
	From          string    `json:"from"`
	To            string    `json:"to"`
	Leaves        time.Time `json:"leaves"`
	Arrives       time.Time `json:"arrives"`
	Date          string    `json:"date"`
	Depart        string    `json:"depart"`
	PlannedDepart string    `json:"planned_depart"`
	Arrive        string    `json:"arrive"`
	PlannedArrive string    `json:"planned_arrive"`
	Track         string    `json:"track,omitempty"`
	ToTrack       string    `json:"to_track,omitempty"`
	Live          bool      `json:"live,omitempty"` // the times are more than the timetable
	Toward        string    `json:"toward,omitempty"`
	Stops         []Stop    `json:"stops,omitempty"` // in between
}

// Stop is a station that a train calls at on the way.
type Stop struct {
	Name string `json:"name"`
	At   string `json:"at"` // local time
}

// Journey is one way to get there. It has at least one leg.
type Journey struct {
	Legs []Leg `json:"legs"`
}

// Leaves is when it starts.
func (j Journey) Leaves() time.Time { return j.Legs[0].Leaves }

// Arrives is when it ends.
func (j Journey) Arrives() time.Time { return j.Legs[len(j.Legs)-1].Arrives }

// ID is the same for the same trains at the same times.
func (j Journey) ID() string {
	h := sha256.New()
	for _, l := range j.Legs {
		_, _ = fmt.Fprintln(h, l.Train, l.From, l.Leaves.Unix(), l.To, l.Arrives.Unix()) // a hash never fails
	}
	return fmt.Sprintf("j%x", h.Sum(nil)[:6])
}

// Found is the outcome of a search, with what it takes to look further.
type Found struct {
	From     string    `json:"from"`
	To       string    `json:"to"`
	FromID   string    `json:"from_id"`
	ToID     string    `json:"to_id"`
	Time     string    `json:"time,omitempty"`
	Arrive   bool      `json:"arrive,omitempty"`
	Earlier  string    `json:"earlier,omitempty"` // the service's names for the pages around it
	Later    string    `json:"later,omitempty"`
	Journeys []Journey `json:"journeys"`
}

// covers reports whether j is as good as other in every way.
func (j Journey) covers(other Journey) bool {
	return !j.Leaves().Before(other.Leaves()) && !j.Arrives().After(other.Arrives()) && len(j.Legs) <= len(other.Legs)
}

type match struct {
	Name  string   `json:"name"`
	ID    string   `json:"id"`
	Zone  string   `json:"tz"`
	Modes []string `json:"modes"`
}

func (m match) rail() bool {
	return slices.ContainsFunc(m.Modes, func(mode string) bool {
		return strings.HasSuffix(mode, "RAIL") || mode == "LONG_DISTANCE" || mode == "SUBURBAN"
	})
}

// station finds one by what someone calls it.
func (c *Client) station(ctx context.Context, name string) (match, error) {
	if name = strings.TrimSpace(name); name == "" {
		return match{}, errors.New("give the stations to leave from and go to")
	}
	var found []match
	if err := c.get(ctx, "/v1/geocode", url.Values{"text": {name}, "type": {"STOP"}}, &found); err != nil {
		return match{}, err
	}
	i := slices.IndexFunc(found, match.rail)
	if i < 0 {
		return match{}, fmt.Errorf("no railway station found for %q", name)
	}
	found[i].Name = cmp.Or(short(found[i].Name), short(name))
	return found[i], nil
}

// Search finds journeys that leave at a time or later or, with arrive, that are
// there by then. The time is as on the clock at that station, or empty for now.
func (c *Client) Search(ctx context.Context, from, to, at string, arrive bool) (Found, error) {
	start, err := c.station(ctx, from)
	if err != nil {
		return Found{}, err
	}
	end, err := c.station(ctx, to)
	if err != nil {
		return Found{}, err
	}
	f := Found{From: start.Name, To: end.Name, FromID: start.ID, ToID: end.ID, Arrive: arrive && at != ""}
	if at != "" {
		zone := start.Zone
		if arrive {
			zone = end.Zone
		}
		t, err := time.ParseInLocation(stamp, at, location(zone))
		if err != nil {
			return Found{}, errors.New("the time must be yyyy-mm-dd HH:MM")
		}
		f.Time = t.UTC().Format(time.RFC3339)
	}
	p, err := c.plan(ctx, f, "")
	if err != nil {
		return Found{}, err
	}
	f.Earlier, f.Later, f.Journeys = p.Previous, p.Next, best(p.journeys())
	return f, nil
}

// More looks further to one side of what was found, and adds that to it.
func (c *Client) More(ctx context.Context, f Found, later bool) (Found, error) {
	page := f.Earlier
	if later {
		page = f.Later
	}
	switch {
	case c == nil:
		return f, errors.New("train search is not set up")
	case page == "" || len(f.Journeys) >= maxFind:
		return f, errors.New("there is no more to load; ask for another time instead")
	}
	p, err := c.plan(ctx, f, page)
	if err != nil {
		return f, err
	}
	if later {
		f.Later = p.Next
	} else {
		f.Earlier = p.Previous
	}
	f.Journeys = best(slices.Concat(f.Journeys, p.journeys()))
	return f, nil
}

type plan struct {
	Itineraries []struct {
		Legs []leg `json:"legs"`
	} `json:"itineraries"`
	Previous string `json:"previousPageCursor"`
	Next     string `json:"nextPageCursor"`
}

func (p plan) journeys() (out []Journey) {
	for _, i := range p.Itineraries {
		if j, ok := journey(i.Legs); ok {
			out = append(out, j)
		}
	}
	return out
}

// plan asks for one page of journeys; the first has no name.
func (c *Client) plan(ctx context.Context, f Found, page string) (out plan, err error) {
	q := url.Values{"fromPlace": {f.FromID}, "toPlace": {f.ToID}, "transitModes": {"RAIL"}}
	if f.Time != "" {
		q.Set("time", f.Time)
		q.Set("arriveBy", fmt.Sprint(f.Arrive))
	}
	if page != "" {
		q.Set("pageCursor", page)
	}
	return out, c.get(ctx, "/v6/plan", q, &out)
}

// best leaves out journeys that another one covers. The same train can be listed
// by several railways, as if there were a change at the border.
func best(all []Journey) (out []Journey) {
	for i, j := range all {
		beaten := slices.ContainsFunc(all[:i], func(o Journey) bool { return o.covers(j) }) ||
			slices.ContainsFunc(all[i+1:], func(o Journey) bool { return o.covers(j) && !j.covers(o) })
		if !beaten && len(out) < maxFind {
			out = append(out, j)
		}
	}
	slices.SortStableFunc(out, func(x, y Journey) int { return x.Leaves().Compare(y.Leaves()) })
	return out
}

type stop struct {
	Name             string    `json:"name"`
	Zone             string    `json:"tz"`
	Track            string    `json:"track"`
	Departure        time.Time `json:"departure"`
	PlannedDeparture time.Time `json:"scheduledDeparture"`
	Arrival          time.Time `json:"arrival"`
	PlannedArrival   time.Time `json:"scheduledArrival"`
}

type leg struct {
	Mode      string `json:"mode"`
	Display   string `json:"displayName"`
	Route     string `json:"routeShortName"`
	Number    string `json:"tripShortName"`
	Agency    string `json:"agencyName"`
	Toward    string `json:"headsign"`
	Stops     []stop `json:"intermediateStops"`
	From      stop   `json:"from"`
	To        stop   `json:"to"`
	RealTime  bool   `json:"realTime"`
	Cancelled bool   `json:"cancelled"`
}

// usable reports whether a traveller could take it.
func (l leg) usable() bool {
	return !l.Cancelled && !l.From.Departure.IsZero() && !l.To.Arrival.IsZero() && l.From.Name != "" && l.To.Name != ""
}

func (l leg) ride() Leg {
	from, to := location(l.From.Zone), location(l.To.Zone)
	clock := func(in *time.Location, times ...time.Time) string {
		i := slices.IndexFunc(times, func(t time.Time) bool { return !t.IsZero() })
		return times[i].In(in).Format("15:04")
	}
	var stops []Stop
	for _, s := range l.Stops {
		if !s.Departure.IsZero() || !s.Arrival.IsZero() {
			stops = append(stops, Stop{short(s.Name), clock(location(s.Zone), s.Departure, s.Arrival)})
		}
	}
	return Leg{
		Toward: short(l.Toward), Stops: stops,
		Train: l.train(), Operator: short(l.Agency), From: short(l.From.Name), To: short(l.To.Name),
		Leaves: l.From.Departure.UTC(), Arrives: l.To.Arrival.UTC(), Date: l.From.Departure.In(from).Format(time.DateOnly),
		Depart: clock(from, l.From.Departure), PlannedDepart: clock(from, l.From.PlannedDeparture, l.From.Departure),
		Arrive: clock(to, l.To.Arrival), PlannedArrive: clock(to, l.To.PlannedArrival, l.To.Arrival),
		Track: short(l.From.Track), ToTrack: short(l.To.Track), Live: l.RealTime,
	}
}

// journey keeps the trains of a journey. It is not ok without any, or if one of
// them cannot be taken.
func journey(legs []leg) (out Journey, ok bool) {
	for _, l := range legs {
		if l.Mode == "WALK" {
			continue
		}
		if !l.usable() {
			return out, false
		}
		out.Legs = append(out.Legs, l.ride())
	}
	return out, len(out.Legs) > 0
}

// train is what a train is called, such as "Eurostar 9382".
func (l leg) train() string {
	name := cmp.Or(l.Route, l.Display, "Train")
	if l.Number != "" && !strings.Contains(name, l.Number) {
		name += " " + l.Number
	}
	return short(name)
}

func location(zone string) *time.Location {
	if zone != "" {
		if loc, err := time.LoadLocation(zone); err == nil {
			return loc
		}
	}
	return time.Local
}

// short keeps text from outside to a few words that cannot pose as markup.
func short(text string) string {
	text = strings.Join(strings.Fields(strings.NewReplacer("<", "(", ">", ")").Replace(text)), " ")
	if runes := []rune(text); len(runes) > maxText {
		text = string(runes[:maxText])
	}
	return text
}

func (c *Client) get(ctx context.Context, path string, q url.Values, into any) (err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", agent)
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the train service answered %s", res.Status)
	}
	return json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(into)
}
