// Package results makes a list to show of records that a data provider gave. All
// facts in it are copied from the record; only the notes are the assistant's.
package results

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	maxText   = 200 // characters of one fact
	maxLink   = 1000
	maxParts  = 3 // of a list within a record
	maxNested = 4
)

// Record is one thing that was found.
type Record struct {
	Fields   map[string]any
	Currency string // of the whole answer, if the record has none itself
	Source   string // the provider
}

// Item is a record as it is shown. What is not known is empty.
type Item struct {
	Title   string   `json:"title"`
	Pick    bool     `json:"pick,omitempty"` // the assistant would take this one
	Note    string   `json:"note,omitempty"` // in the assistant's words
	Kind    string   `json:"kind,omitempty"`
	Score   string   `json:"score,omitempty"`
	Count   string   `json:"count,omitempty"` // of the reviews behind the score
	Price   string   `json:"price,omitempty"`
	Fields  []Field  `json:"fields,omitempty"` // others that the assistant asked for
	Closed  string   `json:"closed,omitempty"` // for good, or for now
	When    string   `json:"when,omitempty"`
	Place   string   `json:"place,omitempty"`
	Address string   `json:"address,omitempty"`
	Open    string   `json:"open,omitempty"` // hours on the day that matters
	Shut    bool     `json:"shut,omitempty"` // closed that day
	Week    []Hours  `json:"week,omitempty"`
	Phone   string   `json:"phone,omitempty"`
	Call    string   `json:"call,omitempty"` // the number to dial
	Map     string   `json:"map,omitempty"`
	Links   []string `json:"links,omitempty"`
}

// Field is a fact under the name that the source has for it.
type Field struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Own   bool   `json:"own,omitempty"` // the assistant filled it in; not from a source
}

// List is what goes with a reply.
type List struct {
	Title  string `json:"title"`
	Source string `json:"source,omitempty"`
	Lead   string `json:"lead,omitempty"` // what to compare by: "score", "price", "when" or nothing
	Look   string `json:"look,omitempty"` // Menu, or nothing for the usual one
	Items  []Item `json:"items"`
	Rows   []Row  `json:"rows,omitempty"` // if they are shown side by side
	// From is where the list starts in the text of the message, which has it too.
	From int `json:"from"`
}

// Menu is the look for places to eat.
const Menu = "menu"

// Dress gives the list a look of its own, if it has the facts for it. A menu is
// for places, so most need an address.
func (l *List) Dress(look string) {
	places := 0
	for _, one := range l.Items {
		if one.Address != "" {
			places++
		}
	}
	if look == Menu && len(l.Rows) == 0 && 2*places > len(l.Items) {
		l.Look = Menu
	}
}

// Arrange settles what the items are compared by: when for events, the score for
// places, and else the price.
func (l *List) Arrange() {
	most := func(has func(Item) bool) bool {
		n := 0
		for _, one := range l.Items {
			if has(one) {
				n++
			}
		}
		return 2*n > len(l.Items)
	}
	scored := most(func(i Item) bool { return i.Score != "" })
	switch {
	case most(func(i Item) bool { return i.When != "" }):
		l.Lead = "when"
	case scored && most(func(i Item) bool { return i.Address != "" }):
		l.Lead = "score"
	case most(func(i Item) bool { return i.Price != "" }):
		l.Lead = "price"
	case scored:
		l.Lead = "score"
	}
}

// Thin reports whether too little is known of most items to be worth a list. A
// score and a link fit in a line of text.
func (l *List) Thin() bool {
	thin := 0
	for _, one := range l.Items {
		known := len(one.Fields)
		for _, fact := range []string{one.Kind, one.Score, one.Price, one.When, one.Place, one.Address, one.Phone} {
			if fact != "" {
				known++
			}
		}
		if len(one.Week) > 0 {
			known++
		}
		if known < 2 {
			thin++
		}
	}
	return 2*thin > len(l.Items)
}

var symbols = map[string]string{"EUR": "\u20ac", "GBP": "\u00a3", "USD": "$"}

var (
	names   = []string{"name", "title"}
	telling = []string{"url", "link", "website", "web_url", "address", "rating", "price", "phone", "venue", "venue_name", "opening_hours"}
	dial    = regexp.MustCompile(`^\+?[0-9]{6,15}$`)
)

// Find looks for records in an answer of a source and gives each a "ref", which it
// also writes in the answer. The numbers go on after from.
func Find(answer any, source string, from int) map[string]Record {
	out := map[string]Record{}
	var look func(value any, currency string, depth int)
	look = func(value any, currency string, depth int) {
		if depth > maxNested {
			return
		}
		switch v := value.(type) {
		case []any:
			for _, one := range v {
				if _, ok := one.(map[string]any); ok {
					look(one, currency, depth+1)
				}
			}
		case map[string]any:
			r := Record{v, currency, source}
			if own := r.text("currency"); own != "" {
				r.Currency = own
			}
			if r.text(names...) != "" && r.text(telling...) != "" {
				ref := fmt.Sprintf("r%d", from+len(out)+1)
				v["ref"], out[ref] = ref, r
				return
			}
			for _, key := range slices.Sorted(maps.Keys(v)) {
				look(v[key], r.Currency, depth+1)
			}
		}
	}
	look(answer, "", 0)
	return out
}

// Item shows a record, with the opening hours of a day and more of its fields.
func (r Record) Item(day time.Time, extra []string) Item {
	out := Item{Title: r.text(names...), Kind: r.text("categories", "cuisines", "cuisine", "category", "subtitle", "specs_summary"), Price: r.price(), Fields: r.fields(extra), When: r.when(), Place: r.text("venue", "venue_name"),
		Address: r.text("address", "full_address", "formatted_address"), Phone: r.text("phone", "phone_number", "phone_e164")}
	if score := r.text("rating"); strings.Trim(score, "0.") != "" {
		out.Score, out.Count = score, r.text("review_count", "reviews_count", "num_reviews")
	}
	switch r.text("business_status") {
	case "permanently_closed":
		out.Closed = "Permanently closed"
	case "temporarily_closed":
		out.Closed = "Temporarily closed"
	}
	out.Week = week(first(r.Fields, "opening_hours", "hours"))
	out.Open, out.Shut = on(out.Week, day)
	for _, number := range []string{r.text("phone_e164"), out.Phone} {
		number = strings.NewReplacer(" ", "", "-", "", ".", "", "(", "", ")", "", "/", "").Replace(number)
		if out.Call == "" && dial.MatchString(number) {
			out.Call = number
		}
	}
	if out.Address != "" {
		what := out.Place
		if what == "" {
			what = out.Title
		}
		out.Map = "https://www.google.com/maps/search/?" + url.Values{"api": {"1"}, "query": {what + ", " + out.Address}}.Encode()
	}
	for _, link := range []string{r.link("website"), r.link("url", "link", "web_url")} {
		if link != "" && !slices.Contains(out.Links, link) {
			out.Links = append(out.Links, link)
		}
	}
	return out
}

func (r Record) fields(keys []string) (out []Field) {
	for _, key := range keys {
		if text := r.text(key); text != "" {
			out = append(out, Field{Name: strings.ReplaceAll(clean(key), "_", " "), Value: text})
		}
	}
	return out
}

// Value is a field of the record, or of a part of it: "specs.memory".
func (r Record) Value(path string) string {
	var at any = r.Fields
	for key := range strings.SplitSeq(path, ".") {
		part, _ := at.(map[string]any)
		at = part[key]
	}
	return clean(at)
}

func (r Record) price() string {
	for _, key := range []string{"price", "lowest_price", "price_range", "price_level"} {
		text := clean(r.Fields[key])
		if text == "" {
			continue
		}
		if _, number := r.Fields[key].(json.Number); number && key != "price_level" && r.Currency != "" {
			if symbol := symbols[r.Currency]; symbol != "" {
				return symbol + text
			}
			return r.Currency + " " + text
		}
		return text
	}
	return ""
}

func (r Record) when() string {
	date, clock := r.text("date", "start_date"), r.text("start_time", "time")
	switch {
	case len(clock) > len("10:00 AM"): // it has the date as well
		date = clock
	case clock != "":
		date = strings.TrimSpace(date + " " + clock)
	}
	if end := r.text("end_date"); end != "" && date != "" && end != r.text("start_date") {
		date += " to " + end
	}
	return date
}

func first(fields map[string]any, keys ...string) any {
	for _, key := range keys {
		if fields[key] != nil {
			return fields[key]
		}
	}
	return nil
}

func (r Record) text(keys ...string) string {
	for _, key := range keys {
		if text := clean(r.Fields[key]); text != "" {
			return text
		}
	}
	return ""
}

// link takes only addresses of the web, as the page makes them links.
func (r Record) link(keys ...string) string {
	for _, key := range keys {
		text, _ := r.Fields[key].(string)
		u, err := url.Parse(strings.TrimSpace(text))
		if err == nil && len(text) <= maxLink && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil {
			return u.String()
		}
	}
	return ""
}

// clean makes one line of a value.
func clean(value any) string {
	var text string
	switch v := value.(type) {
	case string:
		text = v
	case json.Number:
		text = v.String()
	case []any:
		var parts []string
		for _, one := range v {
			if part := clean(one); part != "" && len(parts) < maxParts {
				parts = append(parts, part)
			}
		}
		text = strings.Join(parts, ", ")
	case map[string]any:
		for _, key := range []string{"label", "text", "name", "formatted", "value"} {
			if text = clean(v[key]); text != "" {
				break
			}
		}
	}
	text = strings.Join(strings.Fields(strings.NewReplacer("<", "(", ">", ")").Replace(text)), " ")
	if runes := []rune(text); len(runes) > maxText {
		return string(runes[:maxText]) + "\u2026"
	}
	return text
}

// Text is the list in words, for the log, notifications and the model.
func (l List) Text() string {
	var b strings.Builder
	b.WriteString(l.Title + ":")
	for _, one := range l.Items {
		b.WriteString("\n- " + one.Title)
		if one.Pick {
			b.WriteString(" (my pick)")
		}
		score := one.Score
		if score != "" {
			score = "\u2605 " + score
		}
		if one.Count != "" {
			score += " (" + one.Count + ")"
		}
		facts := []string{one.Kind, score, one.Price}
		for _, field := range one.Fields {
			facts = append(facts, field.Name+": "+field.Value)
		}
		parts := slices.Concat(facts, []string{one.Closed, one.When, one.Place, one.Address, one.Open, one.Phone}, one.Links, []string{one.Note})
		if parts = slices.DeleteFunc(parts, func(s string) bool { return s == "" }); len(parts) > 0 {
			b.WriteString(": " + strings.Join(parts, "; "))
		}
	}
	return b.String()
}
