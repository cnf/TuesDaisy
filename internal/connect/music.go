package connect

import (
	"context"
	"strings"

	"tuesdaisy/internal/assistant"
	"tuesdaisy/internal/music"
)

// MusicService is what the requests to Music Assistant are counted as.
const MusicService = "music"

// MusicSettings are what the page may show of the music server.
type MusicSettings struct {
	URL string `json:"url"`
}

// Music is the server with its token, as it is sent here and kept in the file.
type Music struct {
	MusicSettings
	Token string `json:"token"`
}

// ShownMusic is the server as the page lists it.
type ShownMusic struct {
	MusicSettings
	Problem string `json:"problem,omitempty"` // why it is not in use
}

// useMusic adds the server to links, if there is one.
func (m *Manager) useMusic(one *Music, links *assistant.Connections) {
	m.badMusic = ""
	if one == nil {
		return
	}
	m.Secrets.Add(one.Token)
	c, err := music.New(one.URL, one.Token)
	if err != nil {
		m.badMusic = err.Error()
		return
	}
	if m.Count != nil {
		m.Count(assistant.Connections{Music: c})
	}
	links.Music = c
}

// Music returns the server, or nil. Nothing in it is a secret.
func (m *Manager) Music() *ShownMusic {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.all.Music == nil {
		return nil
	}
	return &ShownMusic{MusicSettings: m.all.Music.MusicSettings, Problem: m.badMusic}
}

// SaveMusic connects the server, in place of the one there was, if its speakers
// can be listed. Without a token it keeps the old one, for the same address only.
func (m *Manager) SaveMusic(ctx context.Context, in Music) error {
	m.changing.Lock()
	defer m.changing.Unlock()
	all, err := m.state()
	if err != nil {
		return err
	}
	in.URL, in.Token = strings.TrimSpace(in.URL), strings.TrimSpace(in.Token)
	same := all.Music != nil && all.Music.URL == in.URL
	if same && in.Token == "" {
		in.Token = all.Music.Token
	}
	c, err := music.New(in.URL, in.Token)
	if err != nil {
		return refuse(ErrInput, "%v", err)
	}
	m.Secrets.Add(in.Token)
	if _, err := c.Players(ctx); err != nil {
		return refuse(ErrConnect, "%s", m.Secrets.Censor(err.Error()))
	}
	gone := assistant.Gone{Music: all.Music != nil && !same}
	all.Music = &in
	return m.worked(MusicService, m.save(all, gone))
}

// RemoveMusic disconnects the server and forgets its token.
func (m *Manager) RemoveMusic() error {
	m.changing.Lock()
	defer m.changing.Unlock()
	all, err := m.state()
	if err != nil {
		return err
	}
	if all.Music == nil {
		return ErrNone
	}
	all.Music = nil
	return m.save(all, assistant.Gone{Music: true})
}
