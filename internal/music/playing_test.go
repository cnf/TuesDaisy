package music

import (
	"strings"
	"testing"
)

func TestPlaying(t *testing.T) {
	f, c, _ := start(t)
	const all = `[
{"player_id":"g","name":"Downstairs","type":"group","available":true,"playback_state":"playing","group_volume":20,"current_media":{"title":"Song"}},
{"player_id":"k","name":"Kitchen","available":true,"playback_state":"playing","active_group":"g","synced_to":"h"},
{"player_id":"h","name":"Hall","available":true,"playback_state":"playing","active_group":"g","synced_to":null},
{"player_id":"o","name":"Office","available":true,"playback_state":"paused","synced_to":"unknown"},
{"player_id":"b","name":"Bath","available":true,"playback_state":"idle"}]`
	f.answers["players/all"] = all
	names := func() string {
		var out []string
		for _, p := range c.Playing(t.Context()) {
			if !p.Hidden {
				out = append(out, p.Name)
			}
		}
		return strings.Join(out, ",")
	}
	if got := names(); got != "Downstairs,Office" {
		t.Fatal(got)
	}
	if names(); len(f.asked) != 1 {
		t.Error("asked each time:", f.asked)
	}
	c.Hide("o")
	c.Show("o")
	if got := names(); got != "Downstairs,Office" {
		t.Error("not shown again:", got)
	}
	c.Hide("o")
	if got := names(); got != "Downstairs" {
		t.Error("not hidden:", got)
	}
	c.LookAgain()
	if got := names(); got != "Downstairs" || len(f.asked) != 2 {
		t.Error("back too soon:", got, f.asked)
	}
	// Once the music has stopped there, the next is shown again.
	f.answers["players/all"] = `[]`
	c.LookAgain()
	if got := names(); got != "" {
		t.Error(got)
	}
	f.answers["players/all"] = all
	c.LookAgain()
	if got := names(); got != "Downstairs,Office" {
		t.Error(got)
	}
	f.status = 503
	c.LookAgain()
	before := len(f.asked)
	for range 3 {
		if got := names(); got != "" {
			t.Error(got)
		}
	}
	if len(f.asked) != before+1 {
		t.Error("kept asking a server that is down:", len(f.asked)-before)
	}
}
