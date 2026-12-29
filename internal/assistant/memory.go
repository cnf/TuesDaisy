package assistant

import (
	"slices"
	"time"

	"tuesdaisy/internal/store"
)

const (
	goneDays      = 14 // how long a note that left view stays listed
	shownCleanups = 30
)

// Memory is what the user can inspect: what is in view, what recently left it,
// and what each cleanup did.
type Memory struct {
	Facts    []store.Note `json:"facts"`
	Open     []store.Note `json:"open"`
	Gone     []Item       `json:"gone"` // left view other than by a cleanup
	Cleanups []Tidying    `json:"cleanups"`
	Settings []Setting    `json:"settings"`
}

// Item is one note or event in that account.
type Item struct {
	Text   string `json:"text"`
	Was    string `json:"was,omitempty"` // before a change
	Until  string `json:"until,omitempty"`
	Why    string `json:"why,omitempty"`
	Source string `json:"source,omitempty"` // message it came from
	on     time.Time
}

// Tidying is one cleanup and its verdicts.
type Tidying struct {
	At      time.Time `json:"at"`
	From    time.Time `json:"from,omitzero"` // covered the log after From
	Through time.Time `json:"through"`       // up to here
	Cause   string    `json:"cause"`
	Added   []Item    `json:"added"`
	Changed []Item    `json:"changed"`
	Removed []Item    `json:"removed"`
}

func eventText(e store.Event) string {
	date := e.Start[:min(len(e.Start), len(time.DateOnly))]
	if e.Repeat != "" {
		date = "repeats from " + date
	}
	return "Calendar: " + e.Title + " (" + date + ")"
}

// Memory reads the store only, so it does not wait for a running exchange.
func (a *Assistant) Memory() (Memory, error) {
	out := Memory{Facts: []store.Note{}, Open: []store.Note{}, Gone: []Item{}, Cleanups: []Tidying{}}
	notes, err := a.Store.Notes()
	if err != nil {
		return out, err
	}
	if out.Settings, err = a.Settings(); err != nil {
		return out, err
	}
	events, err := a.Store.Events()
	if err != nil {
		return out, err
	}
	cleanups, err := a.Store.Cleanups()
	if err != nil {
		return out, err
	}

	// A cleanup stamps what it adds and retires with its own time.
	byTime := map[int64]*Tidying{}
	var from time.Time
	all := make([]*Tidying, len(cleanups))
	for i, c := range cleanups {
		all[i] = &Tidying{At: c.At, From: from, Through: c.Through, Cause: c.Cause, Added: []Item{}, Changed: []Item{}, Removed: []Item{}}
		byTime[c.At.UnixMilli()], from = all[i], c.Through
	}
	at := func(t time.Time) *Tidying {
		if t.IsZero() {
			return nil
		}
		return byTime[t.UnixMilli()]
	}

	byID := map[string]store.Note{}
	successor := map[string]bool{} // versions that replaced another in a cleanup
	for _, n := range notes {
		byID[n.ID] = n
	}
	now := a.Now()
	today, cutoff := Today(now), now.AddDate(0, 0, -goneDays)
	for _, n := range notes {
		next, replaced := byID[n.ReplacedBy]
		switch c := at(n.Retired); {
		case n.Retired.IsZero():
			switch {
			case n.Until != "" && n.Until < today:
				if n.Until >= Today(cutoff) {
					ended, _ := time.ParseInLocation(time.DateOnly, n.Until, now.Location())
					out.Gone = append(out.Gone, Item{Text: n.Text, Until: n.Until, Why: "expired", Source: n.Source, on: ended})
				}
			case n.Kind == "fact":
				out.Facts = append(out.Facts, n)
			default:
				out.Open = append(out.Open, n)
			}
		case c != nil && replaced:
			successor[next.ID] = true
			c.Changed = append(c.Changed, Item{Text: next.Text, Was: was(n, next), Until: next.Until, Why: next.Reason, Source: next.Source})
		case c != nil:
			c.Removed = append(c.Removed, Item{Text: n.Text, Why: n.RetireReason, Source: n.Source})
		case n.Retired.After(cutoff):
			why := "dropped in chat: " + n.RetireReason
			if replaced {
				why = "corrected in chat to: " + next.Text
			}
			out.Gone = append(out.Gone, Item{Text: n.Text, Why: why, Source: n.Source, on: n.Retired})
		}
	}
	for _, n := range notes {
		if c := at(n.Created); c != nil && !successor[n.ID] {
			c.Added = append(c.Added, Item{Text: n.Text, Until: n.Until, Why: n.Reason, Source: n.Source})
		}
	}
	for _, e := range events {
		if c := at(e.Created); c != nil {
			c.Added = append(c.Added, Item{Text: eventText(e), Why: e.Reason, Source: e.Source})
		}
		if c := at(e.Retired); c != nil {
			c.Removed = append(c.Removed, Item{Text: eventText(e), Why: e.RetireReason, Source: e.Source})
		}
	}

	slices.SortStableFunc(out.Gone, func(x, y Item) int { return y.on.Compare(x.on) })
	for _, c := range slices.Backward(all) {
		if len(out.Cleanups) == shownCleanups {
			break
		}
		out.Cleanups = append(out.Cleanups, *c)
	}
	return out, nil
}

// was describes the version a change replaced.
func was(old, next store.Note) string {
	if old.Text != next.Text {
		return old.Text
	}
	if old.Until == "" {
		return "no end date"
	}
	return "until " + old.Until
}
