package music

import (
	"context"
	"sync"
)

// shared is what every kind of music server needs besides its own commands: what
// a search found, what is playing, and the covers.
type shared struct {
	list  func(context.Context) ([]Player, error)      // all speakers
	fetch func(context.Context, string) (Cover, error) // a picture, by its address

	mu    sync.Mutex
	found map[string]Item // by URI; only these can be played

	seen watch
	art  covers
}

func (c *shared) remember(items []Item) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.found)+len(items) > maxFound {
		clear(c.found)
	}
	for _, one := range items {
		c.found[one.URI] = one
	}
}

// Found returns an item that a search gave. A server may also play any address
// on the web, which a page could talk the model into.
func (c *shared) Found(uri string) (Item, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	one, ok := c.found[uri]
	if !ok {
		return Item{}, ErrNotFound
	}
	return one, nil
}
