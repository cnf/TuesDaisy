package assistant

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"time"

	"tuesdaisy/internal/calendar"
)

const (
	maxCards   = 5
	cardsAhead = 24 * time.Hour
	// openEnded is how long a card stays after the start of an event whose end
	// is not known.
	openEnded = time.Hour
)

// Card is a small note that is on screen for a while.
type Card struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"` // "event", "remind" or "check"
	Title     string    `json:"title"`
	Location  string    `json:"location,omitempty"`
	At        time.Time `json:"at"`
	End       time.Time `json:"end,omitzero"` // exclusive; left out if not known
	AllDay    bool      `json:"all_day,omitempty"`
	Tentative bool      `json:"tentative,omitempty"`
	Expires   time.Time `json:"expires_at"`
}

// ErrNoCard is returned when no card with that ID is up.
var ErrNoCard = errors.New("no such card is up")

func eventCard(e calendar.Event) Card {
	c := Card{Kind: "event", Title: e.Title, Location: e.Location, At: e.Start, End: e.End, AllDay: e.AllDay, Tentative: e.Tentative, Expires: e.End}
	if !e.End.After(e.Start) {
		c.End, c.Expires = time.Time{}, e.Start.Add(openEnded)
	}
	// The start is part of the ID, so a hidden event that moves shows again.
	if e.ID != "" {
		c.ID = fmt.Sprintf("%s-%d", e.ID, e.Start.Unix())
	} else {
		// Feeds repeat an event that is in several calendars; this makes it one card.
		sum := sha256.Sum256(fmt.Appendf(nil, "%d %t %s", e.Start.Unix(), e.AllDay, e.Title))
		c.ID = fmt.Sprintf("f%x", sum[:10])
	}
	if c.Title == "" {
		c.Title = "(no title)"
	}
	return c
}

// allCards returns every card that is not hidden: soonest first, with all-day
// events last so that they cannot push out an appointment.
func (a *Assistant) allCards(now time.Time) ([]Card, error) {
	hidden, err := a.Store.HiddenCards(now)
	if err != nil {
		return nil, err
	}
	events, err := a.calendarEvents(now.Add(-openEnded), now.Add(cardsAhead))
	if err != nil {
		return nil, err
	}
	waiting, err := a.Store.Waiting()
	if err != nil {
		return nil, err
	}
	out := []Card{}
	add := func(c Card) {
		if c.Expires.After(now) && !hidden[c.ID] && !slices.ContainsFunc(out, func(o Card) bool { return o.ID == c.ID }) {
			out = append(out, c)
		}
	}
	for _, e := range events {
		add(eventCard(e))
	}
	for _, t := range waiting {
		if t.At.Before(now.Add(cardsAhead)) {
			add(Card{ID: t.ID, Kind: t.Kind, Title: t.Text, At: t.At, Expires: t.At})
		}
	}
	slices.SortStableFunc(out, func(x, y Card) int {
		if x.AllDay != y.AllDay {
			if y.AllDay {
				return -1
			}
			return 1
		}
		return x.At.Compare(y.At)
	})
	return out, nil
}

// Cards returns what is worth having in view now. It does not involve a model.
func (a *Assistant) Cards() ([]Card, error) {
	all, err := a.allCards(a.Now())
	return all[:min(len(all), maxCards)], err
}

// HideCard takes a card off the screen. What it stands for is left alone.
func (a *Assistant) HideCard(id string) error {
	now := a.Now()
	all, err := a.allCards(now)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(all, func(c Card) bool { return c.ID == id })
	if i < 0 {
		return ErrNoCard
	}
	return a.Store.HideCard(id, all[i].Expires, now)
}
