package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"tuesdaisy/internal/store"
	"tuesdaisy/internal/trains"
)

// ErrNoChoice is returned when what was picked from is no longer on screen.
var ErrNoChoice = errors.New("that is no longer on screen; ask again")

// Option is one of the things to pick from.
type Option struct {
	ID string `json:"id"`
	trains.Journey
}

// Choice is what the user can pick from, on screen until they do. There is one
// at a time.
type Choice struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"` // "trains"
	Title   string    `json:"title"`
	URL     string    `json:"url"` // about where it came from
	AsOf    time.Time `json:"as_of"`
	Options []Option  `json:"options"`
	Earlier bool      `json:"earlier"` // more can be asked for
	Later   bool      `json:"later"`

	stored store.Choice
	found  trains.Found
}

// offer puts journeys on screen in place of what was there.
func (a *Assistant) offer(found trains.Found, source string) error {
	data, err := json.Marshal(found)
	if err != nil {
		return err
	}
	return a.Store.SetChoice(store.Choice{ID: store.NewID("o"), Source: source, Data: string(data), Created: a.Now().UTC().Truncate(time.Millisecond)})
}

// Choice returns what there is to pick from now, or nil. Trains that have left
// are not in it.
func (a *Assistant) Choice() (*Choice, error) {
	stored, err := a.Store.Choice()
	if err != nil || stored.ID == "" {
		return nil, err
	}
	c := &Choice{ID: stored.ID, Kind: "trains", URL: trains.Sources, AsOf: stored.Created, stored: stored}
	if err := json.Unmarshal([]byte(stored.Data), &c.found); err != nil {
		return nil, err
	}
	now := a.Now()
	for _, j := range c.found.Journeys {
		if j.Leaves().After(now) {
			c.Options = append(c.Options, Option{j.ID(), j})
		}
	}
	if len(c.Options) == 0 {
		return nil, nil
	}
	c.Title = c.found.From + " → " + c.found.To
	c.Earlier, c.Later = c.found.Earlier != "", c.found.Later != ""
	return c, nil
}

// option finds one that is on screen, by its ID.
func (a *Assistant) option(id string) (*Choice, trains.Journey, error) {
	c, err := a.Choice()
	if err != nil {
		return nil, trains.Journey{}, err
	}
	if c != nil {
		if i := slices.IndexFunc(c.Options, func(o Option) bool { return o.ID == id }); i >= 0 {
			return c, c.Options[i].Journey, nil
		}
	}
	return nil, trains.Journey{}, ErrNoChoice
}

// Pick makes a card of the option the user tapped, and clears the rest away. No
// model is involved.
func (a *Assistant) Pick(id string) error {
	c, j, err := a.option(id)
	if err != nil {
		return err
	}
	card := store.Card{ID: store.NewID("k"), Source: c.stored.Source}
	if err := a.tripCard(&card, c, j); err != nil {
		return err
	}
	// The limit is on what the assistant puts up by itself.
	if err := a.place(card, card.ID, "", 0); err != nil {
		return err
	}
	return a.Store.RemoveChoice(c.ID)
}

// Dismiss takes a choice off the screen.
func (a *Assistant) Dismiss(id string) error { return a.Store.RemoveChoice(id) }

// closeChoice takes away whatever is there to pick from.
func (a *Assistant) closeChoice() error {
	c, err := a.Store.Choice()
	if err != nil {
		return err
	}
	return a.Store.RemoveChoice(c.ID)
}

// More adds earlier or later options, when the user asks for them.
func (a *Assistant) More(ctx context.Context, id string, later bool) error {
	c, err := a.Choice()
	if err != nil {
		return err
	}
	if c == nil || c.ID != id {
		return ErrNoChoice
	}
	found, err := a.Trains.More(ctx, c.found, later)
	if err != nil {
		return err
	}
	data, err := json.Marshal(found)
	if err != nil {
		return err
	}
	// It can have been picked, or added to elsewhere, in the meantime.
	if ok, err := a.Store.UpdateChoice(c.stored, string(data)); err != nil || ok {
		return err
	}
	return ErrNoChoice
}

// choiceLines tells the model what is waiting to be picked.
func (a *Assistant) choiceLines() (string, error) {
	c, err := a.Choice()
	if err != nil || c == nil {
		return "", err
	}
	return "Trains on the user's screen to pick from, looked up " + c.AsOf.Local().Format(stamp) + ":\n" + c.lines(), nil
}

func (c *Choice) lines() string {
	var b strings.Builder
	for _, o := range c.Options {
		fmt.Fprintf(&b, "- [%s] %s\n", o.ID, tripText(o.Journey))
	}
	return b.String()
}
