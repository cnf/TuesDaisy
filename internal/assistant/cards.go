package assistant

import (
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/flights"
	"tuesdaisy/internal/store"
	"tuesdaisy/internal/trains"
)

const (
	maxCards   = 5
	cardsAhead = 24 * time.Hour
	// openEnded is how long a card stays after the start of an event whose end
	// is not known.
	openEnded = time.Hour

	maxOwnCards  = 3 // the assistant's, which leaves room for what is coming up
	maxCardDays  = 3
	maxCardTitle = 80
	maxCardText  = 200
)

// Card is a small note that is on screen for a while.
type Card struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"` // "event", "remind", "check", or "note" for one the assistant wrote
	Title     string    `json:"title"`
	Text      string    `json:"text,omitempty"`
	URL       string    `json:"url,omitempty"`  // where the text came from
	AsOf      time.Time `json:"as_of,omitzero"` // when the text was written
	Location  string    `json:"location,omitempty"`
	At        time.Time `json:"at,omitzero"`
	End       time.Time `json:"end,omitzero"` // exclusive; left out if not known
	AllDay    bool      `json:"all_day,omitempty"`
	Tentative bool      `json:"tentative,omitempty"`
	Expires   time.Time `json:"expires_at"`

	Weather store.Weather   `json:"weather,omitzero"`
	Flight  calendar.Flight `json:"flight,omitzero"`
	Live    *flights.Status `json:"live,omitempty"` // how that flight is doing

	Trip   *trains.Journey `json:"trip,omitempty"`
	Parcel *ParcelCard     `json:"parcel,omitempty"`

	Since  time.Time  `json:"since,omitzero"`   // when a timer was set
	Items  []CardItem `json:"items,omitempty"`  // of a list
	More   int        `json:"more,omitempty"`   // and how many are not shown
	Source string     `json:"source,omitempty"` // the message a mail card is from
	Server string     `json:"server,omitempty"` // and that of its mail account

	own  string    // ID of the assistant's card behind it, if any
	over time.Time // when what it stands for is over, if that is after Expires
}

// ErrNoCard is returned when no card with that ID is up.
var ErrNoCard = errors.New("no such card is up")

func eventCard(e calendar.Event) Card {
	c := Card{Kind: "event", Title: e.Title, Location: e.Location, At: e.Start, End: e.End, AllDay: e.AllDay, Tentative: e.Tentative, Expires: e.End, Flight: e.Flight}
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

// eventKey names an event in any calendar.
func eventKey(e calendar.Event) string {
	if e.ID != "" {
		return e.ID
	}
	return eventCard(e).ID
}

// eventFor finds the event a card stands for. It is nil if that is gone.
func (a *Assistant) eventFor(c store.Card, loc *time.Location) (*calendar.Event, error) {
	links := a.Connected()
	for _, o := range links.Outside {
		if e, ok := o.Event(c.Event, loc); ok {
			return &e, nil
		}
	}
	live, err := a.Store.LiveEvents()
	if err != nil {
		return nil, err
	}
	for _, s := range live {
		if s.UID == c.Event {
			if s.Repeat == "" {
				e, err := calendar.FromStored(s, loc)
				return &e, err
			}
			y, m, d := c.At.In(loc).Date()
			day := time.Date(y, m, d, 0, 0, 0, 0, loc)
			found, err := calendar.Occurrences(s, day, day.AddDate(0, 0, 1))
			i := slices.IndexFunc(found, func(e calendar.Event) bool { return !e.Start.Before(day) })
			if err != nil || i < 0 {
				return nil, err
			}
			return &found[i], nil
		}
	}
	at := c.At.In(loc)
	for _, e := range links.Calendars.Events(at, at.Add(time.Minute)) {
		if eventKey(e) == c.Event {
			return &e, nil
		}
	}
	return nil, nil
}

// ownCards returns the assistant's cards that are up.
func (a *Assistant) ownCards(now time.Time) ([]Card, error) {
	hidden, err := a.Store.HiddenCards(now)
	if err != nil {
		return nil, err
	}
	stored, err := a.Store.Cards()
	if err != nil {
		return nil, err
	}
	var out []Card
	for _, s := range stored {
		c := Card{ID: s.ID, Kind: "note", Title: s.Title, Text: s.Text, URL: s.URL, AsOf: s.Created, At: s.At, Expires: s.Expires, Weather: s.Weather, Trip: tripOf(s)}
		if s.Event != "" {
			e, err := a.eventFor(s, now.Location())
			if err != nil {
				return nil, err
			}
			if e == nil {
				continue
			}
			c = a.flightCard(*e)
			c.over = c.Expires
			if s.Expires.Before(c.Expires) {
				c.Expires = s.Expires
			}
		}
		c.own = s.ID
		if c.Expires.After(now) && !hidden[c.ID] {
			out = append(out, c)
		}
	}
	return out, nil
}

// cardLines tells the model which of its cards are up.
func cardLines(cards []Card, loc *time.Location) string {
	if len(cards) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Your cards on screen:\n")
	for _, c := range cards {
		if c.themed() {
			continue // the lists are told of anyway, and mail is outside text
		}
		fmt.Fprintf(&b, "- [%s] %s%s", c.own, c.Title, weatherText(c.Weather))
		if c.Text != "" {
			b.WriteString(": " + c.Text)
		}
		if c.Trip != nil {
			b.WriteString(" " + tripText(*c.Trip))
		}
		if !c.AsOf.IsZero() {
			b.WriteString(" (as of " + c.AsOf.In(loc).Format(stamp) + ")")
		}
		b.WriteString(", until " + c.Expires.In(loc).Format(stamp) + "\n")
	}
	return b.String()
}

// cardText makes one line of what a model wrote, which cannot pose as markup.
func cardText(text string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("<", "(", ">", ")").Replace(text)), " ")
}

// noteCard fills in a card that does not stand for an event.
func (a *Assistant) noteCard(t *turn, in input, card *store.Card) (err error) {
	card.Title, card.Text, card.Weather = cardText(in.Title), cardText(in.Text), in.weather()
	if card.Title == "" || len([]rune(card.Title)) > maxCardTitle || len([]rune(card.Text)) > maxCardText {
		return fmt.Errorf("a card has a title of at most %d characters and a text of at most %d", maxCardTitle, maxCardText)
	}
	if in.Trip != "" {
		if len(t.web) > 0 {
			card.Text = "" // it could come from a page, which the card would not name
		}
		c, j, err := a.option(in.Trip)
		if err != nil {
			return err
		}
		return a.tripCard(card, c, j)
	}
	card.Expires = weatherEnd(*card)
	if in.At != "" {
		_, at, allDay, err := when(in.At, a.Now().Location())
		if err != nil || allDay {
			return errors.New("at must be yyyy-mm-dd HH:MM")
		}
		card.At = at.UTC().Truncate(time.Millisecond)
	}
	card.URL, err = a.cardSource(t, in.URL)
	return err
}

func (a *Assistant) showCard(t *turn, in input) (string, error) {
	now := a.Now()
	if in.Trip != "" {
		in.EventStart, in.Until = "", now.Add(time.Hour).Format(time.RFC3339) // the journey tells
	}
	_, until, allDay, err := when(in.Until, now.Location())
	if err != nil || allDay {
		return "", errors.New("until must be yyyy-mm-dd HH:MM")
	}
	if !until.After(now) || until.After(now.AddDate(0, 0, maxCardDays)) {
		return "", fmt.Errorf("until must be in the next %d days; it is now %s", maxCardDays, now.Format(stamp))
	}
	card := store.Card{ID: store.NewID("k"), Created: now.UTC().Truncate(time.Millisecond), Expires: until.UTC().Truncate(time.Millisecond), Source: t.current}
	shown := card.ID
	if in.EventStart != "" {
		e, err := a.findEvent(in.EventStart, in.Title, now.Location())
		if err != nil {
			return "", err
		}
		card.Event, card.At, shown = eventKey(e), e.Start.UTC(), eventCard(e).ID
	} else {
		if err := a.noteCard(t, in, &card); err != nil {
			return "", err
		}
	}
	if err := a.place(card, shown, in.Replaces, maxOwnCards); err != nil {
		return "", err
	}
	if card.Trip != "" {
		return "on screen as " + card.ID, a.closeChoice()
	}
	return "on screen as " + card.ID + in.plainNote(card.Weather), nil
}

// place puts a card up in place of another one, if that is given, and of those
// about the same thing. A limit holds for how many there can be, unless it is 0.
func (a *Assistant) place(card store.Card, shown, instead string, limit int) error {
	now := a.Now()
	up, err := a.ownCards(now)
	if err != nil {
		return err
	}
	stored, err := a.Store.Cards()
	if err != nil {
		return err
	}
	if instead != "" && !slices.ContainsFunc(up, func(c Card) bool { return c.own == instead }) {
		return fmt.Errorf("no card %q of yours is up", instead)
	}
	// A second card about the same thing is an update, asked for or not.
	var replaces []string
	for _, s := range stored {
		if s.ID == instead || (s.Event == card.Event && strings.EqualFold(s.Title, card.Title)) {
			replaces = append(replaces, s.ID)
		}
	}
	left := slices.DeleteFunc(up, func(c Card) bool { return slices.Contains(replaces, c.own) })
	if limit > 0 && len(left) >= limit {
		return fmt.Errorf("you already have %d cards up; replace or remove one", limit)
	}
	if err := a.Store.SetCard(card, replaces, now); err != nil {
		return err
	}
	return a.Store.ShowCard(shown)
}

// findEvent finds the event that starts at start, by title if there are more.
func (a *Assistant) findEvent(start, title string, loc *time.Location) (calendar.Event, error) {
	_, at, allDay, err := when(start, loc)
	if err != nil {
		return calendar.Event{}, fmt.Errorf("event_start: %w", err)
	}
	at = at.In(loc)
	events, err := a.calendarEvents(at, at.Add(time.Minute))
	if err != nil {
		return calendar.Event{}, err
	}
	events = slices.DeleteFunc(events, func(e calendar.Event) bool { return e.AllDay != allDay || !e.Start.Equal(at) })
	if i := slices.IndexFunc(events, func(e calendar.Event) bool { return strings.EqualFold(e.Title, strings.TrimSpace(title)) }); i >= 0 {
		return events[i], nil
	}
	if len(events) != 1 {
		return calendar.Event{}, fmt.Errorf("%d events start then; give the start and title as the calendar lists them", len(events))
	}
	return events[0], nil
}

// cardSource checks the address a card names. Text from the web must name one
// that was read in this turn.
func (a *Assistant) cardSource(t *turn, raw string) (string, error) {
	key := ""
	if raw != "" {
		if key = address(raw); key == "" {
			return "", fmt.Errorf("not a web address: %q", raw)
		}
	}
	if len(t.web) > 0 && !slices.Contains(t.web, key) {
		return "", errors.New("give the address you got this from as url, as you saw it in this turn")
	}
	if key == "" {
		return "", nil
	}
	if ok, err := a.mayOpen(key); err != nil {
		return "", err
	} else if !ok {
		return "", errors.New("url must be an address you have read")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	return raw, nil
}

func (a *Assistant) removeCard(id string) (string, error) {
	up, err := a.ownCards(a.Now())
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(up, func(c Card) bool { return c.own == id }) {
		return "", fmt.Errorf("no card %q of yours is up", id)
	}
	return "removed", a.Store.RemoveCard(id)
}

// rank puts what has a time first, and all-day events last.
func (c Card) rank() int {
	switch {
	case c.themed(): // asked for or pressing, so before the rest
		return 0
	case c.Parcel != nil && c.Parcel.Step > 2: // today, most likely
		return 0
	case c.AllDay:
		return 2
	case c.At.IsZero():
		return 1
	}
	return 0
}

// allCards returns every card that is not hidden, in order: soonest first, then
// those without a time, then all-day events.
func (a *Assistant) allCards(now time.Time) ([]Card, error) {
	hidden, err := a.Store.HiddenCards(now)
	if err != nil {
		return nil, err
	}
	events, err := a.calendarEvents(now.Add(-flightLate), now.Add(cardsAhead)) // a late flight is still on
	if err != nil {
		return nil, err
	}
	waiting, err := a.Store.Waiting()
	if err != nil {
		return nil, err
	}
	own, err := a.ownCards(now)
	if err != nil {
		return nil, err
	}
	out := append([]Card{}, own...)
	add := func(c Card) {
		if c.Expires.After(now) && !hidden[c.ID] && !slices.ContainsFunc(out, func(o Card) bool { return o.ID == c.ID }) {
			out = append(out, c)
		}
	}
	// The assistant's own planning is not for the user, unless it put up a card.
	events = slices.DeleteFunc(events, func(e calendar.Event) bool { return e.Calendar == "own" })
	for _, e := range events {
		add(a.flightCard(e))
	}
	for _, t := range waiting {
		if t.At.Before(now.Add(cardsAhead)) {
			add(Card{ID: t.ID, Kind: t.Kind, Title: t.Text, At: t.At, Since: t.Created, Expires: t.At})
		}
	}
	themed, err := a.themedCards(now)
	if err != nil {
		return nil, err
	}
	for _, c := range themed {
		add(c)
	}
	slices.SortStableFunc(out, func(x, y Card) int {
		return cmp.Or(cmp.Compare(x.rank(), y.rank()), x.At.Compare(y.At))
	})
	return out, nil
}

// Cards returns what is worth having in view now. It does not involve a model.
// The assistant's own cards always have a place; the rest fill what is left.
func (a *Assistant) Cards() ([]Card, error) {
	all, err := a.allCards(a.Now())
	if err != nil {
		return nil, err
	}
	room := maxCards
	for _, c := range all {
		if c.own != "" {
			room--
		}
	}
	return slices.DeleteFunc(all, func(c Card) bool {
		if c.own != "" {
			return false
		}
		room--
		return room < 0
	}), nil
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
	until := all[i].Expires
	if all[i].over.After(until) {
		until = all[i].over
	}
	return a.Store.HideCard(id, until, now)
}
