package assistant

import (
	"fmt"
	"strings"
	"time"
)

const (
	listCard     = "list_card" // state: the list last asked for, and until when
	listCardFor  = time.Hour
	listCardRows = 4
	atPlace      = 0.3 // km from a place of theirs that counts as being there
	mailCardFor  = 12 * time.Hour
	mailCardLook = 100 // messages back
	pressingHead = mailMark + "This looks pressing:\n"
)

// CardItem is a line of a list on a card.
type CardItem struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Done bool   `json:"done,omitempty"`
}

// themed reports whether a card is a list or mail: for the user only.
func (c Card) themed() bool { return c.Kind == "todo" || c.Kind == "mail" }

// showList puts a list the user asked to see up as a card.
func (a *Assistant) showList(name string) error {
	return a.Store.SetState(listCard, fmt.Sprintf("%d %s", a.Now().Add(listCardFor).Unix(), oneLine(name)))
}

// listCards are the list asked for lately, and those named like a place where
// the user is. No list is up otherwise.
func (a *Assistant) listCards(now time.Time) ([]Card, error) {
	all, err := a.listed()
	if err != nil {
		return nil, err
	}
	var out []Card
	// What is ticked off while the card is up stays on it.
	add := func(id, name string, since, expires time.Time) {
		c := Card{ID: id, Kind: "todo", Expires: expires}
		for _, t := range all.items {
			ticked := t.Removed.IsZero() && !t.Done.IsZero() && !t.Done.Before(since)
			if (!t.Open() && !ticked) || !strings.EqualFold(t.List, name) {
				continue
			}
			c.Title = t.List
			if len(c.Items) < listCardRows {
				c.Items = append(c.Items, CardItem{t.ID, t.Text, ticked})
			} else if !ticked {
				c.More++
			}
		}
		if len(c.Items) > 0 {
			out = append(out, c)
		}
	}
	state, err := a.Store.State(listCard)
	if err != nil {
		return nil, err
	}
	var until int64
	stamped, name, _ := strings.Cut(state, " ")
	if _, err := fmt.Sscan(stamped, &until); err == nil && name != "" {
		add(fmt.Sprintf("list-%d", until), name, time.Unix(until, 0).Add(-listCardFor), time.Unix(until, 0))
	}
	near, err := a.NearHere()
	if err != nil {
		return out, nil // where the user is, is not known
	}
	for _, p := range near {
		if p.Km <= atPlace {
			add("here-"+p.ID+"-"+now.Format(time.DateOnly), p.Name, dayStart(now), now.Add(listCardFor))
		}
	}
	return out, nil
}

// mailCards are made from the messages about pressing mail, so that forgetting
// one takes its cards along.
func (a *Assistant) mailCards() ([]Card, error) {
	recent, err := a.Store.Recent("", mailCardLook)
	if err != nil {
		return nil, err
	}
	var out []Card
	for _, m := range recent {
		lines, ok := strings.CutPrefix(m.Content, pressingHead)
		if !ok || m.Role != "assistant" {
			continue
		}
		n := 0
		for line := range strings.SplitSeq(lines, "\n") {
			item, ok := strings.CutPrefix(line, "- ")
			if !ok {
				continue
			}
			from, rest, ok := strings.Cut(item, ": ")
			at := strings.LastIndex(rest, " (")
			if !ok || at < 0 {
				continue
			}
			n++
			c := Card{ID: fmt.Sprintf("mail-%s-%d", m.ID, n), Kind: "mail", Title: rest[:at], Text: from,
				Source: m.ID, Expires: m.At.Add(mailCardFor)}
			if box := a.account(strings.TrimSuffix(rest[at+2:], ")")); box != nil {
				c.Server = box.Server
			}
			out = append(out, c)
		}
	}
	return out, nil
}

// themedCards are the lists, mail and parcels.
func (a *Assistant) themedCards(now time.Time) ([]Card, error) {
	lists, err := a.listCards(now)
	if err != nil {
		return nil, err
	}
	mails, err := a.mailCards()
	if err != nil {
		return nil, err
	}
	boxes, err := a.parcelCards(now)
	return append(append(lists, mails...), boxes...), err
}
