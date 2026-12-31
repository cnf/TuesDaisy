package assistant

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"tuesdaisy/internal/places"
	"tuesdaisy/internal/store"
)

const (
	hereLasts = 4 * time.Hour
	hereWord  = "here"
	sameSpot  = 0.3 // km within which something on the map can be where they are
)

// ErrNoHere is returned if the user has not told where they are, or too long ago.
var ErrNoHere = errors.New("where they are is not known; they can tap I'm here under Places")

// position is where the user was when they tapped. It is only held in memory, and
// never shown to the model.
type position struct {
	lat, lon float64
	at       time.Time
}

// SetHere takes where the user is.
func (a *Assistant) SetHere(lat, lon float64) error {
	if math.IsNaN(lat) || math.IsNaN(lon) || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return fmt.Errorf("%w: there is no such position", ErrPlace)
	}
	a.here.Store(&position{lat, lon, a.Now()})
	return nil
}

// ForgetHere drops where the user is.
func (a *Assistant) ForgetHere() { a.here.Store(nil) }

func (a *Assistant) position() (position, error) {
	p := a.here.Load()
	if p == nil || a.Now().Sub(p.at) > hereLasts {
		a.here.Store(nil)
		return position{}, ErrNoHere
	}
	return *p, nil
}

// Near is a place of the user's and how far it is.
type Near struct {
	store.Place
	Km float64 `json:"km"`
}

// NearHere lists the user's places around them, closest first. No service is asked.
func (a *Assistant) NearHere() ([]Near, error) {
	at, err := a.position()
	if err != nil {
		return nil, err
	}
	all, err := a.Store.Places()
	out := []Near{}
	for _, p := range all {
		if km := distance(at.lat, at.lon, p.Lat, p.Lon); pinned(p) && km <= usualKm {
			out = append(out, Near{p, km})
		}
	}
	slices.SortStableFunc(out, func(x, y Near) int { return cmp.Compare(x.Km, y.Km) })
	return out, err
}

// Spots asks the map what is right where the user is, to keep one. That takes the
// exact position, so only their tap does it.
func (a *Assistant) Spots(ctx context.Context) ([]places.Match, error) {
	at, err := a.position()
	if err != nil {
		return nil, err
	}
	return a.Places.At(ctx, at.lat, at.lon)
}

// hereTown finds the town the user is in. The map gets the position to about a
// kilometre.
func (a *Assistant) hereTown(ctx context.Context, t *turn) (places.Match, error) {
	at, err := a.position()
	if err != nil {
		return places.Match{}, err
	}
	if err := t.mayAskMap(); err != nil {
		return places.Match{}, err
	}
	round := func(x float64) float64 { return math.Round(x*100) / 100 }
	town, ok, err := a.Places.Town(ctx, round(at.lat), round(at.lon))
	if err == nil && !ok {
		err = errors.New("the map has no town there")
	}
	return town, err
}

// townHere is the tool that tells the model the town, for when it needs that.
func (a *Assistant) townHere(ctx context.Context, t *turn) (string, error) {
	town, err := a.hereTown(ctx, t)
	if err != nil {
		return "", err
	}
	return "They are in or near " + town.Name + ", " + town.Country + ".", nil
}

// pinHere puts a new place where the user is, or at what the map has by that name
// right there.
func (a *Assistant) pinHere(ctx context.Context, t *turn, p *store.Place) (string, error) {
	at, err := a.position()
	if err != nil {
		return "", err
	}
	if town, err := a.hereTown(ctx, t); err == nil {
		p.Area, p.Country = cmp.Or(p.Area, town.Name), cmp.Or(p.Country, town.Country)
	}
	p.Lat, p.Lon = at.lat, at.lon
	found, err := a.askMap(ctx, t, oneLine(p.Name+" "+p.Area+" "+p.Country))
	if err == nil {
		found = slices.DeleteFunc(found, func(m places.Match) bool { return distance(at.lat, at.lon, m.Lat, m.Lon) > sameSpot })
		if i := closest(found, p.Name, ""); i >= 0 {
			pin(p, found[i])
		}
	}
	return "pinned where they are now", nil
}

// hereLine tells the model that it can use where the user is, not where that is.
func (a *Assistant) hereLine() string {
	at, err := a.position()
	if err != nil {
		return ""
	}
	return "The user told the app where they are at " + at.at.Format("15:04") + ". You do not see it. place_list takes near: here, and place_add here: true. Use town_here only if an answer needs the town, such as for the weather.\n"
}
