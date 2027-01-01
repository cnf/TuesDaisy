package assistant

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/flights"
)

const (
	flightPeriod = time.Minute
	flightAhead  = 24 * time.Hour // before departure, when tracking starts
	flightLate   = 12 * time.Hour // a flight can be this late and still be followed
	worthTelling = 15             // minutes of delay

	// The free plan has 120 lookups a month. Some are left for questions.
	lookupsKey     = "flight_lookups"
	lookupsTracked = 100
	lookupsAll     = 120
	maxLookups     = 5 // per exchange
	stillFresh     = 10 * time.Minute
)

var flightTool = tool("flight_status", "Look up how any flight is doing: times, delay, terminal, gate, baggage belt. Known from a few days back to about two days ahead. Lookups are limited, so not for small talk.",
	`"flight":{"type":"string","description":"flight number, such as KL904"},"start":{"type":"string","description":"yyyy-mm-dd, the local date it leaves"},`+
		`"from":{"type":"string","description":"code of the airport it leaves from, if known"}`, `"flight","start"`)

// tracked is what is known of one flight in the calendar.
type tracked struct {
	status flights.Status
	known  bool // status is set
	next   time.Time
	fails  int
	told   int // minutes of delay the user knows of
}

func flightKey(e calendar.Event) string { return fmt.Sprintf("%s@%d", e.Flight.Number, e.Start.Unix()) }

// Track follows the flights in the calendars until ctx ends. Wait returns once
// it has stopped.
func (a *Assistant) Track(ctx context.Context) {
	if a.Flights == nil {
		return
	}
	a.bg.Go(func() {
		tick := time.NewTicker(flightPeriod)
		defer tick.Stop()
		for {
			if err := a.trackFlights(ctx); err != nil && ctx.Err() == nil {
				log.Printf("flights: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	})
}

// trackFlights looks up the flights whose turn it is. No model is involved.
func (a *Assistant) trackFlights(ctx context.Context) error {
	now := a.Now()
	events, err := a.calendarEvents(now.Add(-flightLate), now.Add(flightAhead))
	if err != nil {
		return err
	}
	current := map[string]*tracked{}
	var failed []error
	for _, e := range events {
		if e.Flight.Number == "" || ctx.Err() != nil {
			continue
		}
		key := flightKey(e)
		a.flightMu.Lock()
		t := tracked{}
		if old := a.flying[key]; old != nil {
			t = *old
		}
		a.flightMu.Unlock()
		if !t.next.After(now) {
			failed = append(failed, a.followUp(ctx, e, &t, now))
		}
		current[key] = &t
	}
	if ctx.Err() == nil {
		a.flightMu.Lock()
		a.flying = current
		a.flightMu.Unlock()
	}
	return errors.Join(failed...)
}

// followUp looks one flight up and tells the user what is new.
func (a *Assistant) followUp(ctx context.Context, e calendar.Event, t *tracked, now time.Time) error {
	got, err := a.lookup(ctx, e.Flight.Number, departs(e), e.Flight.From, lookupsTracked)
	if err == nil && got.From.Due.Sub(e.Start).Abs() > flightLate {
		err = flights.ErrUnknown // the same number on another day
	}
	if err != nil {
		t.next = now.Add(min(15*time.Minute<<min(t.fails, 4), 3*time.Hour))
		if t.fails++; t.fails > 1 || errors.Is(err, flights.ErrUnknown) {
			return nil // said once is enough
		}
		return fmt.Errorf("%s: %w", e.Flight.Number, err)
	}
	if got.From.Gate == "" { // a gate does not become unknown again
		got.From.Gate = t.status.From.Gate
	}
	news := t.news(got)
	first := !t.known
	t.status, t.known, t.fails, t.next = got, true, 0, now.Add(pause(got, now))
	return a.tell(ctx, got, news, first, now)
}

// departs is the date a flight leaves, where it leaves. The event has the moment
// and the local time, and the date is the one that puts them closest together.
func departs(e calendar.Event) string {
	at := e.Start.UTC()
	clock, err := time.Parse("15:04", e.Flight.Depart)
	if err != nil {
		return at.Format(time.DateOnly)
	}
	local := time.Date(at.Year(), at.Month(), at.Day(), clock.Hour(), clock.Minute(), 0, 0, time.UTC)
	switch ahead := local.Sub(at); {
	case ahead > 12*time.Hour:
		local = local.AddDate(0, 0, -1)
	case ahead < -12*time.Hour:
		local = local.AddDate(0, 0, 1)
	}
	return local.Format(time.DateOnly)
}

// pause is how long a status will do.
func pause(s flights.Status, now time.Time) time.Duration {
	leaves, lands := s.From.At.Sub(now), s.To.At.Sub(now)
	switch {
	case s.Phase == "arrived" || lands < -2*time.Hour:
		return 2 * flightAhead // done
	case s.Cancelled || (!s.Left() && leaves > 6*time.Hour):
		return 3 * time.Hour
	case !s.Left() && leaves > 2*time.Hour, s.Left() && lands > time.Hour, leaves < -2*time.Hour && lands > time.Hour:
		return time.Hour
	}
	return 15 * time.Minute
}

// news lists what the user should hear, given what they know.
func (t *tracked) news(s flights.Status) (out []string) {
	was := t.status
	switch {
	case s.Cancelled && !was.Cancelled:
		return []string{"cancelled"}
	case s.Cancelled:
		return nil
	case was.Cancelled:
		out = append(out, "no longer cancelled, leaves at "+s.From.Clock)
	case s.Diverted && !was.Diverted:
		out = append(out, "diverted to another airport")
	}
	if s.Left() {
		return out
	}
	if change := s.From.Delay - t.told; change >= worthTelling || change <= -worthTelling {
		t.told = s.From.Delay
		switch {
		case s.From.Delay >= worthTelling:
			out = append(out, fmt.Sprintf("delayed %d min, now leaves at %s", s.From.Delay, s.From.Clock))
		case s.From.Delay <= -worthTelling:
			out = append(out, "early, now leaves at "+s.From.Clock)
		default:
			out = append(out, "back on time, leaves at "+s.From.Clock)
		}
	}
	if t.known && s.From.Gate != was.From.Gate {
		gate := "leaves from gate " + s.From.Gate
		if was.From.Gate != "" {
			gate += ", no longer " + was.From.Gate
		}
		out = append(out, gate)
	}
	return out
}

// tell sends the news. On the first look since the program started, what the
// chat already says is left out.
func (a *Assistant) tell(ctx context.Context, s flights.Status, news []string, first bool, now time.Time) error {
	if len(news) == 0 {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	head := fmt.Sprintf("✈️ %s %s to %s, %s: ", s.Number, s.From.Airport, s.To.Airport, s.From.Date)
	if first {
		said, err := a.Store.All()
		if err != nil {
			return err
		}
		for _, m := range said {
			if m.Role == "assistant" && strings.HasPrefix(m.Content, head) && strings.Contains(m.Content, news[0]) {
				return nil
			}
		}
	}
	m, err := a.Store.AppendReply(head+strings.Join(news, "; ")+".", "", now)
	if err == nil && a.Notify != nil {
		a.Notify(ctx, m.Content)
	}
	return err
}

// lookup asks the service, unless this month's lookups are used up to a limit.
func (a *Assistant) lookup(ctx context.Context, number, date, from string, limit int) (flights.Status, error) {
	if err := a.spend(limit); err != nil {
		return flights.Status{}, err
	}
	got, err := a.Flights.Lookup(ctx, number, date, from)
	if now := a.Now(); err == nil && (got.Checked.IsZero() || got.Checked.After(now)) {
		got.Checked = now
	}
	return got, err
}

// FlightLookups is how many of this month's lookups are used, and how many there are.
func (a *Assistant) FlightLookups() (used, limit int, err error) {
	p := a.purse()
	kept, err := p.Store.State(lookupsKey)
	var in string
	if _, serr := fmt.Sscan(kept, &in, &used); serr != nil || in != p.Now().Format("2006-01") {
		used = 0
	}
	return used, lookupsAll, err
}

func (a *Assistant) spend(limit int) error {
	p := a.purse()
	p.mu.Lock()
	defer p.mu.Unlock()
	used, _, err := a.FlightLookups()
	if err != nil {
		return err
	}
	if used >= limit {
		return errors.New("this month's flight lookups are used up")
	}
	return p.Store.SetState(lookupsKey, fmt.Sprint(p.Now().Format("2006-01"), " ", used+1))
}

func (a *Assistant) flightStatus(ctx context.Context, t *turn, in input) (string, error) {
	if a.Flights == nil {
		return "", errors.New("flight lookup is not set up")
	}
	if t.flights++; t.flights > maxLookups {
		return "", fmt.Errorf("at most %d flights per message", maxLookups)
	}
	number := strings.ToUpper(strings.ReplaceAll(in.Flight, " ", ""))
	if s, ok := a.recent(number, in.Start); ok {
		return flightText(s, a.Now().Location()), nil
	}
	s, err := a.lookup(ctx, number, in.Start, in.From, lookupsAll)
	if err != nil {
		return "", err
	}
	return flightText(s, a.Now().Location()), nil
}

// recent finds a flight that was just looked up for the calendar.
func (a *Assistant) recent(number, date string) (flights.Status, bool) {
	a.flightMu.Lock()
	defer a.flightMu.Unlock()
	for _, t := range a.flying {
		if t.known && t.status.Number == number && t.status.From.Date == date && a.Now().Sub(t.status.Checked) < stillFresh {
			return t.status, true
		}
	}
	return flights.Status{}, false
}

func flightText(s flights.Status, loc *time.Location) string {
	end := func(verb string, e flights.End) string {
		text := fmt.Sprintf("%s %s %s %s %s (planned %s, delay %d min)", verb, e.City, e.Airport, e.Date, e.Clock, e.Planned, e.Delay)
		for _, part := range [][2]string{{"terminal", e.Terminal}, {"gate", e.Gate}, {"belt", e.Belt}} {
			if part[1] != "" {
				text += ", " + part[0] + " " + part[1]
			}
		}
		return text
	}
	state := s.Phase
	if s.Cancelled {
		state = "cancelled"
	}
	text := fmt.Sprintf("%s %s: %s\n%s\n%s\nTimes are local to each airport. Checked %s.", s.Number, s.Airline, state,
		end("leaves", s.From), end("lands", s.To), s.Checked.In(loc).Format(stamp))
	if len(s.Legs) > 0 {
		text += " This number flies several legs that day: " + strings.Join(s.Legs, ", ") + ". Give from to pick one."
	}
	return text
}

// flightCard is an event's card, with how the flight is doing if it is one.
func (a *Assistant) flightCard(e calendar.Event) Card {
	c := eventCard(e)
	if e.Flight.Number == "" {
		return c
	}
	a.flightMu.Lock()
	defer a.flightMu.Unlock()
	t := a.flying[flightKey(e)]
	if t == nil || !t.known {
		return c
	}
	s := t.status
	c.Live = &s
	if s.Cancelled {
		return c
	}
	c.At, c.End = s.From.At, s.To.At
	// Some time to get to the belt.
	c.Expires = s.To.At.Add(time.Hour)
	return c
}
