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
	maxRows    = 10 // of a comparison, besides the usual
)

// resultsTool names records by their ref, so that no fact in the list comes from
// the model.
var resultsTool = tool("show_results", "Put results of data_run in the panel as a list, with their rating, price, address, map, opening hours, phone and links as far as known. The app copies these from the data. Use it whenever you offer the user several results, such as restaurants, shops, events or products. One per reply. With compare it is a comparison, side by side, with the best of each row marked: for 2 to 5 things, when the user asks which is best or what the difference is.",
	`"title":{"type":"string"},"results":{"type":"array","description":"in the order to show, best first","items":{"type":"object","properties":{`+
		`"ref":{"type":"string","description":"the ref of the result in the data"},"name":{"type":"string","description":"only with compare, for something that is not in the data"},"note":{"type":"string","description":"a few words of your own on why, if useful"},`+
		`"pick":{"type":"boolean","description":"true for the one you recommend; always mark it if you have one, and take one that is open on the day"}}}},`+
		`"compare":{"type":"array","description":"the rows that decide the matter, such as memory and power use for graphics cards; price and rating are there already","items":{"type":"object","properties":{`+
		`"name":{"type":"string","description":"with the unit in the values, not here"},"field":{"type":"string","description":"the field in the data to copy it from, such as specs.memory"},`+
		`"values":{"type":"array","items":{"type":"string"},"description":"without field: what you found elsewhere, one for each result in the same order, empty if you do not know. Marked as yours, so look it up first"},`+
		`"better":{"type":"string","enum":["high","low"],"description":"which is best, if that is clear"}},"required":["name"]}},`+
		`"look":{"type":"string","enum":["list","menu"],"description":"menu for restaurants, cafes and other places to eat or drink; list if omitted"},`+
		`"day":{"type":"string","description":"yyyy-mm-dd, the day they would go, whose opening hours are shown; today if omitted. If they name no day and it is too late to still go today, give tomorrow, and say so in your reply"},`+
		`"show":{"type":"array","items":{"type":"string"},"description":"names of other fields in the data worth showing"}`, `"title","results"`)

// chosenResult is a result that the model wants shown.
type chosenResult struct {
	Ref  string `json:"ref"`
	Note string `json:"note"`
	Name string `json:"name"`
	Pick bool   `json:"pick"`
}

// comparedRow is a row that the model wants in a comparison.
type comparedRow struct {
	Name   string   `json:"name"`
	Field  string   `json:"field"`
	Values []string `json:"values"`
	Better string   `json:"better"`
}

// checkRows returns which value is best in each row, by its name.
func checkRows(rows []comparedRow, items int) (map[string]string, error) {
	if len(rows) > maxRows {
		return nil, fmt.Errorf("at most %d rows in compare", maxRows)
	}
	better := map[string]string{}
	for i, row := range rows {
		rows[i].Name = shorten(row.Name)
		if rows[i].Name == "" || (row.Field == "") == (len(row.Values) == 0) || (row.Field == "" && len(row.Values) != items) {
			return nil, fmt.Errorf("each row in compare has a name, and either field or values with one for each of the %d results", items)
		}
		better[rows[i].Name] = row.Better
	}
	return better, nil
}

// result finds what the model wants shown. Something without a ref has only what
// the model says of it, which a comparison marks as such.
func (a *Assistant) result(one chosenResult, compared bool) (results.Record, error) {
	if record, ok := a.records[one.Ref]; ok {
		return record, nil
	}
	if name := shorten(one.Name); one.Ref == "" && name != "" && compared {
		return results.Record{Fields: map[string]any{"name": name}}, nil
	}
	return results.Record{}, fmt.Errorf("there is no result %q; use the refs in what data_run gave you for this message", one.Ref)
}

// rowsOf are the rows of a comparison for one result.
func rowsOf(record results.Record, rows []comparedRow, at int) (out []results.Field) {
	for _, row := range rows {
		field := results.Field{Name: row.Name, Value: record.Value(row.Field)}
		if row.Field == "" {
			field.Value, field.Own = shorten(row.Values[at]), true
		}
		if field.Value != "" {
			out = append(out, field)
		}
	}
	return out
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

// gather fills a list with the results that the model chose.
func (a *Assistant) gather(list *results.List, in input, day time.Time) error {
	seen, sources := map[string]bool{}, []string{}
	for i, one := range in.Results {
		record, err := a.result(one, len(in.Compare) > 0)
		if err != nil {
			return err
		}
		if key := one.Ref + one.Name; seen[key] {
			continue
		} else {
			seen[key] = true
		}
		item := record.Item(day, in.Show)
		item.Note, item.Pick = shorten(one.Note), one.Pick
		item.Fields = append(item.Fields, rowsOf(record, in.Compare, i)...)
		list.Items = append(list.Items, item)
		if record.Source != "" && !slices.Contains(sources, record.Source) {
			sources = append(sources, record.Source)
		}
	}
	list.Source = strings.Join(sources, ", ")
	return nil
}

// unmarked reminds the model of a pick, which it may only have named in its reply.
func unmarked(list results.List) string {
	if slices.ContainsFunc(list.Items, func(i results.Item) bool { return i.Pick }) {
		return ""
	}
	return "\nNone is marked as your pick. If you recommend one, call this again with pick on it, so that the panel shows it."
}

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
	better, err := checkRows(in.Compare, len(in.Results))
	if err != nil {
		return "", err
	}
	list := results.List{Title: shorten(title)}
	if err := a.gather(&list, in, day); err != nil {
		return "", err
	}
	if list.Thin() {
		return "", errors.New("too little is known of these for a list: get them from a source with more (address, hours, price), name useful fields in show, or put them in a markdown table instead")
	}
	list.Arrange()
	if len(in.Compare) > 0 {
		list.Compare(better)
	}
	list.Dress(in.Look)
	a.list = &list
	return fromWeb(list.Text()) + unmarked(list) + "\nThe user sees this in the panel, so do not repeat it: say in a line or two which you would take and why, and what they should check.", nil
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
