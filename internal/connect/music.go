package connect

import (
	"context"
	"strings"

	"tuesdaisy/internal/assistant"
	"tuesdaisy/internal/music"
)

// What the requests to music servers are counted as. They also name the servers
// here, of which there is at most one each.
const (
	MusicService = "music" // Music Assistant
	PlexService  = "plex"
)

// MusicSettings are what the page may show of a music server.
type MusicSettings struct {
	URL string `json:"url"`
}

// Music is a server with its token, as it is sent here and kept in the file.
type Music struct {
	MusicSettings
	Token string `json:"token"`
}

// ShownMusic is a server as the page lists it.
type ShownMusic struct {
	MusicSettings
	Problem string `json:"problem,omitempty"` // why it is not in use
}

// ServiceOf is what the requests to a music server are counted as.
func ServiceOf(s music.Service) string {
	if s.Name() == music.PlexName {
		return PlexService
	}
	return MusicService
}

// server is where a music server is kept.
func (k *kept) server(service string) **Music {
	if service == PlexService {
		return &k.Plex
	}
	return &k.Music
}

func goneMusic(service string) assistant.Gone {
	return assistant.Gone{Music: service == MusicService, Plex: service == PlexService}
}

func (m *Manager) musicAt(service string, in Music) (music.Service, error) {
	if service != PlexService {
		c, err := music.New(in.URL, in.Token)
		if err != nil {
			return nil, err
		}
		return c, nil
	}
	c, err := music.NewPlex(in.URL, in.Token)
	if err != nil {
		return nil, err
	}
	if m.PlexTV != "" {
		c.TV = m.PlexTV
	}
	return c, nil
}

// useMusic adds the servers to links.
func (m *Manager) useMusic(all kept, links *assistant.Connections) {
	m.badMusic = map[string]string{}
	var use []music.Service
	for _, service := range []string{MusicService, PlexService} {
		one := *all.server(service)
		if one == nil {
			continue
		}
		m.Secrets.Add(one.Token)
		c, err := m.musicAt(service, *one)
		if err != nil {
			m.badMusic[service] = err.Error()
			continue
		}
		if m.Count != nil {
			m.Count(assistant.Connections{Music: c})
		}
		use = append(use, c)
	}
	links.Music = music.Join(use...)
}

// Music returns a server, or nil. Nothing in it is a secret.
func (m *Manager) Music(service string) *ShownMusic {
	m.mu.Lock()
	defer m.mu.Unlock()
	one := *m.all.server(service)
	if one == nil {
		return nil
	}
	return &ShownMusic{MusicSettings: one.MusicSettings, Problem: m.badMusic[service]}
}

// SignInPlex begins a sign-in with Plex, and returns the page where the user
// finishes it. SaveMusic without a token then uses it.
func (m *Manager) SignInPlex(ctx context.Context, in Music) (string, error) {
	m.changing.Lock()
	defer m.changing.Unlock()
	link, err := music.LinkPlex(ctx, in.URL, m.PlexTV)
	if err != nil {
		return "", refuse(ErrInput, "%v", err)
	}
	m.signing = link
	return link.Page, nil
}

// tokenFor fills in the token that the page did not send: of a sign-in, or the one
// that is kept, for the same address only.
func (m *Manager) tokenFor(ctx context.Context, service string, in Music, old *Music) (string, error) {
	switch {
	case in.Token != "":
		return in.Token, nil
	case service == PlexService && m.signing != nil && m.signing.For(in.URL):
		token, err := m.signing.Token(ctx)
		if err != nil {
			return "", refuse(ErrConnect, "%v", err)
		}
		return token, nil
	case old != nil && old.URL == in.URL:
		return old.Token, nil
	}
	return "", nil
}

// SaveMusic connects a server, in place of the one there was, if its speakers can
// be listed.
func (m *Manager) SaveMusic(ctx context.Context, service string, in Music) error {
	m.changing.Lock()
	defer m.changing.Unlock()
	all, err := m.state()
	if err != nil {
		return err
	}
	slot := all.server(service)
	old := *slot
	in.URL, in.Token = strings.TrimSpace(in.URL), strings.TrimSpace(in.Token)
	if in.Token, err = m.tokenFor(ctx, service, in, old); err != nil {
		return err
	}
	c, err := m.musicAt(service, in)
	if err != nil {
		return refuse(ErrInput, "%v", err)
	}
	m.Secrets.Add(in.Token)
	if found, err := c.Players(ctx); err != nil && len(found) == 0 {
		return refuse(ErrConnect, "%s", m.Secrets.Censor(err.Error()))
	}
	var gone assistant.Gone
	if old != nil && old.URL != in.URL {
		gone = goneMusic(service)
	}
	*slot = &in
	if service == PlexService {
		m.signing = nil
	}
	return m.worked(service, m.save(all, gone))
}

// RemoveMusic disconnects a server and forgets its token.
func (m *Manager) RemoveMusic(service string) error {
	m.changing.Lock()
	defer m.changing.Unlock()
	all, err := m.state()
	if err != nil {
		return err
	}
	slot := all.server(service)
	if *slot == nil {
		return ErrNone
	}
	*slot = nil
	return m.save(all, goneMusic(service))
}
