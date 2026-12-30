package assistant

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"tuesdaisy/internal/store"
)

// skies are the kinds of weather that the page has a drawing for.
var skies = []string{"sun", "partly", "cloud", "fog", "rain", "snow", "storm", "night"}

const (
	maxDegrees = 150 // either way, in any unit
	// weatherLasts is how long drawn weather stays up; the page fades it before that.
	weatherLasts = 6 * time.Hour
)

func skyHelp() string {
	return `"sky":{"type":"string","enum":["` + strings.Join(skies, `","`) + `"],"description":"for a weather card, with temp, high and low; it is then drawn, and text is your comment; night is a clear one"},` +
		`"temp":{"type":"number","description":"degrees now, in the unit the user uses"},"high":{"type":"number"},"low":{"type":"number"},`
}

// weather is what a card is drawn from. Without a sky that is known and all
// three temperatures it is empty, and the card stays a plain one.
func (in input) weather() store.Weather {
	out := store.Weather{Sky: in.Sky}
	if !slices.Contains(skies, in.Sky) {
		return store.Weather{}
	}
	for _, d := range []struct {
		from *float64
		to   *int
	}{{in.Temp, &out.Temp}, {in.High, &out.High}, {in.Low, &out.Low}} {
		if d.from == nil || math.Abs(*d.from) > maxDegrees {
			return store.Weather{}
		}
		*d.to = int(math.Round(*d.from))
	}
	return out
}

// plainNote tells the model that its weather card could not be drawn.
func (in input) plainNote(w store.Weather) string {
	if in.Sky == "" || w.Sky != "" {
		return ""
	}
	return "; shown as plain text, as drawing the weather takes a known sky, temp, high and low"
}

// weatherEnd is when a card goes, which is sooner if it is drawn weather.
func weatherEnd(c store.Card) time.Time {
	if last := c.Created.Add(weatherLasts); c.Weather.Sky != "" && c.Expires.After(last) {
		return last
	}
	return c.Expires
}

func weatherText(w store.Weather) string {
	if w.Sky == "" {
		return ""
	}
	return fmt.Sprintf(" (%s, %d°, high %d°, low %d°)", w.Sky, w.Temp, w.High, w.Low)
}
