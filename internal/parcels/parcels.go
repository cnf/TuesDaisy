// Package parcels looks up how a parcel is doing, through one or more
// tracking services.
package parcels

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

const (
	timeout = 75 * time.Second // the first answer on a parcel can take a minute
	maxBody = 4 << 20
	maxText = 120
)

// Where a parcel can be. These are the words of both Ship24 and Packy.
const (
	Pending   = "pending" // nothing is known yet
	Announced = "info_received"
	Transit   = "in_transit"
	Out       = "out_for_delivery"
	Failed    = "failed_attempt"
	Pickup    = "available_for_pickup"
	Delivered = "delivered"
	Exception = "exception"
	Linked    = "linked" // not followed; only the courier's page is known. Our own word
)

var (
	// ErrQuota means that no more parcels can be added for now.
	ErrQuota = errors.New("the parcels of its plan are used up")
	// ErrRefused means that the service does not take this parcel.
	ErrRefused = errors.New("it does not take that number")
	// ErrUnreachable means that there was no answer.
	ErrUnreachable = errors.New("the tracking service could not be reached")
	// ErrGone means that the service no longer has this parcel.
	ErrGone = errors.New("it no longer has that parcel")
)

var (
	number   = regexp.MustCompile(`^[a-zA-Z0-9_/.-]{5,50}$`)
	postcode = regexp.MustCompile(`^[A-Za-z0-9 _./-]{1,32}$`)
	country  = regexp.MustCompile(`^[A-Z]{2}$`)
)

// Parcel is what the service needs to know of one.
type Parcel struct {
	ID       string // ours, so that adding it twice does not count twice
	Number   string
	Postcode string // where it goes, which some couriers ask for
	Country  string // two letters
}

// Clean checks and normalises a parcel.
func (p Parcel) Clean() (Parcel, error) {
	p.Number = strings.Join(strings.Fields(p.Number), "")
	p.Postcode, p.Country = strings.TrimSpace(p.Postcode), strings.ToUpper(strings.TrimSpace(p.Country))
	switch {
	case !number.MatchString(p.Number):
		return p, fmt.Errorf("%q is not a tracking number", p.Number)
	case p.Postcode != "" && !postcode.MatchString(p.Postcode):
		return p, fmt.Errorf("%q is not a postcode", p.Postcode)
	case p.Country != "" && !country.MatchString(p.Country):
		return p, fmt.Errorf("the country must be two letters, such as BE, not %q", p.Country)
	}
	return p, nil
}

// Status is how a parcel is doing.
type Status struct {
	Tracker  string // the service's ID, to ask again
	Phase    string
	Courier  string
	DueFrom  string // yyyy-mm-dd, with HH:MM if known, as local to where it goes
	DueTo    string
	Last     string // the courier's own words on the latest event
	LastTime string // as DueFrom
	Link     string // the courier's page, if that is all there is
}

// phase takes over where a service says it is, if that is known here.
func phase(milestone string) string {
	switch milestone {
	case Announced, Transit, Out, Failed, Pickup, Delivered, Exception:
		return milestone
	}
	return Pending
}

// moment reads a time as the clock there showed it, or gives "". A time at
// midnight, or one in UTC, only tells the day.
func moment(text string) string {
	if len(text) < len(time.DateOnly) {
		return ""
	}
	day := text[:len(time.DateOnly)]
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return ""
	}
	rest := strings.TrimLeft(text[len(day):], "T ")
	if len(rest) < 5 || strings.HasSuffix(rest, "Z") {
		return day
	}
	if _, err := time.Parse("15:04", rest[:5]); err != nil || rest[:5] == "00:00" {
		return day
	}
	return day + " " + rest[:5]
}

// short keeps text from outside to a line that cannot pose as markup.
func short(text string) string {
	text = strings.Join(strings.Fields(strings.NewReplacer("<", "(", ">", ")").Replace(text)), " ")
	if runes := []rune(text); len(runes) > maxText {
		text = string(runes[:maxText])
	}
	return text
}

// happened is the latest event in the courier's words, with where it was.
func happened(what, where string) string {
	return strings.Trim(short(what)+", "+short(where), ", ")
}
