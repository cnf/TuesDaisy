package assistant

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tuesdaisy/internal/music"
	"tuesdaisy/internal/store"
)

// withMusic connects a made-up Music Assistant, and returns what it was told to do.
func withMusic(t *testing.T, f *fixture) *[]string {
	t.Helper()
	did := &[]string{}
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
			_, _ = io.WriteString(w, `[{"player_id":"k","name":"Kitchen","available":true,"playback_state":"playing","volume_level":30,"current_media":{"title":"Blue","artist":"Someone"}},{"player_id":"o","name":"Office","available":true,"playback_state":"idle"},{"player_id":"a","name":"Attic","available":false},{"player_id":"w","name":"Web","available":true,"private":true,"hide_in_ui":true,"playback_state":"idle"}]`)
		case "music/search":
			_, _ = io.WriteString(w, `{"tracks":[{"uri":"x://track/1","name":"Song","artists":[{"name":"One"}]}]}`)
		case "player_queues/get_active_queue":
			_, _ = io.WriteString(w, `null`)
		default:
			*did = append(*did, in.Command+" "+string(in.Args))
			_, _ = io.WriteString(w, `null`)
		}
	}))
	t.Cleanup(srv.Close)
	c, err := music.New(srv.URL, "t")
	if err != nil {
		t.Fatal(err)
	}
	f.change(func(l *Connections) { l.Music = c })
	return did
}

func TestMusic(t *testing.T) {
	f := setup(t)
	if got := f.do(t, "music_status", `{}`); !strings.Contains(got, "no music is connected") {
		t.Fatal(got)
	}
	did := withMusic(t, f)
	if got := f.do(t, "music_status", `{}`); !strings.Contains(got, "- 'Kitchen': playing, Blue, by Someone, volume 30\n- 'Office': idle\n- 'Attic': offline\n- 'Web': idle (a browser or app") {
		t.Fatal(got)
	}
	if got := f.do(t, "music_play", `{"id":"x://track/1"}`); !strings.Contains(got, "search for it first") {
		t.Fatal(got)
	}
	if got := f.do(t, "music_search", `{"query":"song"}`); !strings.Contains(got, "- [x://track/1] track: Song, by One") {
		t.Fatal(got)
	}
	for _, one := range []struct{ name, in, want string }{
		{"music_play", `{"id":"x://track/1","speaker":"office","when":"now"}`, `player_queues/play_media {"media":"x://track/1","queue_id":"o"}`},
		{"music_play", `{"id":"x://track/1","when":"add"}`, `player_queues/play_media {"media":"x://track/1","option":"add","queue_id":"k"}`},
		{"music_control", `{"action":"play","speaker":"web"}`, `players/cmd/play {"player_id":"w"}`},
		{"music_control", `{"action":"pause"}`, `players/cmd/pause {"player_id":"k"}`},
		{"music_control", `{"action":"volume","volume":0,"speaker":"Office"}`, `players/cmd/volume_set {"player_id":"o","volume_level":0}`},
	} {
		*did = nil
		if got := f.do(t, one.name, one.in); !strings.HasPrefix(got, "sent to") || strings.Join(*did, "|") != one.want {
			t.Error(one.in, got, *did)
		}
	}
	*did = nil
	for _, in := range []string{`{"action":"pause","speaker":"Garage"}`, `{"action":"pause","speaker":"Attic"}`, `{"action":"volume"}`, `{"action":"volume","volume":101}`, `{"action":"explode"}`} {
		if got := f.do(t, "music_control", in); strings.HasPrefix(got, "sent to") {
			t.Error(in, got)
		}
	}
	if len(*did) != 0 {
		t.Error("done anyway:", *did)
	}
	if all, err := f.Proposals(); err != nil || len(all) != 0 {
		t.Error("asked for a tap:", all, err)
	}
}

// After reading the web, and in a check, it waits for a tap.
func TestMusicWaits(t *testing.T) {
	f := setup(t)
	did := withMusic(t, f)
	tr := &turn{refs: map[string]string{}, readWeb: true}
	if _, err := f.music(t.Context(), tr, "music_search", input{Query: "song"}); err != nil {
		t.Fatal(err)
	}
	if got, err := f.music(t.Context(), tr, "music_play", input{ID: "x://track/1", Speaker: "Kitchen"}); err != nil || !strings.HasPrefix(got, "not done yet") || len(*did) != 0 {
		t.Fatal(got, err, *did)
	}
	all, err := f.Proposals()
	if err != nil || len(all) != 1 || all[0].Text != "Play music on 'Kitchen'\nSong, by One (track)" || strings.Contains(all[0].forModel, "Song") {
		t.Fatalf("%+v %v", all, err)
	}
	if err := f.Decide(all[0].ID, true); err != nil || len(*did) != 1 {
		t.Fatal(err, *did)
	}
	if all, err = f.Proposals(); err != nil || all[0].Status != store.Approved {
		t.Fatal(all, err)
	}
	// What waits is called off once the server is gone.
	if _, err := f.music(t.Context(), tr, "music_control", input{Action: "stop"}); err != nil {
		t.Fatal(err)
	}
	if err := f.Replace(Connections{}, Gone{Music: true}); err != nil {
		t.Fatal(err)
	}
	if all, err = f.Proposals(); err != nil || all[0].Status == store.Pending || len(*did) != 1 {
		t.Fatal(all, err, *did)
	}
	tr.readMail = true
	if err := tr.refuses("music_search", input{}); err == nil {
		t.Error("a search can carry out what a mail says")
	}
}

// A group and the speakers in it are one thing to pause.
func TestMusicGroup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[{"player_id":"k","name":"Kitchen","available":true,"playback_state":"playing","active_group":"g"},{"player_id":"g","name":"Downstairs","type":"group","available":true,"playback_state":"playing"}]`)
	}))
	defer srv.Close()
	c, err := music.New(srv.URL, "t")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"": "g", "kitchen": "k"} {
		if p, err := speaker(t.Context(), c, name, ""); err != nil || p.ID != want {
			t.Error(name, p, err)
		}
	}
}
