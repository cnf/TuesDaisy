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
	maxTrainSearches = 4 // per exchange
	maxTripDays      = 60
	afterTrip        = time.Hour // a train can be late
)

var trainTool = tool("train_search", "Find train journeys between two stations, in many countries. Name the station rather than the town if there are several. What is found goes on the user's screen by itself, in place of an earlier search, for them to pick one, which becomes a ticket. If they tell you which one instead, pass its id to show_card as trip.",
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
	if len(found.Journeys) == 0 {
		return "no trains found around that time", nil
	}
	if err := a.offer(found, t.current); err != nil {
		return "", err
	}
	c, err := a.Choice()
	if err != nil {
		return "", err
	}
	if c == nil {
		return "all trains found have left; search for a later time", nil
	}
	return c.lines() + "The user now sees these on screen, with all details, and can pick one there. If you would take one, mark it with suggest_option first. Do not list them again: say in a line or two which you would take and why. Times are local to each station.", nil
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
func (a *Assistant) tripCard(card *store.Card, c *Choice, j trains.Journey) error {
	if j.Leaves().After(a.Now().AddDate(0, 0, maxTripDays)) {
		return fmt.Errorf("a ticket is for a journey in the next %d days", maxTripDays)
	}
	data, err := json.Marshal(j)
	if err != nil {
		return err
	}
	first, last := j.Legs[0], j.Legs[len(j.Legs)-1]
	card.Title, card.Weather = fmt.Sprintf("%s to %s, %s", first.From, last.To, first.Date), store.Weather{}
	card.Trip, card.URL, card.At, card.Expires = string(data), trains.Sources, j.Leaves(), j.Arrives().Add(afterTrip)
	card.Created = c.AsOf // the times are from then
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
