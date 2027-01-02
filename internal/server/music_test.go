package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"tuesdaisy/internal/assistant"
	"tuesdaisy/internal/music"
)

func TestNowPlaying(t *testing.T) {
	s, h := setup(t, &fake{}, 1000)
	if w := do(h, "GET", "/api/music", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"playing":[]`) {
		t.Fatal(w.Code, w.Body)
	}
	var did []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Command string          `json:"command"`
			Args    json.RawMessage `json:"args"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Error(err)
		}
		switch in.Command {
		case "players/all":
			_, _ = io.WriteString(w, `[{"player_id":"k:1/a","name":"Kitchen","available":true,"playback_state":"playing","volume_level":30,"current_media":{"title":"Blue","artist":"Someone"}},{"player_id":"o","name":"Office","available":true,"playback_state":"idle"}]`)
			return
		case "players/cmd/next":
			w.WriteHeader(http.StatusBadRequest)
		}
		did = append(did, in.Command+" "+string(in.Args))
		_, _ = io.WriteString(w, `null`)
	}))
	defer srv.Close()
	c, err := music.New(srv.URL, "t")
	if err != nil {
		t.Fatal(err)
	}
	s.Assistant.Connect(assistant.Connections{Music: c})
	for _, one := range []struct {
		method, body string
		code         int
		want         string
	}{
		{"GET", "", 200, `{"id":"k:1/a","name":"Kitchen","state":"playing","title":"Blue","artist":"Someone","album":"","volume":30}]`},
		{"POST", `{"id":"k:1/a","action":"pause"}`, 200, ""},
		{"POST", `{"id":"k:1/a","action":"volume","volume":0}`, 200, ""},
		{"POST", `{"id":"k:1/a","action":"volume"}`, 400, "volume"},
		{"POST", `{"id":"k:1/a","action":"volume","volume":101}`, 400, "volume"},
		{"POST", `{"id":"k:1/a","action":"../x"}`, 400, "button"},
		{"POST", `{"id":"o","action":"play"}`, 404, ""},
		{"POST", `{"id":"k:1/a","action":"next"}`, 502, ""},
		{"POST", `x`, 400, ""},
		{"POST", `{"id":"k:1/a","action":"hide"}`, 200, ""},
		{"GET", "", 200, `"playing":[]`},
	} {
		if w := do(h, one.method, "/api/music", one.body); w.Code != one.code || !strings.Contains(w.Body.String(), one.want) {
			t.Errorf("%s %s: %d %s", one.method, one.body, w.Code, w.Body)
		}
	}
	want := []string{`players/cmd/pause {"player_id":"k:1/a"}`, `players/cmd/volume_set {"player_id":"k:1/a","volume_level":0}`, `players/cmd/next {"player_id":"k:1/a"}`}
	if !slices.Equal(did, want) {
		t.Error(did)
	}
	if w := do(h, "POST", "/api/music", `{"id":"k:1/a","action":"stop"}`, "Origin", "https://evil.test"); w.Code != 403 {
		t.Error("another site can press the buttons:", w.Code)
	}
}
