package assistant

import (
	"context"
	"errors"
	"slices"

	"tuesdaisy/internal/music"
)

// ErrMusicButton is returned for a button that the card does not have.
var ErrMusicButton = errors.New("there is no such button, or the volume is not 0 to 100")

// NowPlaying is a speaker with music on, for the page. It does not involve a model.
type NowPlaying struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	State  string `json:"state"` // playing or paused
	Title  string `json:"title"`
	Artist string `json:"artist"`
	Album  string `json:"album"`
	Volume int    `json:"volume"` // -1 if it cannot be set
	Cover  string `json:"cover,omitempty"`
	Hidden bool   `json:"hidden,omitempty"`
}

// NowPlaying returns what is on, whoever started it.
func (a *Assistant) NowPlaying(ctx context.Context) []NowPlaying {
	out := []NowPlaying{}
	if c := a.Connected().Music; c != nil {
		for _, p := range c.Playing(ctx) {
			out = append(out, NowPlaying{ID: p.ID, Name: p.Name, State: p.State, Title: p.Title, Artist: p.Artist, Album: p.Album, Volume: p.Volume, Cover: p.Cover, Hidden: p.Hidden})
		}
	}
	return out
}

// MusicCover returns the picture with what is playing.
func (a *Assistant) MusicCover(ctx context.Context, key string) (music.Cover, error) {
	c := a.Connected().Music
	if c == nil {
		return music.Cover{}, music.ErrNoCover
	}
	return c.Cover(ctx, key)
}

// PressMusic carries out the user's own tap on the card of a speaker. No tool may
// lead here.
func (a *Assistant) PressMusic(ctx context.Context, id, action string, volume int) error {
	c := a.Connected().Music
	if c == nil {
		return ErrNoCard
	}
	all := c.Playing(ctx)
	i := slices.IndexFunc(all, func(p music.Player) bool { return p.ID == id })
	if i < 0 {
		return ErrNoCard
	}
	defer c.LookAgain()
	switch {
	case action == "hide":
		c.Hide(id)
		return nil
	case action == "show":
		c.Show(id)
		return nil
	case action == "volume" && volume >= 0 && volume <= 100:
		return c.SetVolume(ctx, all[i], volume)
	case slices.Contains(music.Actions, action):
		return c.Do(ctx, id, action)
	}
	return ErrMusicButton
}
