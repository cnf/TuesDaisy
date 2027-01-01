package assistant

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"

	"tuesdaisy/internal/applemaps"
	"tuesdaisy/internal/store"
)

// keptAlready finds a place that is kept already: from the same page at Apple Maps, or
// by the same name at the same spot.
func keptAlready(all []store.Place, p store.Place) (store.Place, bool) {
	i := slices.IndexFunc(all, func(o store.Place) bool {
		if p.Link != "" && o.Link == p.Link {
			return true
		}
		if p.Name != "" && samePlace(o, p) {
			return true
		}
		return p.Name != "" && pinned(p) && pinned(o) && fold(o.Name) == fold(p.Name) && distance(o.Lat, o.Lon, p.Lat, p.Lon) <= sameSpot
	})
	if i < 0 {
		return store.Place{}, false
	}
	return all[i], true
}

// alsoIn adds the tag of another guide to a place that is there already.
func (a *Assistant) alsoIn(p store.Place, tag string) (store.Place, bool, error) {
	tags := cleanTags(p.Tags + "," + tag)
	if tags == p.Tags || len([]rune(tags)) > maxPlaceLine {
		return p, false, nil
	}
	p.Tags = tags
	p, err := a.ChangePlace(p.ID, p)
	return p, false, err
}

// ImportPlace keeps a place from a guide of Apple Maps, with the name of the guide
// as a tag. One that is there already only gets that tag, and is reported as not
// added.
func (a *Assistant) ImportPlace(ctx context.Context, guide string, item applemaps.Item) (p store.Place, added bool, err error) {
	// One at a time, or two that ask for the same place would both find it missing.
	a.importing.Lock()
	defer a.importing.Unlock()
	all, err := a.Store.Places()
	if err != nil {
		return p, false, err
	}
	m, tag := item.Match, strings.ReplaceAll(guide, ",", " ")
	if item.ID != "" {
		p.Link = applemaps.Page(item.ID)
		if old, ok := keptAlready(all, p); ok {
			return a.alsoIn(old, tag)
		}
		if m, err = a.Apple.Look(ctx, item.ID); err != nil {
			return p, false, err
		}
	}
	p.Name, p.Tags = m.Name, tag
	pin(&p, m)
	if old, ok := keptAlready(all, p); ok {
		return a.alsoIn(old, tag)
	}
	if p.Area == "" && pinned(p) {
		// Without a town it is only harder to find, so a failure is no reason to stop.
		round := func(x float64) float64 { return math.Round(x*100) / 100 }
		if town, ok, err := a.Places.Town(ctx, round(p.Lat), round(p.Lon)); err == nil && ok {
			p.Area, p.Country = town.Name, cmp.Or(p.Country, town.Country)
		}
	}
	p, err = a.AddPlace(p)
	return p, err == nil, err
}
