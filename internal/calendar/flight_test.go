package calendar

import (
	"strings"
	"testing"
	"time"
)

// flight writes an event the way TripIt does, with an invented flight.
func flight(title string, lines ...string) string {
	text := append([]string{"View and/or edit details in TripIt : https://trip.test/1", " ", ""}, lines...)
	return "UID?\nSUMMARY:" + title + "\nLOCATION:Brussels (BRU)\nDTSTART:20270604T112500Z\nDTEND:20270604T132500Z\nDESCRIPTION:" +
		strings.ReplaceAll(strings.Join(text, "\\n"), ",", "\\,")
}

func TestFlights(t *testing.T) {
	base := Flight{Number: "ZQ123", Airline: "Aurora Air", From: "BRU", FromCity: "Brussels", Depart: "13:25", To: "LIS", ToCity: "Lisbon", Arrive: "14:25"}
	full := base
	full.FromTerminal, full.FromGate, full.ToTerminal, full.ToGate = "1", "A2", "North", "G4"
	gate := base
	gate.FromGate = "12"
	for name, c := range map[string]struct {
		event string
		want  Flight
	}{
		"all of it": {flight("ZQ123 BRU to LIS", "Fri, Jun 4", "1:25 PM CEST", "[Flight] BRU to LIS", " ", "", "Aurora Air 123, Terminal 1, Gate A2", " ", "2:25 PM WEST", "Arrive Lisbon (LIS)", "Terminal North, Gate G4, 1h, 5m layover", " ", "Terminal 9, Gate 9"), full},
		"blanks":    {flight("ZQ123 BRU to LIS", "1:25 PM CEST", "[Flight] BRU to LIS", "Aurora Air 123, Terminal , Gate ", "2:25 PM WEST", "Arrive Lisbon (LIS)", "Terminal , Gate "), base},
		"split":     {flight("ZQ123 BRU to LIS", "13:25", "[Flight] BRU to LIS", "Aurora Air ", "Terminal , Gate 12", "-----", "Crosses the International Date Line", "-----", "14:25", "Arrive Lisbon (LIS)"), gate},
		"no time":   {flight("ZQ123 BRU to LIS", "[Flight] BRU to LIS", "Aurora Air 123, Terminal 1, Gate ", "2:25 PM WEST", "Arrive Lisbon (LIS)"), Flight{}},
		"no end":    {flight("ZQ123 BRU to LIS", "1:25 PM CEST", "[Flight] BRU to LIS"), Flight{}},
		"title":     {flight("Fly to Lisbon", "1:25 PM CEST", "[Flight] BRU to LIS", "2:25 PM WEST", "Arrive Lisbon (LIS)"), Flight{}},
		"hotel":     {flight("Check-in: Hotel", "3:00 PM CEST", "[Lodging] Arrive Hotel"), Flight{}},
	} {
		got := parse(t, ics(c.event), time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 7, 1, 0, 0, 0, 0, time.UTC))
		if len(got) != 1 || got[0].Flight != c.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := full.String(); !strings.HasPrefix(got, "Aurora Air, leaves 13:25 terminal 1 gate A2, lands 14:25 terminal North gate G4, in the local") {
		t.Error(got)
	}
}
