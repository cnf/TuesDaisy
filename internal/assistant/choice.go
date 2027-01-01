package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"tuesdaisy/internal/results"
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
	Kind    string    `json:"kind"` // "trains" or "results"
	Title   string    `json:"title"`
	URL     string    `json:"url"` // about where it came from
	AsOf    time.Time `json:"as_of"`
	Options []Option  `json:"options"`
	Earlier bool      `json:"earlier"` // more can be asked for
	Later   bool      `json:"later"`
	// Suggested is the ID of the option the assistant would take, if it said so.
	Suggested string `json:"suggested,omitempty"`
	// Message is the reply that a list of results belongs to. It goes back there
	// when it is dismissed.
	Message string          `json:"message,omitempty"`
	List    json.RawMessage `json:"list,omitempty"`

	stored store.Choice
	found  offered
}

// offered is how a choice is stored.
type offered struct {
	trains.Found
	Suggested string          `json:"suggested,omitempty"`
	Message   string          `json:"message,omitempty"`
	List      json.RawMessage `json:"list,omitempty"`
}

var suggestTool = tool("suggest_option", "Mark the option you would take, of the trains in the panel. It only marks it; they decide.",
	`"id":{"type":"string","description":"id of the option"}`, `"id"`)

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
	if c.found.Message != "" {
		return c.results(now), nil
	}
	for _, j := range c.found.Journeys {
		if j.Leaves().After(now) {
			c.Options = append(c.Options, Option{j.ID(), j})
			if j.ID() == c.found.Suggested {
				c.Suggested = c.found.Suggested
			}
		}
	}
	if len(c.Options) == 0 {
		return nil, nil
	}
	c.Title = c.found.From + " → " + c.found.To
	c.Earlier, c.Later = c.found.Earlier != "", c.found.Later != ""
	return c, nil
}

// results is the choice as a list of results, or nil once the day is over.
func (c *Choice) results(now time.Time) *Choice {
	var list results.List
	if c.AsOf.Before(dayStart(now)) || json.Unmarshal(c.found.List, &list) != nil {
		return nil
	}
	c.Kind, c.URL, c.Title, c.Message, c.List = "results", "", list.Title, c.found.Message, c.found.List
	return c
}

// pin keeps the list of a reply on screen while the user talks about it. Trains
// stay instead if there are any, as those are nowhere else.
func (a *Assistant) pin(reply store.Message) error {
	c, err := a.Choice()
	if err != nil || (c != nil && c.Kind != "results") {
		return err
	}
	data, err := json.Marshal(offered{Message: reply.ID, List: json.RawMessage(reply.List)})
	if err != nil {
		return err
	}
	return a.Store.SetChoice(store.Choice{ID: store.NewID("o"), Source: reply.ID, Data: string(data), Created: reply.At})
}

var closeTool = tool("close_results", "Close the panel: put the list, comparison or menu in it back in the chat, when the user asks, or once they have settled on something or have moved on to another subject. Not while they may still be comparing.", "", "")

func (a *Assistant) closeResults() (string, error) {
	c, err := a.Choice()
	if err != nil {
		return "", err
	}
	if c == nil || c.Kind != "results" {
		return "", errors.New("there is no list, comparison or menu in the panel")
	}
	return "put back in the chat", a.closeChoice()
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
	if c == nil || c.ID != id || c.Kind != "trains" {
		return ErrNoChoice
	}
	if c.found.Found, err = a.Trains.More(ctx, c.found.Found, later); err != nil {
		return err
	}
	return a.update(c)
}

// update stores what was changed in a choice.
func (a *Assistant) update(c *Choice) error {
	data, err := json.Marshal(c.found)
	if err != nil {
		return err
	}
	// It can have been picked, or changed elsewhere, in the meantime.
	if ok, err := a.Store.UpdateChoice(c.stored, string(data)); err != nil || ok {
		return err
	}
	return ErrNoChoice
}

// suggest marks the option the assistant would take.
func (a *Assistant) suggest(id string) (string, error) {
	c, _, err := a.option(id)
	if err != nil {
		return "", err
	}
	c.found.Suggested = id
	return "marked as your pick", a.update(c)
}

// choiceLines tells the model what is waiting to be picked.
func (a *Assistant) choiceLines() (string, error) {
	c, err := a.Choice()
	if err != nil || c == nil {
		return "", err
	}
	if c.Kind == "results" {
		return "In the panel now: '" + c.Title + "', from an earlier reply.\n", nil
	}
	return "In the panel now: trains to pick from, looked up " + c.AsOf.In(a.Now().Location()).Format(stamp) + ":\n" + c.lines(), nil
}

func (c *Choice) lines() string {
	var b strings.Builder
	for _, o := range c.Options {
		mark := ""
		if o.ID == c.Suggested {
			mark = " (your pick)"
		}
		fmt.Fprintf(&b, "- [%s] %s%s\n", o.ID, tripText(o.Journey), mark)
	}
	return b.String()
}
