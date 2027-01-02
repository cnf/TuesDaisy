package assistant

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"

	"tuesdaisy/internal/places"
	"tuesdaisy/internal/store"
)

const (
	placesShown   = 50 // to the model
	maxPlaceFinds = 20 // asked of the map per message
	usualKm       = 25
	maxKm         = 500
	seen          = "seen"
)

var (
	placeAdd = tool("place_add", "Keep a place the user wants to go to some day, or liked. It is looked up on the map, and pinned if the name and town fit. One place per call.",
		`"name":{"type":"string","description":"what it is called there, without the town"},"town":{"type":"string"},"country":{"type":"string"},`+
			`"notes":{"type":"string","description":"why they want to go, tips, that they have been before; only what they said"},"tags":{"type":"string","description":"a few, with commas, such as food, books"},`+
			`"visited":{"type":"string","description":"yyyy-mm-dd, the day they were there; today if they are there now; leave out if they have yet to go or gave no day"},"here":{"type":"boolean","description":"it is where they are now, as the app knows"}`, `"name"`)
	placeChange = tool("place_change", "Change a place of the user, by its id from place_list. Pass only what changes; none empties it. To erase one, use forget.",
		`"id":{"type":"string"},"name":{"type":"string"},"town":{"type":"string"},"country":{"type":"string"},"notes":{"type":"string","description":"the whole new text"},"tags":{"type":"string"},`+
			`"visited":{"type":"string","description":"yyyy-mm-dd, the day they were there"},"url":{"type":"string","description":"a link about it"},`+
			`"find":{"type":"string","description":"name and town to look up on the map; it is pinned at the first match"}`, `"id"`)
	townTool  = tool("town_here", "The town the user is in, if they told the app where they are. Only for an answer that needs it.", ``, ``)
	placeLook = tool("place_list", "Look at the places the user wants to go to, or has been. By words, or near a town.",
		`"query":{"type":"string","description":"words that must all be in it: a town, a country, a tag, a kind"},"near":{"type":"string","description":"a town, with its country, or here for where they are"},`+
			`"km":{"type":"integer","description":"how far from there, 25 if omitted"},"status":{"type":"string","enum":["to_see","seen","all"],"description":"seen: where they have been, latest first; to_see if omitted"}`, ``)
)

var unaccented = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ä", "a", "ã", "a", "å", "a", "ą", "a", "æ", "ae", "ç", "c", "č", "c", "ć", "c", "ď", "d",
	"é", "e", "è", "e", "ê", "e", "ë", "e", "ě", "e", "ę", "e", "í", "i", "ì", "i", "î", "i", "ï", "i", "ł", "l", "ñ", "n", "ň", "n", "ń", "n",
	"ó", "o", "ò", "o", "ô", "o", "ö", "o", "õ", "o", "ő", "o", "ø", "o", "œ", "oe", "ř", "r", "š", "s", "ś", "s", "ß", "ss", "ť", "t",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ű", "u", "ů", "u", "ý", "y", "ž", "z", "ź", "z", "ż", "z")

// words splits a text to compare it, without case and accents.
func words(text string) []string {
	return strings.FieldsFunc(unaccented.Replace(strings.ToLower(text)), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func fold(text string) string { return strings.Join(words(text), " ") }

// vague words are in the names of many places.
var vague = strings.Fields("the and of de la le les das der die het avenue street road square park cafe bar restaurant museum church castle hotel shop bookshop market beach")

// fits reports whether a match on the map is likely the place that was meant.
func fits(m places.Match, name, town string) bool {
	if !strings.Contains(fold(m.Address+" "+m.Area), fold(town)) {
		return false
	}
	telling := slices.DeleteFunc(words(name), func(w string) bool { return len(w) < 3 || slices.Contains(vague, w) })
	if len(telling) == 0 {
		return fold(m.Name) == fold(name)
	}
	there := words(m.Name)
	return slices.ContainsFunc(telling, func(w string) bool { return slices.Contains(there, w) })
}

// closest picks the match that is likely meant, or -1. Of several it takes the one
// with the least else in its name: an area can be named after all that is in it.
func closest(found []places.Match, name, town string) int {
	best, least := -1, 0
	said := words(name)
	for i, m := range found {
		if !fits(m, name, town) {
			continue
		}
		extra := len(slices.DeleteFunc(words(m.Name), func(w string) bool { return slices.Contains(said, w) }))
		if best < 0 || extra < least {
			best, least = i, extra
		}
	}
	return best
}

func pin(p *store.Place, m places.Match) {
	p.Kind, p.Address, p.Lat, p.Lon = cmp.Or(m.Kind, p.Kind), m.Address, m.Lat, m.Lon
	p.Area, p.Country = cmp.Or(m.Area, p.Area), cmp.Or(m.Country, p.Country)
}

func pinned(p store.Place) bool { return p.Lat != 0 || p.Lon != 0 }

// askMap looks a place up. What was in a mail must not get out that way.
func (a *Assistant) askMap(ctx context.Context, t *turn, text string) ([]places.Match, error) {
	if err := t.mayAskMap(); err != nil {
		return nil, err
	}
	return a.Places.Find(ctx, text)
}

func (t *turn) mayAskMap() error {
	if t.readMail {
		return errors.New("the map is closed after reading mail")
	}
	if t.placeFinds++; t.placeFinds > maxPlaceFinds {
		return fmt.Errorf("at most %d lookups on the map per message", maxPlaceFinds)
	}
	return nil
}

func placeWhere(p store.Place) string {
	if p.Address != "" {
		return p.Address
	}
	return strings.Trim(p.Area+", "+p.Country, ", ")
}

func placeText(p store.Place) string {
	out := p.Name
	if where := placeWhere(p); where != "" {
		out += ", " + where
	}
	for _, one := range [][2]string{{" | kind: ", p.Kind}, {" | tags: ", p.Tags}, {" | been there on ", p.Visited}, {" | link: ", p.Link}, {" | ", oneLine(p.Notes)}} {
		if one[1] != "" {
			out += one[0] + one[1]
		}
	}
	return out
}

// planKept works out changes to the lists, places and parcels.
func (a *Assistant) planKept(ctx context.Context, t *turn, name string, in input) (alteration, error) {
	switch name {
	case "place_add":
		return a.planPlace(ctx, t, in)
	case "place_change":
		return a.planPlaceChange(ctx, t, in)
	case "parcel_add":
		return a.planParcel(t, in)
	case "parcel_stop":
		return a.planParcelStop(in)
	}
	return a.planTodos(t, name, in)
}

func (a *Assistant) planPlace(ctx context.Context, t *turn, in input) (out alteration, err error) {
	p := store.Place{ID: store.NewID("l"), Name: in.Name, Area: in.Town, Country: in.Country, Notes: in.Notes, Tags: in.Tags, Visited: in.Visited,
		Created: a.Now().UTC().Truncate(time.Millisecond), Source: t.current}
	if err := a.cleanPlace(&p); err != nil {
		return out, err
	}
	all, err := a.Store.Places()
	if err != nil {
		return out, err
	}
	about, err := a.pinNew(ctx, t, &p, in.Here)
	if err != nil {
		return out, err
	}
	if i := slices.IndexFunc(all, func(o store.Place) bool {
		return fold(o.Name) == fold(p.Name) && (o.Area == "" || p.Area == "" || fold(o.Area) == fold(p.Area))
	}); i >= 0 {
		return out, fmt.Errorf("that is there already, as %s: %s. Use place_change to add to it", all[i].ID, placeText(all[i]))
	}
	return alteration{change: store.Change{AddPlaces: []store.Place{p}}, done: "kept under Places as " + p.ID + "; " + about, text: "Keep the place: " + placeText(p)}, a.cleanPlace(&p)
}

// pinNew finds a new place on the map, and tells the model how that went.
func (a *Assistant) pinNew(ctx context.Context, t *turn, p *store.Place, here bool) (string, error) {
	if here {
		return a.pinHere(ctx, t, p)
	}
	town := p.Area
	about := "it is not pinned on the map: nothing there fits for sure"
	found, err := a.askMap(ctx, t, oneLine(p.Name+" "+p.Area+" "+p.Country))
	if err != nil {
		about = "it is not pinned on the map: " + err.Error()
	}
	if i := closest(found, p.Name, town); i >= 0 {
		pin(p, found[i])
		about = "pinned on the map at '" + found[i].Name + "', " + p.Address + "; say so if that may be another place"
	} else if len(found) > 0 {
		var near []string
		for _, m := range found[:min(len(found), 3)] {
			near = append(near, m.Name+", "+m.Address)
		}
		about += ". The map has: " + strings.Join(near, "; ") + ". If one is meant, use place_change with find"
	}
	return about, nil
}

func (a *Assistant) planPlaceChange(ctx context.Context, t *turn, in input) (out alteration, err error) {
	all, err := a.Store.Places()
	if err != nil {
		return out, err
	}
	i := slices.IndexFunc(all, func(p store.Place) bool { return p.ID == in.ID })
	if i < 0 {
		return out, fmt.Errorf("%w: %q", ErrNoPlace, in.ID)
	}
	was := all[i]
	now := was
	if in.Find != "" {
		found, err := a.askMap(ctx, t, in.Find)
		if err != nil {
			return out, err
		}
		if len(found) == 0 {
			return out, errors.New("the map has nothing by that name")
		}
		pin(&now, found[0])
	}
	for _, one := range []struct {
		to   *string
		from string
	}{{&now.Name, in.Name}, {&now.Area, in.Town}, {&now.Country, in.Country}, {&now.Notes, in.Notes}, {&now.Tags, in.Tags}, {&now.Visited, in.Visited}, {&now.Link, in.URL}} {
		if one.from != "" {
			*one.to = one.from
		}
		if one.from == noDue {
			*one.to = ""
		}
	}
	if err := a.cleanPlace(&now); err != nil {
		return out, err
	}
	if now == was {
		return out, errors.New("it is like that already")
	}
	return alteration{change: store.Change{EditPlaces: []store.PlaceEdit{{Was: was, Now: now}}}, done: "changed: " + placeText(now),
		text: "Change the place: " + placeText(was) + "\nto: " + placeText(now)}, nil
}

// distance is in kilometres.
func distance(lat1, lon1, lat2, lon2 float64) float64 {
	const radius, degree = 6371, math.Pi / 180
	h := math.Pow(math.Sin((lat2-lat1)*degree/2), 2) + math.Cos(lat1*degree)*math.Cos(lat2*degree)*math.Pow(math.Sin((lon2-lon1)*degree/2), 2)
	return 2 * radius * math.Asin(math.Sqrt(min(h, 1)))
}

// centre is where to look from: a town, or where the user is.
func (a *Assistant) centre(ctx context.Context, t *turn, near string) (at places.Match, label string, err error) {
	if strings.EqualFold(strings.TrimSpace(near), hereWord) {
		p, err := a.position()
		return places.Match{Lat: p.lat, Lon: p.lon}, "where they are", err
	}
	found, err := a.askMap(ctx, t, near)
	if err != nil {
		return at, "", err
	}
	if len(found) == 0 {
		return at, "", fmt.Errorf("the map has no %q; try place_list with query", near)
	}
	return found[0], found[0].Name + ", " + found[0].Address, nil
}

// around keeps the places near a town, closest first. Those that are not on the
// map count if they are in that town.
func (a *Assistant) around(ctx context.Context, t *turn, all []store.Place, near string, km int) ([]store.Place, map[string]float64, string, error) {
	at, label, err := a.centre(ctx, t, near)
	if err != nil {
		return nil, nil, "", err
	}
	if km <= 0 {
		km = usualKm
	}
	km = min(km, maxKm)
	far := map[string]float64{}
	var out []store.Place
	for _, p := range all {
		if pinned(p) {
			far[p.ID] = distance(at.Lat, at.Lon, p.Lat, p.Lon)
			if far[p.ID] <= float64(km) {
				out = append(out, p)
			}
		} else if p.Area != "" && (fold(p.Area) == fold(at.Name) || fold(p.Area) == fold(at.Area)) {
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(x, y store.Place) int { return cmp.Compare(far[x.ID], far[y.ID]) })
	return out, far, fmt.Sprintf("Within %d km of %s:\n", km, label), nil
}

// byStatus keeps the places to see, those seen with the latest first, or all. It
// also says how many it left out.
func byStatus(all []store.Place, status string) (out []store.Place, left int) {
	if status == "all" {
		return all, 0
	}
	for _, p := range all {
		if (p.Visited != "") == (status == seen) {
			out = append(out, p)
		}
	}
	if status == seen {
		slices.SortStableFunc(out, func(x, y store.Place) int { return strings.Compare(y.Visited, x.Visited) })
	}
	return out, len(all) - len(out)
}

func (a *Assistant) listPlaces(ctx context.Context, t *turn, in input) (string, error) {
	all, err := a.Store.Places()
	if err != nil {
		return "", err
	}
	wanted := words(in.Query)
	all = slices.DeleteFunc(all, func(p store.Place) bool {
		text := fold(strings.Join([]string{p.Name, p.Kind, p.Address, p.Area, p.Country, p.Tags, p.Notes}, " "))
		return slices.ContainsFunc(wanted, func(w string) bool { return !strings.Contains(text, w) })
	})
	var far map[string]float64
	head := ""
	if in.Near != "" {
		if all, far, head, err = a.around(ctx, t, all, in.Near, in.Km); err != nil {
			return "", err
		}
	}
	all, left := byStatus(all, in.Status)
	var b strings.Builder
	b.WriteString(head)
	if len(all) == 0 {
		b.WriteString("no places found\n")
	}
	for _, p := range all[:min(len(all), placesShown)] {
		fmt.Fprintf(&b, "- [%s] %s", p.ID, placeText(p))
		if km, ok := far[p.ID]; ok {
			fmt.Fprintf(&b, " | %.0f km from there", km)
		}
		b.WriteString("\n")
	}
	if len(all) > placesShown {
		fmt.Fprintf(&b, "(%d more; narrow it down)\n", len(all)-placesShown)
	}
	if left > 0 && in.Status == seen {
		fmt.Fprintf(&b, "(%d more that they have yet to see)\n", left)
	} else if left > 0 {
		fmt.Fprintf(&b, "(%d more where they have been; only mention those if they ask)\n", left)
	}
	return b.String(), nil
}

// placeLines says how many places there are to see, and in which countries.
func (a *Assistant) placeLines() (string, error) {
	all, err := a.Store.Places()
	count, total := map[string]int{}, 0
	for _, p := range all {
		if p.Visited == "" {
			count[cmp.Or(p.Country, "country not known")]++
			total++
		}
	}
	if err != nil || total == 0 {
		return "", err
	}
	var out []string
	for _, name := range slices.Sorted(maps.Keys(count)) {
		out = append(out, fmt.Sprintf("%s (%d)", name, count[name]))
	}
	return fmt.Sprintf("The user's places, %d to see: %s.\n", total, strings.Join(out, ", ")), nil
}

// keptLines is what the nightly cleanup sees of the lists and places.
func (a *Assistant) keptLines() (string, error) {
	lists, err := a.listTodos(input{})
	if err != nil {
		return "", err
	}
	all, err := a.Store.Places()
	if err != nil || len(all) == 0 {
		return lists, err
	}
	var b strings.Builder
	b.WriteString(lists + "\n\nTheir places:\n")
	for _, p := range all {
		b.WriteString("- " + p.Name + ", " + cmp.Or(p.Area, p.Country) + "\n")
	}
	return b.String(), nil
}
