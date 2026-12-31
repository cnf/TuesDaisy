package assistant

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"tuesdaisy/internal/store"
)

const (
	maxPlaceLine  = 300
	maxPlaceNotes = 5000
)

// Reasons why a place is not kept.
var (
	ErrNoPlace = errors.New("no such place")
	ErrPlace   = errors.New("not possible")
)

// cleanTags drops empty and double ones.
func cleanTags(text string) string {
	var out []string
	for tag := range strings.SplitSeq(text, ",") {
		tag = oneLine(tag)
		if tag != "" && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, tag) }) {
			out = append(out, tag)
		}
	}
	return strings.Join(out, ", ")
}

func webAddress(text string) bool {
	u, err := url.Parse(text)
	return err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https")
}

func (a *Assistant) cleanPlace(p *store.Place) error {
	for _, line := range []*string{&p.Name, &p.Kind, &p.Address, &p.Area, &p.Country, &p.Tags, &p.Link} {
		if *line = oneLine(a.Secrets.Censor(*line)); len([]rune(*line)) > maxPlaceLine {
			return fmt.Errorf("%w: at most %d characters in a line", ErrPlace, maxPlaceLine)
		}
	}
	p.Tags, p.Notes = cleanTags(p.Tags), strings.TrimSpace(a.Secrets.Censor(p.Notes))
	switch {
	case p.Name == "":
		return fmt.Errorf("%w: a place needs a name", ErrPlace)
	case len([]rune(p.Notes)) > maxPlaceNotes:
		return fmt.Errorf("%w: notes have at most %d characters", ErrPlace, maxPlaceNotes)
	case p.Link != "" && !webAddress(p.Link):
		return fmt.Errorf("%w: a link starts with https://", ErrPlace)
	case p.Lat < -90 || p.Lat > 90 || p.Lon < -180 || p.Lon > 180:
		return fmt.Errorf("%w: there is no such position", ErrPlace)
	case p.Visited == "":
		return nil
	}
	if _, err := time.Parse(time.DateOnly, p.Visited); err != nil {
		return fmt.Errorf("%w: the day must be yyyy-mm-dd, not %q", ErrPlace, p.Visited)
	}
	return nil
}

func samePlace(a, b store.Place) bool {
	return strings.EqualFold(a.Name, b.Name) && a.Lat == b.Lat && a.Lon == b.Lon && strings.EqualFold(a.Address, b.Address)
}

// AddPlace keeps a place for the user, on the page.
func (a *Assistant) AddPlace(p store.Place) (store.Place, error) {
	p.ID, p.Created, p.Source = store.NewID("l"), a.Now().UTC().Truncate(time.Millisecond), ""
	if err := a.cleanPlace(&p); err != nil {
		return p, err
	}
	all, err := a.Store.Places()
	if err != nil {
		return p, err
	}
	if slices.ContainsFunc(all, func(o store.Place) bool { return samePlace(o, p) }) {
		return p, fmt.Errorf("%w: %s is there already", ErrPlace, p.Name)
	}
	_, err = a.Store.PutPlace(p)
	return p, err
}

// ChangePlace replaces what is known of a place.
func (a *Assistant) ChangePlace(id string, p store.Place) (store.Place, error) {
	p.ID = id
	if err := a.cleanPlace(&p); err != nil {
		return p, err
	}
	ok, err := a.Store.ChangePlace(p)
	if err == nil && !ok {
		err = ErrNoPlace
	}
	return p, err
}

// RemovePlace erases a place for good, so that no backup brings it back.
func (a *Assistant) RemovePlace(id string) (warn, err error) {
	all, err := a.Store.Places()
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(all, func(p store.Place) bool { return p.ID == id }) {
		return nil, ErrNoPlace
	}
	return a.Forget(id)
}
