package assistant

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"
	"time"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/places"
	"tuesdaisy/internal/store"
)

const (
	tripsKey     = "trips_told" // state: the day each place was last near a trip
	tripDays     = 3            // today and the next two
	sameTrip     = 3            // days without it after which it is another trip
	tripsShown   = 8
	maxTripFinds = 10
	tripTimeout  = 20 * time.Second
)

// townKinds are what the map calls somewhere to stay, and not a shop or street.
var townKinds = strings.Fields("city town village hamlet suburb borough quarter neighbourhood municipality island locality")

var houseNumber = regexp.MustCompile(`^[0-9]{1,3}[a-zA-Z]?(-[0-9]+[a-zA-Z]?)?$`)

// townOf takes the town out of the location of an event, as far as it can tell,
// so that no more than that goes to the map. It is "" if there is none.
func townOf(location string) string {
	if strings.Contains(location, "://") || strings.Contains(location, "@") {
		return ""
	}
	parts := strings.FieldsFunc(location, func(r rune) bool { return r == ',' || r == '\n' || r == ';' })
	if len(parts) == 1 && strings.ContainsAny(location, "0123456789") {
		return "" // a room, or a street
	}
	var kept []string
	for _, part := range parts {
		tokens := strings.Fields(part)
		if slices.ContainsFunc(tokens, houseNumber.MatchString) {
			continue
		}
		// What is left with digits is a postcode.
		tokens = slices.DeleteFunc(tokens, func(w string) bool { return strings.ContainsAny(w, "0123456789") })
		if len(tokens) > 0 {
			kept = append(kept, strings.Join(tokens, " "))
		}
	}
	return strings.Join(kept[max(0, len(kept)-2):], ", ")
}

// names reports whether a text has the name of a town in it.
func names(text, town string) bool {
	town = fold(town)
	return town != "" && strings.Contains(" "+fold(text)+" ", " "+town+" ")
}

// townFinder asks the map for towns, each once.
type townFinder struct {
	client *places.Client
	asked  map[string]*places.Match
}

func (f *townFinder) find(ctx context.Context, town string) *places.Match {
	if at, ok := f.asked[town]; ok || town == "" || len(f.asked) >= maxTripFinds {
		return at
	}
	f.asked[town] = nil
	found, err := f.client.Find(ctx, town)
	if err != nil {
		log.Printf("trips: %v", err)
		return nil
	}
	if i := slices.IndexFunc(found, func(m places.Match) bool { return slices.Contains(townKinds, m.Kind) }); i >= 0 {
		f.asked[town] = &found[i]
	}
	return f.asked[town]
}

// nearby is a place to see, close to where an event is.
type nearby struct {
	place store.Place
	event calendar.Event
	km    float64 // -1 if it is in that town, and how far is not known
}

// trips looks for places to see near what is in the calendar.
type trips struct {
	towns *townFinder
	homes []string // none if it is not set
	open  []store.Place
}

// atHome reports whether an event is in or near a town the user lives in.
func (s *trips) atHome(ctx context.Context, text string, at *places.Match) bool {
	for _, home := range s.homes {
		if town, _, _ := strings.Cut(home, ","); names(text, town) {
			return true
		}
		if at == nil {
			continue
		}
		if h := s.towns.find(ctx, home); h != nil && distance(at.Lat, at.Lon, h.Lat, h.Lon) <= usualKm {
			return true
		}
	}
	return false
}

// goal is the text that says where an event takes the user, and the town to look
// up. Without a home everyday appointments look like trips, so then only the
// destinations of flights are looked up.
func (s *trips) goal(e calendar.Event) (text, town string) {
	if e.Flight.Number != "" {
		return e.Flight.ToCity, e.Flight.ToCity
	}
	if len(s.homes) > 0 {
		town = townOf(e.Location)
	}
	return cmp.Or(e.Location, e.Title), town
}

func (s *trips) near(ctx context.Context, e calendar.Event) (out []nearby) {
	text, town := s.goal(e)
	if s.atHome(ctx, text, nil) {
		return nil // without asking the map
	}
	at := s.towns.find(ctx, town)
	if s.atHome(ctx, text, at) {
		return nil
	}
	for _, p := range s.open {
		km := -1.0
		if at != nil && pinned(p) {
			km = distance(at.Lat, at.Lon, p.Lat, p.Lon)
		}
		if (km >= 0 && km <= usualKm) || (km < 0 && names(text, p.Area)) {
			out = append(out, nearby{p, e, km})
		}
	}
	return out
}

// nearTrips finds the places to see near where the calendar takes the user in the
// coming days, each once.
func (a *Assistant) nearTrips(ctx context.Context, now time.Time) (out []nearby, err error) {
	all, err := a.Store.Places()
	if err != nil {
		return nil, err
	}
	open, _ := byStatus(all, "")
	if len(open) == 0 {
		return nil, nil
	}
	events, err := a.calendarEvents(midnight(now), midnight(now).AddDate(0, 0, tripDays))
	if err != nil {
		return nil, err
	}
	current, _, err := a.settings(now)
	if err != nil {
		return nil, err
	}
	search := &trips{towns: &townFinder{client: a.Places, asked: map[string]*places.Match{}}, open: open}
	if home := current[homeTown]; home != notSet {
		search.homes = strings.Split(home, "; ")
		for _, one := range search.homes {
			search.towns.find(ctx, one) // first, as only so many are looked up
		}
	}
	for _, e := range events {
		for _, n := range search.near(ctx, e) {
			if !slices.ContainsFunc(out, func(o nearby) bool { return o.place.ID == n.place.ID }) {
				out = append(out, n)
			}
		}
	}
	return out, nil
}

// tripLines tells the model which places to bring up in the brief, those of a trip
// only once. told is what to keep when the brief has been given.
func (a *Assistant) tripLines(ctx context.Context, now time.Time) (lines string, told map[string]string) {
	ctx, cancel := context.WithTimeout(ctx, tripTimeout)
	defer cancel()
	found, err := a.nearTrips(ctx, now)
	if err != nil {
		log.Printf("trips: %v", err)
		return "", nil
	}
	if len(found) == 0 {
		return "", nil
	}
	before := map[string]string{}
	if kept, err := a.Store.State(tripsKey); err != nil {
		log.Printf("trips: %v", err)
	} else if kept != "" {
		if err := json.Unmarshal([]byte(kept), &before); err != nil {
			log.Printf("trips: %v", err)
		}
	}
	since := dayStart(now).AddDate(0, 0, -sameTrip).Format(time.DateOnly)
	told = map[string]string{}
	for id, day := range before {
		if day >= since {
			told[id] = day
		}
	}
	found = slices.DeleteFunc(found, func(n nearby) bool {
		_, again := told[n.place.ID]
		told[n.place.ID] = Today(now)
		return again
	})
	if len(found) == 0 {
		return "", told
	}
	var b strings.Builder
	b.WriteString("Places they want to see near where the calendar takes them. Mention in a line or two what fits, unless the entry is clearly no trip there:\n")
	for _, n := range found[:min(len(found), tripsShown)] {
		fmt.Fprintf(&b, "- %s | near: %s", placeText(n.place), describe(n.event))
		if n.km >= 0 {
			fmt.Fprintf(&b, ", about %.0f km away", max(n.km, 1))
		}
		b.WriteString("\n")
	}
	if len(found) > tripsShown {
		fmt.Fprintf(&b, "(%d more; they can ask)\n", len(found)-tripsShown)
	}
	return b.String(), told
}

// tripsTold keeps which places the brief has brought up.
func (a *Assistant) tripsTold(t *turn) error {
	if t.near == nil {
		return nil
	}
	data, err := json.Marshal(t.near)
	if err != nil {
		return err
	}
	return a.Store.SetState(tripsKey, string(data))
}
