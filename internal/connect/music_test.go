package connect

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tuesdaisy/internal/music"
)

func TestMusic(t *testing.T) {
	m, _ := setup(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+appWord {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	in := Music{MusicSettings{URL: srv.URL}, "wrong"}
	if err := m.SaveMusic(t.Context(), MusicService, in); !errors.Is(err, ErrConnect) || m.Music(MusicService) != nil {
		t.Fatal(err)
	}
	in.Token = appWord
	if err := m.SaveMusic(t.Context(), MusicService, in); err != nil {
		t.Fatal(err)
	}
	in.Token = ""
	if err := m.SaveMusic(t.Context(), MusicService, in); err != nil {
		t.Fatal("the kept token was not used:", err)
	}
	if n := again(m); n.Music(MusicService) == nil || n.Assistant.Connected().Music == nil {
		t.Fatal("not there after a restart")
	}
	in.URL += "/other"
	if err := m.SaveMusic(t.Context(), MusicService, in); !errors.Is(err, ErrInput) {
		t.Fatal("the token went to another address:", err)
	}
	if err := m.RemoveMusic(MusicService); err != nil || m.Music(MusicService) != nil || m.Assistant.Connected().Music != nil {
		t.Fatal(err)
	}
	if err := m.RemoveMusic(MusicService); !errors.Is(err, ErrNone) {
		t.Fatal(err)
	}
}

func TestPlex(t *testing.T) {
	m, _ := setup(t)
	signed := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v2/pins" || r.URL.Path == "/api/v2/pins/5":
			_, _ = w.Write([]byte(`{"id":5,"code":"abc","authToken":"` + signed + `"}`))
		case r.Header.Get("X-Plex-Token") != appWord:
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/api/v2/resources":
			_, _ = w.Write([]byte(`[]`))
		default:
			_, _ = w.Write([]byte(`{"MediaContainer":{}}`))
		}
	}))
	defer srv.Close()
	m.PlexTV = srv.URL
	in := Music{MusicSettings: MusicSettings{URL: srv.URL}}
	if err := m.SaveMusic(t.Context(), PlexService, in); !errors.Is(err, ErrInput) {
		t.Fatal(err)
	}
	if page, err := m.SignInPlex(t.Context(), in); err != nil || !strings.Contains(page, "code=abc") {
		t.Fatal(page, err)
	}
	if err := m.SaveMusic(t.Context(), PlexService, in); !errors.Is(err, ErrConnect) || m.Music(PlexService) != nil {
		t.Fatal("connected before the user signed in:", err)
	}
	signed = appWord
	if err := m.SaveMusic(t.Context(), PlexService, in); err != nil {
		t.Fatal(err)
	}
	if err := m.SaveMusic(t.Context(), PlexService, in); err != nil {
		t.Fatal("the kept token was not used:", err)
	}
	n := again(m)
	if use := n.Assistant.Connected().Music; n.Music(PlexService) == nil || n.Music(MusicService) != nil || !music.Has(use, music.PlexName) || music.Has(use, music.AssistantName) {
		t.Fatal("not as it was after a restart")
	}
	if err := m.RemoveMusic(PlexService); err != nil || m.Music(PlexService) != nil || m.Assistant.Connected().Music != nil {
		t.Fatal(err)
	}
}
