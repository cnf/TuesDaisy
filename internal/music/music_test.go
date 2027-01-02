package music

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// fake answers commands as the published source of Music Assistant 2.11 does,
// with made-up content.
type fake struct {
	status  int
	answers map[string]string
	asked   []string
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Command string          `json:"command"`
		Args    json.RawMessage `json:"args"`
	}
	if r.Method+r.URL.Path != "POST/api" || json.NewDecoder(r.Body).Decode(&in) != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Header.Get("Authorization") != "Bearer good" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	f.asked = append(f.asked, in.Command+" "+string(in.Args))
	if f.status != 0 {
		w.WriteHeader(f.status)
	}
	answer, ok := f.answers[in.Command]
	if !ok {
		answer = "null"
	}
	_, _ = io.WriteString(w, answer)
}

func start(t *testing.T) (*fake, *Client, string) {
	t.Helper()
	f := &fake{answers: map[string]string{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c, err := New(srv.URL+"/", " good ")
	if err != nil {
		t.Fatal(err)
	}
	return f, c, srv.URL
}

func TestPlayers(t *testing.T) {
	f, c, address := start(t)
	f.answers["players/all"] = `[
{"player_id":"k","name":"Kitchen","type":"player","available":true,"enabled":true,"playback_state":"playing","volume_level":30,"current_media":{"uri":"x","title":"A <b>song","artist":"Someone","album":null}},
{"player_id":"g","name":"Downstairs","type":"group","available":true,"playback_state":"idle","volume_level":null,"group_volume":20,"current_media":{"uri":"x","title":"old"}},
{"player_id":"n","name":"Amp","type":"player","available":true,"playback_state":"paused","volume_level":null,"current_media":null},
{"player_id":"1","name":"Attic","available":false,"playback_state":"playing","volume_level":5},{"player_id":"2","name":"hidden","available":true,"hide_in_ui":true},
{"player_id":"w","name":"Web (Firefox)","type":"player","available":true,"hide_in_ui":true,"private":true,"playback_state":"idle","volume_level":100},{"player_id":"5","name":"line-in","type":"source","available":true},{"player_id":"6","name":"lamp","type":"light","available":true},{"player_id":"7","name":"knob","type":"controller","available":false},{"player_id":"4","name":"disabled","available":true,"enabled":false}]`
	got, err := c.Players(t.Context())
	want := []Player{
		{ID: "k", Name: "Kitchen", State: "playing", Volume: 30, Title: "A (b)song", Artist: "Someone"},
		{ID: "g", Name: "Downstairs", Group: true, State: "idle", Volume: 20},
		{ID: "n", Name: "Amp", State: "paused", Volume: -1},
		{ID: "1", Name: "Attic", Offline: true, State: "offline", Volume: -1},
		{ID: "w", Name: "Web (Firefox)", App: true, State: "idle", Volume: 100},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("%+v %v", got, err)
	}
	bad, err := New(address, "bad")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bad.Players(t.Context()); !errors.Is(err, ErrToken) {
		t.Error(err)
	}
	f.answers["players/all"] = `<html>`
	if _, err := c.Players(t.Context()); err == nil {
		t.Error("took a web page for an answer")
	}
	f.status, f.answers["players/all"] = 400, `{"message_id":"1","error_code":5,"details":"No <such> thing"}`
	if _, err := c.Players(t.Context()); err == nil || !strings.Contains(err.Error(), "No (such) thing") {
		t.Error(err)
	}
}

func TestSearchAndPlay(t *testing.T) {
	f, c, _ := start(t)
	f.answers["music/search"] = `{"tracks":[{"uri":"spotify://track/1","name":"Song","version":"Live","artists":[{"name":"One"},{"name":"Two"}]},{"uri":"spotify://track/2","name":"no","is_playable":false}],
"albums":[],"radio":[{"uri":"library://radio/3","name":"Radio 1"}],"genres":[{"uri":"library://genre/1","name":"jazz"}]}`
	got, err := c.Search(t.Context(), "song", "track", "radio")
	want := []Item{{"spotify://track/1", "track", "Song (Live)", "One, Two"}, {"library://radio/3", "radio", "Radio 1", ""}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("%+v %v", got, err)
	}
	if one, err := c.Found("library://radio/3"); err != nil || one != want[1] {
		t.Error(one, err)
	}
	for _, uri := range []string{"https://evil.test/a.mp3", "spotify://track/2", ""} {
		if _, err := c.Found(uri); !errors.Is(err, ErrNotFound) {
			t.Error(uri, err)
		}
	}
	f.asked = nil
	f.answers["player_queues/get_active_queue"] = `{"queue_id":"leader"}`
	if err := c.Play(t.Context(), "k", "spotify://track/1", "next"); err != nil {
		t.Fatal(err)
	}
	delete(f.answers, "player_queues/get_active_queue")
	if err := c.Play(t.Context(), "k", "spotify://track/1", ""); err != nil {
		t.Fatal(err)
	}
	if err := c.Play(t.Context(), "k", "x", "replace"); err == nil {
		t.Error("took any option")
	}
	wantAsked := []string{
		`player_queues/get_active_queue {"player_id":"k"}`, `player_queues/play_media {"media":"spotify://track/1","option":"next","queue_id":"leader"}`,
		`player_queues/get_active_queue {"player_id":"k"}`, `player_queues/play_media {"media":"spotify://track/1","queue_id":"k"}`,
	}
	if !slices.Equal(f.asked, wantAsked) {
		t.Error(f.asked)
	}
}

func TestControl(t *testing.T) {
	f, c, _ := start(t)
	for _, err := range []error{c.Do(t.Context(), "k", "pause"), c.SetVolume(t.Context(), Player{ID: "k"}, 0), c.SetVolume(t.Context(), Player{ID: "g", Group: true}, 100)} {
		if err != nil {
			t.Error(err)
		}
	}
	want := []string{`players/cmd/pause {"player_id":"k"}`, `players/cmd/volume_set {"player_id":"k","volume_level":0}`, `players/cmd/group_volume {"player_id":"g","volume_level":100}`}
	if !slices.Equal(f.asked, want) {
		t.Error(f.asked)
	}
	for _, err := range []error{c.Do(t.Context(), "k", "../x"), c.SetVolume(t.Context(), Player{ID: "k"}, 101), c.SetVolume(t.Context(), Player{ID: "k"}, -1)} {
		if err == nil {
			t.Error("took nonsense")
		}
	}
	if len(f.asked) != len(want) {
		t.Error("asked anyway:", f.asked)
	}
}

func TestAddress(t *testing.T) {
	for address, ok := range map[string]bool{
		"http://192.168.1.10:8095": true, "http://100.100.1.2:8095": true, "http://[::1]:8095": true, "http://homeassistant.local:8095": true,
		"http://music:8095": true, "http://music.tail1.ts.net": true, "https://music.example.org": true,
		"http://music.example.org": false, "http://8.8.8.8:8095": false, "http://ts.net.example.org": false,
		"ftp://music": false, "music:8095": false, "http://a:b@music": false, "": false,
	} {
		if _, err := New(address, "t"); (err == nil) != ok {
			t.Error(address, err)
		}
	}
	if _, err := New("http://music", " "); err == nil {
		t.Error("no token needed")
	}
	srv := httptest.NewServer(http.RedirectHandler("http://127.0.0.1:1/", http.StatusTemporaryRedirect))
	defer srv.Close()
	c, err := New(srv.URL, "t")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Players(t.Context()); err == nil || errors.Is(err, ErrUnreachable) {
		t.Error("followed a redirect:", err)
	}
}
