package server

import (
	"strings"
	"testing"
)

func TestReact(t *testing.T) {
	f := &fake{}
	s, h := setup(t, f, 1000)
	do(h, "POST", "/api/messages", `{"content":"hello"}`)
	log, err := s.Store.Recent("", 10)
	if err != nil || len(log) != 2 {
		t.Fatal(log, err)
	}
	put := func(id, emoji string) int {
		return do(h, "PUT", "/api/messages/"+id+"/reaction", `{"emoji":"`+emoji+`"}`).Code
	}
	for _, c := range []struct {
		id, emoji string
		want      int
	}{{log[1].ID, "👍", 200}, {log[1].ID, "🍕", 400}, {log[0].ID, "👍", 404}, {"nope", "👍", 404}} {
		if got := put(c.id, c.emoji); got != c.want {
			t.Error(c, got)
		}
	}
	f.seen = nil
	if log, err = s.Store.Recent("", 10); err != nil || log[1].Reaction != "👍" || f.seen != nil {
		t.Fatal(log, err, f.seen)
	}
	do(h, "POST", "/api/messages", `{"content":"next"}`)
	if last := f.seen[len(f.seen)-1].Content; !strings.Contains(last, "👍 (agrees): \"answer\"") {
		t.Error(last)
	}
	if put(log[1].ID, "") != 200 {
		t.Fatal("not taken off")
	}
	if log, err = s.Store.Recent("", 10); err != nil || log[1].Reaction != "" {
		t.Fatal(log, err)
	}
}
