package assistant

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"time"

	"tuesdaisy/internal/results"
	"tuesdaisy/internal/store"
)

const (
	maxResults = 12 // in a list
	maxExtra   = 4  // more fields to show of each
)

// resultsTool names records by their ref, so that no fact in the list comes from
// the model.
var resultsTool = tool("show_results", "Put results of data_run in your reply as a list, with their rating, price, address, map, opening hours, phone and links as far as known. The app copies these from the data. Use it whenever you offer the user several results, such as restaurants, shops, events or products. One list per reply.",
	`"title":{"type":"string"},"results":{"type":"array","description":"in the order to show, best first","items":{"type":"object","properties":{`+
		`"ref":{"type":"string","description":"the ref of the result in the data"},"note":{"type":"string","description":"a few words of your own on why, if useful"},`+
		`"pick":{"type":"boolean","description":"true for the one you would take"}},"required":["ref"]}},`+
		`"day":{"type":"string","description":"yyyy-mm-dd, the day whose opening hours matter; today if omitted"},`+
		`"show":{"type":"array","items":{"type":"string"},"description":"names of other fields in the data worth showing"}`, `"title","results"`)

// chosenResult is a result that the model wants shown.
type chosenResult struct {
	Ref  string `json:"ref"`
	Note string `json:"note"`
	Pick bool   `json:"pick"`
}

// keepRecords makes the records in an answer available for a list.
func (a *Assistant) keepRecords(answer any, source string) {
	if a.records == nil {
		a.records = map[string]results.Record{}
	}
	maps.Copy(a.records, results.Find(answer, source, len(a.records)))
}

// dropRecords ends an exchange.
func (a *Assistant) dropRecords() { a.records, a.list = nil, nil }

func (a *Assistant) showResults(in input) (string, error) {
	title := strings.Join(strings.Fields(in.Title), " ")
	if title == "" || len(in.Results) == 0 || len(in.Results) > maxResults || len(in.Show) > maxExtra {
		return "", fmt.Errorf("give a title, 1 to %d results and at most %d fields in show", maxResults, maxExtra)
	}
	day := a.Now()
	if in.Day != "" {
		var err error
		if day, err = time.Parse(time.DateOnly, in.Day); err != nil {
			return "", errors.New("day must be yyyy-mm-dd")
		}
	}
	list := results.List{Title: shorten(title)}
	seen, sources := map[string]bool{}, []string{}
	for _, one := range in.Results {
		record, ok := a.records[one.Ref]
		if !ok {
			return "", fmt.Errorf("there is no result %q; use the refs in what data_run gave you for this message", one.Ref)
		}
		if seen[one.Ref] {
			continue
		}
		seen[one.Ref] = true
		item := record.Item(day, in.Show)
		item.Note, item.Pick = shorten(one.Note), one.Pick
		list.Items = append(list.Items, item)
		if !slices.Contains(sources, record.Source) {
			sources = append(sources, record.Source)
		}
	}
	if list.Thin() {
		return "", errors.New("too little is known of these for a list: get them from a source with more (address, hours, price), name useful fields in show, or put them in a markdown table instead")
	}
	list.Source = strings.Join(sources, ", ")
	list.Arrange()
	a.list = &list
	return fromWeb(list.Text()) + "\nThe user sees this list below your reply, so do not repeat it: say in a line or two which you would take and why, and what they should check.", nil
}

// answer adds a reply to the log, with the list that goes with it. The text has
// the list too, for searching and for the model.
func (a *Assistant) answer(text, by string) (store.Message, error) {
	if a.list == nil {
		return a.Store.AppendReply(text, by, a.Now())
	}
	a.list.From = len(text)
	data, err := json.Marshal(a.list)
	if err != nil {
		return store.Message{}, err
	}
	sent, err := a.Store.AppendList(text+"\n\n"+a.list.Text(), by, string(data), a.Now())
	if err != nil {
		return sent, err
	}
	if err := a.pin(sent); err != nil {
		log.Printf("results: %v", err) // it is in the chat all the same
	}
	return sent, nil
}
