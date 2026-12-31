package assistant

import (
	"errors"
	"fmt"
	"time"

	"tuesdaisy/internal/store"
)

const zoneKey = "zone" // state: name of the time zone the user is in

// ErrZone is returned for a time zone that is not known.
var ErrZone = errors.New("no such time zone")

// Zone is where the user's clock is: as their device last said, else that of the
// server.
func (a *Assistant) Zone() *time.Location {
	if loc := a.zone.Load(); loc != nil {
		return loc
	}
	return time.Local
}

func findZone(name string) (*time.Location, error) {
	if name == "" || name == "Local" || len(name) > 64 {
		return nil, ErrZone
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("%w: %q", ErrZone, name)
	}
	return loc, nil
}

// SetZone takes the time zone of the device that the user is using.
func (a *Assistant) SetZone(name string) error {
	if now := a.zone.Load(); now != nil && now.String() == name {
		return nil
	}
	loc, err := findZone(name)
	if err != nil {
		return err
	}
	if err := a.Store.SetState(zoneKey, name); err != nil {
		return err
	}
	a.zone.Store(loc)
	return nil
}

// LoadZone brings back the time zone from before a restart.
func (a *Assistant) LoadZone() error {
	name, err := a.Store.State(zoneKey)
	if err != nil || name == "" {
		return err
	}
	loc, err := findZone(name)
	if err != nil {
		return err
	}
	a.zone.Store(loc)
	return nil
}

func (a *Assistant) zoneLine() string {
	loc := a.zone.Load()
	if loc == nil {
		return ""
	}
	return "The user's clock is in the time zone " + loc.String() + ". Times here are in it, and so are those you give. An event that repeats keeps to the time zone it was made in.\n"
}

// zoneName is how an event keeps a time zone: "" for that of the server.
func zoneName(loc *time.Location) string {
	if loc == time.Local {
		return ""
	}
	return loc.String()
}

// zoneAfter is the time zone of an event after an edit: where the user is now if
// they gave a new time or rule.
func zoneAfter(old store.Event, in input, loc *time.Location) string {
	if in.Start != "" || in.Repeat != "" {
		return zoneName(loc)
	}
	return old.Zone
}
