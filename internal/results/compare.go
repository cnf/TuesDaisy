package results

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	minCompared = 2
	maxCompared = 5 // side by side
	minRows     = 3 // that are known of at least two
)

// What makes one value better than another.
const (
	High = "high"
	Low  = "low"
)

// Row is one fact of all items, in their order.
type Row struct {
	Name  string   `json:"name"`
	Cells []string `json:"cells"`
	Best  []int    `json:"best,omitempty"` // the items that do best
	Own   bool     `json:"own,omitempty"`  // the assistant filled it in
}

// Compare puts the items side by side. better says for fields whether high or low
// is best. If there is too little to compare it changes nothing, and the list is
// shown as any other.
func (l *List) Compare(better map[string]string) {
	if len(l.Items) < minCompared || len(l.Items) > maxCompared {
		return
	}
	var rows []Row
	add := func(name, best string, value func(Item) string) {
		row := Row{Name: name}
		known := 0
		for _, one := range l.Items {
			text := value(one)
			if text != "" {
				known++
			}
			row.Cells = append(row.Cells, text)
		}
		if known > 0 && !slices.ContainsFunc(rows, func(r Row) bool { return strings.EqualFold(r.Name, name) }) {
			row.Best = winners(row.Cells, best)
			rows = append(rows, row)
		}
	}
	rating := High
	if strings.Contains(l.Source, ",") {
		rating = "" // two sources need not mean the same by a 4
	}
	add("Price", Low, func(i Item) string { return i.Price })
	add("Rating", rating, func(i Item) string { return i.Score })
	add("Reviews", "", func(i Item) string { return i.Count })
	for _, one := range l.Items {
		for _, field := range one.Fields {
			before := len(rows)
			add(field.Name, better[field.Name], func(i Item) string { return i.field(field.Name).Value })
			if len(rows) > before {
				rows[before].Own = slices.ContainsFunc(l.Items, func(i Item) bool { return i.field(field.Name).Own })
			}
		}
	}
	add("Kind", "", func(i Item) string { return i.Kind })
	add("When", "", func(i Item) string { return i.When })
	add("Where", "", func(i Item) string { return i.Place })
	add("Address", "", func(i Item) string { return i.Address })
	add("Open", "", func(i Item) string { return i.Open })
	shared := 0
	for _, row := range rows {
		if len(row.Cells)-len(slices.DeleteFunc(slices.Clone(row.Cells), func(s string) bool { return s != "" })) > 1 {
			shared++
		}
	}
	if shared >= minRows {
		l.Rows = rows
	}
}

func (i Item) field(name string) Field {
	for _, one := range i.Fields {
		if one.Name == name {
			return one
		}
	}
	return Field{}
}

var amount = regexp.MustCompile(`^([^0-9]*)([0-9][0-9.,]*)([^0-9]*)$`)

// measure splits a value in a number and what it is in. It does not guess: with
// more than one number, or one that can be read in two ways, there is none.
func measure(text string) (number float64, unit string, ok bool) {
	parts := amount.FindStringSubmatch(strings.TrimSpace(text))
	if parts == nil || strings.HasSuffix(strings.TrimSpace(parts[1]), "-") {
		return 0, "", false
	}
	digits := strings.TrimRight(parts[2], ".,")
	comma, dot := strings.LastIndex(digits, ","), strings.LastIndex(digits, ".")
	switch {
	case comma >= 0 && dot > comma, comma >= 0 && dot < 0 && len(digits)-comma == 4:
		digits = strings.ReplaceAll(digits, ",", "")
	case comma > dot && strings.Count(digits, ",") == 1:
		digits = strings.ReplaceAll(strings.ReplaceAll(digits, ".", ""), ",", ".")
	case dot > 0 && len(digits)-dot == 4 && digits[0] != '0':
		return 0, "", false // 1.234 can be either
	}
	number, err := strconv.ParseFloat(digits, 64)
	return number, strings.ToLower(strings.Join(strings.Fields(parts[1]+" "+parts[3]), "")), err == nil
}

// measures reads the values that are known, by item. There are none if any of
// them cannot be compared with the others.
func measures(cells []string) map[int]float64 {
	out, in := map[int]float64{}, ""
	for i, cell := range cells {
		if cell == "" {
			continue
		}
		number, unit, ok := measure(cell)
		if !ok || (len(out) > 0 && unit != in) {
			return nil
		}
		out[i], in = number, unit
	}
	return out
}

// winners finds the best of values that can be compared, or none if they are all
// the same.
func winners(cells []string, better string) (best []int) {
	known := measures(cells)
	if len(known) < 2 || (better != High && better != Low) {
		return nil
	}
	numbers := slices.Collect(maps.Values(known))
	top := slices.Max(numbers)
	if better == Low {
		top = slices.Min(numbers)
	}
	for i := range cells {
		if number, ok := known[i]; ok && number == top {
			best = append(best, i)
		}
	}
	if len(best) == len(known) {
		return nil
	}
	return best
}
