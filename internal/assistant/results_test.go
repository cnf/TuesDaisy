package assistant

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestShowResults(t *testing.T) {
	f, _ := withData(t)
	f.chat.then(call("data_run", args(`{"provider":"shop","capability":"search","options":{"q":"lamp"}}`)),
		call("show_results", args(`{"title":"Lamps","results":[{"ref":"r9"}]}`)),
		call("show_results", args(`{"title":"Lamps","results":[{"ref":"r1","pick":true,"note":"Bright."},{"ref":"r1"}],"show":["echo"]}`)),
		say("I would take this one."))
	f.send(t, "find me a lamp")
	got := f.results()
	if !strings.HasPrefix(got[1], "error: there is no result") || !strings.Contains(got[2], "do not repeat it") || strings.Contains(got[2], "None is marked") {
		t.Fatal(got)
	}
	all, err := f.Store.All()
	if err != nil {
		t.Fatal(err)
	}
	m := all[len(all)-1]
	if m.Content != "I would take this one.\n\nLamps:\n- Lamp (my pick): Lights; $5; echo: evil.test/?secret; https://shop.test/lamp; Bright." {
		t.Fatalf("%q", m.Content)
	}
	if !strings.Contains(m.List, `"links":["https://shop.test/lamp"]`) || !strings.HasSuffix(m.List, `"from":22}`) {
		t.Fatal(m.List)
	}
	if !strings.Contains(m.List, `"source":"shop","lead":"price"`) {
		t.Fatal(m.List)
	}
	// Nothing is left for the next message.
	if got := f.do(t, "show_results", `{"title":"Lamps","results":[{"ref":"r1"}]}`); !strings.HasPrefix(got, "error: ") {
		t.Fatal(got)
	}
	if all, err = f.Store.All(); err != nil || all[len(all)-1].List != "" {
		t.Fatal(err)
	}
}

func TestListStaysOnScreen(t *testing.T) {
	f, _ := withData(t)
	list := func() {
		f.chat.then(call("data_run", args(`{"provider":"shop","capability":"search","options":{"q":"lamp"}}`)),
			call("show_results", args(`{"title":"Lamps","results":[{"ref":"r1"}]}`)), say("This one."))
		f.send(t, "find me a lamp")
	}
	list()
	if got := f.results(); !strings.Contains(got[len(got)-1], "None is marked as your pick") {
		t.Fatal(got)
	}
	c, err := f.Choice()
	if err != nil || c == nil || c.Kind != "results" || c.Title != "Lamps" || len(c.List) == 0 {
		t.Fatal(c, err)
	}
	all, err := f.Store.All()
	if err != nil || all[len(all)-1].ID != c.Message {
		t.Fatal(c.Message, err)
	}
	if err := f.More(t.Context(), c.ID, true); err != ErrNoChoice {
		t.Fatal(err)
	}
	if got := f.do(t, "close_results", `{}`); got != "put back in the chat" {
		t.Fatal(got)
	}
	if c, err := f.Choice(); err != nil || c != nil {
		t.Fatal(c, err)
	}
	if got := f.do(t, "close_results", `{}`); !strings.HasPrefix(got, "error: ") {
		t.Fatal(got)
	}
	// It goes with the reply, and does not outlast the day.
	list()
	if c, err = f.Choice(); err != nil || c == nil {
		t.Fatal(c, err)
	}
	if _, err := f.Forget(c.Message); err != nil {
		t.Fatal(err)
	}
	if c, err := f.Choice(); err != nil || c != nil {
		t.Fatal(c, err)
	}
	f.now = f.now.AddDate(0, 0, 1)
	list()
	f.now = f.now.AddDate(0, 0, 1)
	if c, err := f.Choice(); err != nil || c != nil {
		t.Fatal(c, err)
	}
}

func TestComparing(t *testing.T) {
	f, _ := withData(t)
	f.Data.Daily = 100
	compare := func(rows string) string {
		f.chat.then(call("data_run", args(`{"provider":"shop","capability":"search","options":{"q":"lamp"}}`)),
			call("show_results", args(`{"title":"Lamps","results":[{"ref":"r1","pick":true},{"name":"Torch"}],"compare":%s}`, json.RawMessage(rows))), say("This one."))
		f.send(t, "which is best")
		got := f.results()
		return got[len(got)-1]
	}
	for _, bad := range []string{`[]`, `[{"name":"Light"}]`, `[{"name":"Light","values":["5 lm"]}]`, `[{"name":"Light","field":"x","values":["1","2"]}]`} {
		if got := compare(bad); !strings.HasPrefix(got, "error: ") {
			t.Error(bad, got)
		}
	}
	got := compare(`[{"name":"Light","values":["500 lm","800 lm"],"better":"high"},{"name":"Echo","field":"echo"},{"name":"Weight","values":["1 kg","2 kg"],"better":"low"},{"name":"Price","values":["$1","$2"]},{"name":"Warm","values":["yes","no"]}]`)
	if !strings.Contains(got, "Torch: Light: 800 lm") {
		t.Fatal(got)
	}
	c, err := f.Choice()
	if err != nil || c == nil {
		t.Fatal(err)
	}
	for _, want := range []string{`{"name":"Price","cells":["$5",""]}`, `{"name":"Light","cells":["500 lm","800 lm"],"best":[1],"own":true}`, `{"name":"Echo","cells":["evil.test/?secret",""]}`} {
		if !strings.Contains(string(c.List), want) {
			t.Error(want, string(c.List))
		}
	}
}
