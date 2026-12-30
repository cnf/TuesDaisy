package alexandria

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

const (
	maxWord = 300  // characters without a space; longer ones are codes
	maxText = 4000 // characters of one text
)

var picture = regexp.MustCompile(`(?i)(image|photo|picture|thumbnail|avatar|logo)s?([_-]?urls?)?$`)

// Trim makes data fit in a number of characters: without pictures, codes and
// what is empty, and then with fewer entries in each list.
func Trim(data json.RawMessage, limit int) string {
	return Fit(Decode(data), limit)
}

// Decode reads data, with numbers as they were written. It is nil if there is none.
func Decode(data json.RawMessage) (out any) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if dec.Decode(&out) != nil {
		return nil
	}
	return out
}

// Fit is Trim for what Decode gave.
func Fit(all any, limit int) string {
	if all == nil {
		return ""
	}
	var text string
	for _, entries := range []int{1000, 40, 20, 10, 5, 3} {
		small, _ := trim(all, entries)
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(small); err != nil {
			return ""
		}
		if text = strings.TrimSpace(b.String()); len([]rune(text)) <= limit {
			return text
		}
	}
	return string([]rune(text)[:limit]) + "\u2026 (cut off)"
}

// trim reports false for what can be left out.
func trim(value any, entries int) (any, bool) {
	switch v := value.(type) {
	case nil:
		return nil, false
	case string:
		return trimText(v)
	case []any:
		var out []any
		for _, one := range v[:min(len(v), entries)] {
			if small, ok := trim(one, entries); ok {
				out = append(out, small)
			}
		}
		if len(v) > entries {
			out = append(out, fmt.Sprintf("(%d more not shown)", len(v)-entries))
		}
		return out, len(out) > 0
	case map[string]any:
		out := map[string]any{}
		for key, one := range v {
			if picture.MatchString(key) {
				continue
			}
			if small, ok := trim(one, entries); ok {
				out[key] = small
			}
		}
		return out, len(out) > 0
	}
	return value, true
}

func trimText(text string) (any, bool) {
	runes := []rune(text)
	if len(runes) > maxWord && !strings.ContainsAny(text, " \n") {
		return nil, false
	}
	if len(runes) > maxText {
		text = string(runes[:maxText]) + "\u2026"
	}
	return text, strings.TrimSpace(text) != ""
}
