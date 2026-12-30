package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"tuesdaisy/internal/store"
	"tuesdaisy/internal/trains"
)

const (
	maxTrainSearches = 4   // per exchange
	keptTrips        = 100 // found journeys that a card can still be made of
	maxTripDays      = 60
	afterTrip        = time.Hour // a train can be late
)

var trainTool = tool("train_search", "Find train journeys between two stations, in many countries. Name the station rather than the town if there are several. To put one on screen as a ticket, pass its id to show_card as trip; search again if you no longer see the ids.",
	`"from":{"type":"string","description":"station"},"to":{"type":"string","description":"station"},`+
		`"start":{"type":"string","description":"yyyy-mm-dd HH:MM on the clock there: leave at this time or later; omit for now"},`+
		`"arrive":{"type":"boolean","description":"true if start is when to be there instead"}`, `"from","to"`)

func (a *Assistant) trainSearch(ctx context.Context, t *turn, in input) (string, error) {
	if a.Trains == nil {
		return "", errors.New("train search is not set up")
	}
	// The service asks to be consulted before it gets automated requests.
	if t.unattended {
		return "", errors.New("trains can only be looked up when the user asks in the chat")
	}
	if t.trains++; t.trains > maxTrainSearches {
		return "", fmt.Errorf("at most %d train searches per message", maxTrainSearches)
	}
	found, err := a.Trains.Search(ctx, in.From, in.To, in.Start, in.Arrive)
	if err != nil {
		return "", err
	}
	if len(found) == 0 {
		return "no trains found around that time", nil
	}
	if a.trips == nil || len(a.trips) > keptTrips {
		a.trips = map[string]trains.Journey{}
	}
	var b strings.Builder
	for _, j := range found {
		id := store.NewID("j")
		a.trips[id] = j
		fmt.Fprintf(&b, "- [%s] %s\n", id, tripText(j))
	}
	return b.String() + "Times are local to each station. Show several as a Markdown table with the columns Leaves, Arrives, Train and Changes, and leave out the ids; say below it whether the times are live or from the timetable. The data is from Transitous; when you list trains in your reply, end with this link: [sources](" + trains.Sources + ")", nil
}

func tripText(j trains.Journey) string {
	at := func(station, clock, track string) string {
		if track != "" {
			track = " track " + track
		}
		return station + " " + clock + track
	}
	var parts []string
	for _, l := range j.Legs {
		times := "timetable"
		if l.Live {
			times = fmt.Sprintf("live; planned %s to %s", l.PlannedDepart, l.PlannedArrive)
		}
		parts = append(parts, fmt.Sprintf("%s, %s: %s to %s (%s)", l.Train, l.Operator, at(l.From, l.Depart, l.Track), at(l.To, l.Arrive, l.ToTrack), times))
	}
	return j.Legs[0].Date + " " + strings.Join(parts, ", then ")
}

// tripCard fills a card in from a journey that was found, so that no time on it
// comes from the model.
func (a *Assistant) tripCard(card *store.Card, id string) error {
	j, ok := a.trips[id]
	if !ok {
		return fmt.Errorf("no train journey %q; search again", id)
	}
	if !j.Arrives().After(card.Created) || j.Leaves().After(card.Created.AddDate(0, 0, maxTripDays)) {
		return fmt.Errorf("a ticket is for a journey in the next %d days", maxTripDays)
	}
	data, err := json.Marshal(j)
	if err != nil {
		return err
	}
	first, last := j.Legs[0], j.Legs[len(j.Legs)-1]
	card.Title, card.Weather = fmt.Sprintf("%s to %s, %s", first.From, last.To, first.Date), store.Weather{}
	card.Trip, card.URL, card.At, card.Expires = string(data), trains.Sources, j.Leaves(), j.Arrives().Add(afterTrip)
	return nil
}

// tripOf reads the journey of a stored card, if it has one.
func tripOf(c store.Card) *trains.Journey {
	var j trains.Journey
	if c.Trip == "" || json.Unmarshal([]byte(c.Trip), &j) != nil || len(j.Legs) == 0 {
		return nil
	}
	return &j
}
