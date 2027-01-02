package music

import (
	"context"
	"slices"
	"sync"
	"time"
)

const (
	seenFresh = 3 * time.Second // every open page asks
	seenWait  = 5 * time.Second
	seenAgain = time.Minute // after it could not be reached
)

// watch is what was last seen to play.
type watch struct {
	mu      sync.Mutex
	until   time.Time // when to look again
	players []Player
	hidden  map[string]bool // by ID, until the music there stops
}

func (p Player) on() bool { return p.State == "playing" || p.State == "paused" }

// Leading leaves out the speakers that only play along with another one in the
// list, or with a group in it.
func Leading(all []Player) []Player {
	return slices.DeleteFunc(slices.Clone(all), func(p Player) bool {
		return slices.ContainsFunc(all, func(o Player) bool { return o.ID == p.Leader && o.ID != p.ID && o.on() })
	})
}

// Playing returns the speakers with music on, paused or not, and marks the hidden
// ones. If the server cannot be reached there are none, and it is left alone for a
// minute.
func (c *shared) Playing(ctx context.Context) []Player {
	c.seen.mu.Lock()
	defer c.seen.mu.Unlock()
	if time.Now().After(c.seen.until) {
		c.look(ctx)
	}
	out := slices.Clone(c.seen.players)
	for i := range out {
		out[i].Hidden = c.seen.hidden[out[i].ID]
	}
	return out
}

func (c *shared) look(ctx context.Context) {
	// A page that is closed meanwhile does not make the server unreachable.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), seenWait)
	defer cancel()
	all, err := c.list(ctx)
	if err != nil && len(all) == 0 {
		c.seen.players, c.seen.until = nil, time.Now().Add(seenAgain)
		return
	}
	c.seen.players = slices.DeleteFunc(Leading(all), func(p Player) bool { return !p.on() })
	c.seen.until = time.Now().Add(seenFresh)
	for id := range c.seen.hidden {
		if !slices.ContainsFunc(c.seen.players, func(p Player) bool { return p.ID == id }) {
			delete(c.seen.hidden, id)
		}
	}
}

// LookAgain has the next Playing ask the server.
func (c *shared) LookAgain() {
	c.seen.mu.Lock()
	defer c.seen.mu.Unlock()
	c.seen.until = time.Time{}
}

// Show undoes Hide.
func (c *shared) Show(id string) {
	c.seen.mu.Lock()
	defer c.seen.mu.Unlock()
	delete(c.seen.hidden, id)
}

// Hide marks a speaker as hidden until the music there stops.
func (c *shared) Hide(id string) {
	c.seen.mu.Lock()
	defer c.seen.mu.Unlock()
	if c.seen.hidden == nil {
		c.seen.hidden = map[string]bool{}
	}
	c.seen.hidden[id] = true
}
