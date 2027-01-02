package music

import (
	"testing"
)

func TestJoin(t *testing.T) {
	if Join() != nil {
		t.Error("something of nothing")
	}
	f, c, _ := start(t)
	f.answers["players/all"] = `[{"player_id":"k","name":"Kitchen","available":true,"playback_state":"playing"}]`
	f.answers["music/search"] = `{"tracks":[{"uri":"plex://track/3","name":"Song"}]}`
	g, p := startPlex(t)
	both := Join(c, p)
	all, err := both.Players(t.Context())
	if err != nil || len(all) != 4 || all[0].Via != AssistantName || all[1].Via != PlexName {
		t.Fatalf("%+v %v", all, err)
	}
	found, err := both.Search(t.Context(), "song")
	if err != nil || len(found) != 5 {
		t.Fatal(found, err)
	}
	// Music Assistant may have a Plex of its own behind it.
	f.asked, g.asked = nil, nil
	for player, uri := range map[string]string{"k": "plex-server://track/3", "plex:amp": "plex://track/3"} {
		if err := both.Play(t.Context(), player, uri, ""); err == nil {
			t.Error("played on the other server:", player, uri)
		}
	}
	if len(f.asked)+len(g.asked) > 0 {
		t.Error("asked anyway:", f.asked, g.asked)
	}
	if err := both.Do(t.Context(), "plex:amp", "pause"); err != nil || len(g.asked) != 1 || len(f.asked) != 0 {
		t.Error(err, f.asked, g.asked)
	}
	if err := both.Do(t.Context(), "k", "pause"); err != nil || len(g.asked) != 1 || len(f.asked) != 1 {
		t.Error(err, f.asked, g.asked)
	}
	// One that is off does not take the other along.
	f.status = 500
	if all, err := both.Players(t.Context()); err == nil || len(all) != 3 {
		t.Error(all, err)
	}
	if found, err := both.Search(t.Context(), "song"); err != nil || len(found) != 4 {
		t.Error(found, err)
	}
}
