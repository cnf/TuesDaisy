package music

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// fakePlex is a server, plex.tv and a player in one, with made-up content. It
// answers as the documentation of Plex and python-plexapi describe.
type fakePlex struct {
	address  string
	sessions string
	timeline string
	clients  string
	signed   string   // the token after the user signed in
	lists    int      // how often plex.tv was asked for players
	asked    []string // what changes something
	leaked   []string // requests to the player with the real token
}

func (f *fakePlex) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token := r.Header.Get("X-Plex-Token")
	if strings.HasPrefix(r.URL.Path, "/api/v2/pins") {
		_, _ = fmt.Fprintf(w, `{"id":5,"code":"abc","authToken":%q}`, f.signed)
		return
	}
	if r.URL.Path == "/resources" || strings.HasPrefix(r.URL.Path, "/player/") {
		f.player(w, r, token)
		return
	}
	if token != "good" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Method == http.MethodPut || r.URL.Path == "/playQueues" {
		f.asked = append(f.asked, r.Method+" "+r.URL.Path+" "+r.URL.RawQuery)
	}
	switch r.URL.Path {
	case "/identity":
		_, _ = io.WriteString(w, `{"MediaContainer":{"machineIdentifier":"srv"}}`)
	case "/security/token":
		_, _ = io.WriteString(w, `{"MediaContainer":{"token":"transient-1"}}`)
	case "/api/v2/resources":
		f.lists++
		_, _ = fmt.Fprintf(w, `[{"name":"Box","clientIdentifier":"srv","provides":"server","presence":true},
{"name":"Living <room>","clientIdentifier":"amp","provides":"client,player,pubsub-player","presence":true,"connections":[{"uri":"http://8.8.8.8:1"},{"uri":%q}]},
{"name":"Old phone","clientIdentifier":"old","provides":"player","presence":false,"connections":[]},
{"name":"Impostor","clientIdentifier":"other","provides":"player","presence":true,"connections":[{"uri":%q}]}]`, f.address, f.address)
	case "/clients":
		_, _ = io.WriteString(w, f.clients)
	case "/status/sessions":
		_, _ = io.WriteString(w, f.sessions)
	case "/hubs/search":
		_, _ = io.WriteString(w, `{"MediaContainer":{"Hub":[{"type":"artist","Metadata":[{"ratingKey":"1","type":"artist","title":"Someone"}]},
{"type":"album","Metadata":[{"ratingKey":"2","type":"album","title":"Record","parentTitle":"Someone"}]},
{"type":"track","Metadata":[{"ratingKey":"3","type":"track","title":"Song","grandparentTitle":"Various","originalTitle":"Guest"}]},
{"type":"movie","Metadata":[{"ratingKey":"4","type":"movie","title":"Film"}]},
{"type":"playlist","Metadata":[{"ratingKey":"5","type":"playlist","title":"Calm","playlistType":"audio"},{"ratingKey":"6","type":"playlist","title":"Films","playlistType":"video"}]}]}}`)
	case "/playQueues", "/playQueues/77":
		_, _ = io.WriteString(w, `{"MediaContainer":{"playQueueID":77,"Metadata":[{"key":"/library/metadata/3"}]}}`)
	case "/library/metadata/2/thumb/9":
		_, _ = io.WriteString(w, "\x89PNG\x0D\x0A\x1A\x0A")
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakePlex) player(w http.ResponseWriter, r *http.Request, token string) {
	if token == "good" {
		f.leaked = append(f.leaked, r.URL.Path)
	}
	switch r.URL.Path {
	case "/resources":
		_, _ = io.WriteString(w, `<MediaContainer><Player title="x" machineIdentifier="amp"/></MediaContainer>`)
	case "/player/timeline/poll":
		_, _ = io.WriteString(w, f.timeline)
	default:
		q := r.URL.Query()
		q.Del("commandID")
		f.asked = append(f.asked, strings.TrimPrefix(r.URL.Path, "/player/playback/")+" "+q.Encode())
		_, _ = io.WriteString(w, "OK")
	}
}

func startPlex(t *testing.T) (*fakePlex, *Plex) {
	t.Helper()
	f := &fakePlex{sessions: `{"MediaContainer":{"size":0}}`,
		timeline: `<MediaContainer><Timeline type="video" state="stopped"/><Timeline type="music" state="playing" volume="40" playQueueID="77"/></MediaContainer>`}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	f.address = srv.URL
	c, err := NewPlex(srv.URL+"/", " good ")
	if err != nil {
		t.Fatal(err)
	}
	c.TV = srv.URL
	t.Cleanup(func() {
		if len(f.leaked) > 0 {
			t.Error("a player got the real token:", f.leaked)
		}
	})
	return f, c
}

func TestPlexPlayers(t *testing.T) {
	f, c := startPlex(t)
	f.sessions = `{"MediaContainer":{"Metadata":[
{"type":"track","title":"Song","grandparentTitle":"Someone","parentTitle":"Record","parentThumb":"/library/metadata/2/thumb/9","Player":{"machineIdentifier":"amp","title":"x","state":"paused"}},
{"type":"track","title":"Tune","grandparentTitle":"Other","Player":{"machineIdentifier":"web","title":"Firefox","state":"buffering"}},
{"type":"movie","title":"Film","Player":{"machineIdentifier":"tv","title":"TV","state":"playing"}}]}}`
	got, err := c.Players(t.Context())
	art := "/library/metadata/2/thumb/9"
	want := []Player{
		{ID: "plex:amp", Name: "Living (room)", State: "paused", Volume: 40, Title: "Song", Artist: "Someone", Album: "Record", art: art, Cover: coverKey(art)},
		{ID: "plex:old", Name: "Old phone", Offline: true, State: "offline", Volume: -1},
		{ID: "plex:other", Name: "Impostor", State: "idle", Volume: -1},
		{ID: "plex:web", Name: "Firefox", State: "playing", Volume: -1, Title: "Tune", Artist: "Other"},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("%+v %v", got, err)
	}
	if on := c.Playing(t.Context()); len(on) != 2 || f.lists != 1 {
		t.Error(on, f.lists)
	}
	if pic, err := c.Cover(t.Context(), coverKey(art)); err != nil || pic.Type != "image/png" {
		t.Error(pic, err)
	}
	for _, path := range []string{"https://evil.test/a.png", "/library/../x", "/other", "/library/a?b"} {
		if _, err := c.picture(t.Context(), path); !errors.Is(err, ErrNoCover) {
			t.Error(path, err)
		}
	}
	bad, err := NewPlex(f.address, "bad")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bad.Players(t.Context()); !errors.Is(err, ErrPlexToken) {
		t.Error(err)
	}
}

func TestPlexSearchAndPlay(t *testing.T) {
	f, c := startPlex(t)
	got, err := c.Search(t.Context(), "some")
	want := []Item{{"plex-server://artist/1", "artist", "Someone", ""}, {"plex-server://album/2", "album", "Record", "Someone"},
		{"plex-server://track/3", "track", "Song", "Guest"}, {"plex-server://playlist/5", "playlist", "Calm", ""}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err := c.Search(t.Context(), "some", "album"); err != nil || !slices.Equal(got, want[1:2]) {
		t.Error(got, err)
	}
	for _, step := range [][2]string{{"plex-server://album/2", ""}, {"plex-server://playlist/5", "add"}, {"plex-server://track/3", "next"}} {
		if err := c.Play(t.Context(), "plex:amp", step[0], step[1]); err != nil {
			t.Fatal(step, err)
		}
	}
	wantAsked := []string{
		"POST /playQueues type=audio&uri=server%3A%2F%2Fsrv%2Fcom.plexapp.plugins.library%2Flibrary%2Fmetadata%2F2",
		"playMedia ",
		"PUT /playQueues/77 playlistID=5", "refreshPlayQueue playQueueID=77&type=music",
		"PUT /playQueues/77 next=1&uri=server%3A%2F%2Fsrv%2Fcom.plexapp.plugins.library%2Flibrary%2Fmetadata%2F3", "refreshPlayQueue playQueueID=77&type=music",
	}
	if len(f.asked) != len(wantAsked) {
		t.Fatal(strings.Join(f.asked, "\n"))
	}
	for i, one := range f.asked {
		if i == 1 {
			for _, part := range []string{"playMedia ", "containerKey=%2FplayQueues%2F77", "token=transient-1", "machineIdentifier=srv", "type=music"} {
				if !strings.Contains(one, part) {
					t.Error(part, "is not in", one)
				}
			}
		} else if one != wantAsked[i] {
			t.Error(one)
		}
	}
	f.asked = nil
	for _, step := range [][3]string{{"amp", "https://evil.test/a", ""}, {"amp", "plex-server://track/3", "replace"}, {"old", "plex-server://track/3", ""}, {"other", "plex-server://track/3", ""}, {"web", "plex-server://track/3", ""}} {
		if err := c.Play(t.Context(), step[0], step[1], step[2]); err == nil {
			t.Error("played", step)
		}
	}
	f.timeline = `<MediaContainer><Timeline type="music" state="stopped"/></MediaContainer>`
	if err := c.Play(t.Context(), "amp", "plex-server://track/3", "add"); err == nil {
		t.Error("added to nothing")
	}
	if len(f.asked) > 0 {
		t.Error("asked anyway:", f.asked)
	}
}

func TestPlexControl(t *testing.T) {
	f, c := startPlex(t)
	for _, err := range []error{c.Do(t.Context(), "plex:amp", "next"), c.Do(t.Context(), "amp", "pause"), c.SetVolume(t.Context(), Player{ID: "amp"}, 0)} {
		if err != nil {
			t.Error(err)
		}
	}
	if want := []string{"skipNext type=music", "pause type=music", "setParameters type=music&volume=0"}; !slices.Equal(f.asked, want) {
		t.Error(f.asked)
	}
	for _, err := range []error{c.Do(t.Context(), "amp", "../x"), c.SetVolume(t.Context(), Player{ID: "amp"}, 101), c.Do(t.Context(), "other", "pause")} {
		if err == nil {
			t.Error("took nonsense")
		}
	}
	for _, address := range []string{"http://plex.example.org:32400", "plex:32400", ""} {
		if _, err := NewPlex(address, "t"); err == nil {
			t.Error("took", address)
		}
	}
}

func TestPlexLink(t *testing.T) {
	f, c := startPlex(t)
	l, err := LinkPlex(t.Context(), c.server+"/", c.TV)
	if err != nil || !strings.HasPrefix(l.Page, "https://app.plex.tv/auth#?") || !strings.Contains(l.Page, "code=abc") || !strings.Contains(l.Page, "clientID="+c.device) {
		t.Fatal(l, err)
	}
	if token, err := l.Token(t.Context()); err == nil {
		t.Error("signed in already:", token)
	}
	f.signed = "good"
	if token, err := l.Token(t.Context()); err != nil || token != "good" {
		t.Error(token, err)
	}
	if !l.For(c.server) || l.For("http://127.0.0.1:1") {
		t.Error("for another server")
	}
}
