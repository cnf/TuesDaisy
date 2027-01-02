package music

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
)

// What the names of servers are, as the user knows them.
const (
	AssistantName = "Music Assistant"
	PlexName      = "Plex"
)

// Plex marks what is its own with these, so that two servers can be in use.
const (
	plexPlayerMark = "plex:"
	plexItemMark   = "plex-server://"
)

// Service is a music server, or several as one.
type Service interface {
	Name() string
	Use(http.RoundTripper)

	Players(context.Context) ([]Player, error) // may return some with an error
	Search(ctx context.Context, query string, kinds ...string) ([]Item, error)
	Found(uri string) (Item, error)
	Play(ctx context.Context, player, uri, when string) error
	Do(ctx context.Context, player, action string) error
	SetVolume(ctx context.Context, p Player, volume int) error

	Playing(context.Context) []Player
	LookAgain()
	Show(id string)
	Hide(id string)
	Cover(ctx context.Context, key string) (Cover, error)
}

// Name is what the user calls it.
func (c *Client) Name() string { return AssistantName }

// Name is what the user calls it.
func (c *Plex) Name() string { return PlexName }

// Fits reports whether an item is from the server that a player belongs to.
func Fits(player, uri string) bool {
	return OfPlex(player) == strings.HasPrefix(uri, plexItemMark)
}

// Has reports whether a server is in use, by its name.
func Has(s Service, name string) bool {
	if all, ok := s.(several); ok {
		return slices.ContainsFunc(all, func(one Service) bool { return one.Name() == name })
	}
	return s != nil && s.Name() == name
}

// OfPlex reports whether a player is one of Plex.
func OfPlex(player string) bool { return strings.HasPrefix(player, plexPlayerMark) }

// Join makes one of several servers. It returns nil if there are none.
func Join(all ...Service) Service {
	switch len(all) {
	case 0:
		return nil
	case 1:
		return all[0]
	}
	return several(all)
}

type several []Service

// each runs something for all servers at once, as one that is off takes long.
func each[T any](all several, run func(Service) ([]T, error)) ([]T, error) {
	got, failed := make([][]T, len(all)), make([]error, len(all))
	var wait sync.WaitGroup
	for i, s := range all {
		wait.Add(1)
		go func() {
			defer wait.Done()
			got[i], failed[i] = run(s)
		}()
	}
	wait.Wait()
	var out []T
	for _, some := range got {
		out = append(out, some...)
	}
	return out, errors.Join(failed...)
}

func (all several) of(player string) Service {
	for _, s := range all {
		if (s.Name() == PlexName) == OfPlex(player) {
			return s
		}
	}
	return all[0]
}

func (all several) Name() string {
	var names []string
	for _, s := range all {
		names = append(names, s.Name())
	}
	return strings.Join(names, " and ")
}

func (all several) Use(t http.RoundTripper) {
	for _, s := range all {
		s.Use(t)
	}
}

func (all several) Players(ctx context.Context) ([]Player, error) {
	return each(all, func(s Service) ([]Player, error) {
		got, err := s.Players(ctx)
		for i := range got {
			got[i].Via = s.Name()
		}
		return got, err
	})
}

func (all several) Search(ctx context.Context, query string, kinds ...string) ([]Item, error) {
	got, err := each(all, func(s Service) ([]Item, error) { return s.Search(ctx, query, kinds...) })
	if len(got) > 0 {
		return got, nil
	}
	return nil, err
}

func (all several) Found(uri string) (Item, error) {
	for _, s := range all {
		if one, err := s.Found(uri); err == nil {
			return one, nil
		}
	}
	return Item{}, ErrNotFound
}

func (all several) Play(ctx context.Context, player, uri, when string) error {
	if !Fits(player, uri) {
		return errors.New("that speaker belongs to another music server than what was found")
	}
	return all.of(player).Play(ctx, player, uri, when)
}

func (all several) Do(ctx context.Context, player, action string) error {
	return all.of(player).Do(ctx, player, action)
}

func (all several) SetVolume(ctx context.Context, p Player, volume int) error {
	return all.of(p.ID).SetVolume(ctx, p, volume)
}

func (all several) Playing(ctx context.Context) []Player {
	got, _ := each(all, func(s Service) ([]Player, error) { return s.Playing(ctx), nil })
	return got
}

func (all several) LookAgain() {
	for _, s := range all {
		s.LookAgain()
	}
}

func (all several) Show(id string) { all.of(id).Show(id) }
func (all several) Hide(id string) { all.of(id).Hide(id) }

func (all several) Cover(ctx context.Context, key string) (Cover, error) {
	for _, s := range all {
		if pic, err := s.Cover(ctx, key); err == nil {
			return pic, nil
		}
	}
	return Cover{}, ErrNoCover
}
