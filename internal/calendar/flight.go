package calendar

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-ical"
)

// Flight is what a feed from TripIt tells about a flight. Depart and Arrive are
// the local times at either end, as HH:MM. Terminals and gates are often empty.
type Flight struct {
	Number       string `json:"number"`
	Airline      string `json:"airline,omitempty"`
	From         string `json:"from"` // airport code
	FromCity     string `json:"from_city,omitempty"`
	Depart       string `json:"depart"`
	FromTerminal string `json:"from_terminal,omitempty"`
	FromGate     string `json:"from_gate,omitempty"`
	To           string `json:"to"`
	ToCity       string `json:"to_city,omitempty"`
	Arrive       string `json:"arrive"`
	ToTerminal   string `json:"to_terminal,omitempty"`
	ToGate       string `json:"to_gate,omitempty"`
}

var (
	flightTitle  = regexp.MustCompile(`^([A-Z0-9]{2,3} ?[0-9]{1,4}[A-Z]?) [A-Z]{3} to [A-Z]{3}$`)
	flightRoute  = regexp.MustCompile(`^\[Flight\] ([A-Z]{3}) to ([A-Z]{3})$`)
	flightClock  = regexp.MustCompile(`^([0-9]{1,2}:[0-9]{2})( [AP]M)?( [A-Z0-9:+-]+)?$`)
	flightStand  = regexp.MustCompile(`^(.*?),? ?Terminal *([^,]*), *Gate *([^,]*)`)
	flightDigits = regexp.MustCompile(` [0-9]+[A-Z]?$`)
)

// flightOf reads the text TripIt writes for a flight:
//
//	12:25 PM CET
//	[Flight] BRU to LIS
//	Aurora Air 123, Terminal 1, Gate A2
//	2:25 PM WET
//	Arrive Lisbon (LIS)
//	Terminal 2, Gate
//
// It is empty for anything else, or if one of the essentials is missing.
func flightOf(event ical.Event) Flight {
	text, err := event.Props.Text(ical.PropDescription)
	title := flightTitle.FindStringSubmatch(plain(event, ical.PropSummary))
	if err != nil || title == nil {
		return Flight{}
	}
	var lines []string
	for line := range strings.Lines(text) {
		if line = Plain(line); line != "" {
			lines = append(lines, line)
		}
	}
	leaves := slices.IndexFunc(lines, flightRoute.MatchString)
	if leaves < 1 {
		return Flight{}
	}
	lands := leaves + slices.IndexFunc(lines[leaves:], func(l string) bool { return strings.HasPrefix(l, "Arrive ") })
	if lands <= leaves {
		return Flight{}
	}
	route := flightRoute.FindStringSubmatch(lines[leaves])
	f := Flight{
		Number: title[1], From: route[1], To: route[2],
		Depart: localClock(lines[leaves-1]), Arrive: localClock(lines[lands-1]),
		FromCity: city(plain(event, ical.PropLocation), route[1]), ToCity: city(strings.TrimPrefix(lines[lands], "Arrive "), route[2]),
	}
	if f.Depart == "" || f.Arrive == "" {
		return Flight{}
	}
	// The airline is on the line with the terminal, or on one before it.
	f.Airline, f.FromTerminal, f.FromGate = stand(lines[leaves+1 : lands])
	if f.Airline == "" && leaves+1 < lands-1 {
		f.Airline = lines[leaves+1]
	}
	f.Airline = flightDigits.ReplaceAllString(f.Airline, "")
	_, f.ToTerminal, f.ToGate = stand(lines[lands+1 : min(lands+2, len(lines))])
	return f
}

func stand(lines []string) (before, terminal, gate string) {
	for _, line := range lines {
		if m := flightStand.FindStringSubmatch(line); m != nil {
			return m[1], strings.TrimSpace(m[2]), strings.TrimSpace(m[3])
		}
	}
	return "", "", ""
}

// localClock turns "2:25 PM WET" into "14:25". It is empty for anything else.
func localClock(line string) string {
	m := flightClock.FindStringSubmatch(line)
	if m == nil {
		return ""
	}
	layout := "15:04"
	if m[2] != "" {
		layout = "3:04 PM"
	}
	at, err := time.Parse(layout, m[1]+m[2])
	if err != nil {
		return ""
	}
	return at.Format("15:04")
}

// city takes the name out of "Lisbon (LIS)".
func city(place, code string) string {
	name, ok := strings.CutSuffix(place, " ("+code+")")
	if !ok {
		return ""
	}
	return name
}

// String tells what the title and the times of the event do not.
func (f Flight) String() string {
	end := func(verb, at, terminal, gate string) string {
		text := verb + " " + at
		if terminal != "" {
			text += " terminal " + terminal
		}
		if gate != "" {
			text += " gate " + gate
		}
		return text
	}
	return strings.TrimPrefix(f.Airline+", ", ", ") + end("leaves", f.Depart, f.FromTerminal, f.FromGate) + ", " +
		end("lands", f.Arrive, f.ToTerminal, f.ToGate) + ", in the local time of each airport; delays do not show here"
}
