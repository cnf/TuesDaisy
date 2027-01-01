package assistant

import (
	"encoding/json"
	"strings"
	"testing"

	"tuesdaisy/docs"
)

func TestReadGuide(t *testing.T) {
	f := setup(t)
	if !json.Valid(guideTool) {
		t.Fatal(string(guideTool))
	}
	seen := map[string]bool{}
	for _, s := range docs.Sections {
		if seen[s.Name] || strings.HasSuffix(s.Name, ": ") || len(s.Text) < 20 || len(s.Text) > 12000 {
			t.Errorf("%q has %d characters, or is there twice", s.Name, len(s.Text))
		}
		seen[s.Name] = true
		if strings.Contains(s.Text, ".md") && strings.Contains(s.Text, "](") && strings.Contains(s.Text, ".md)") {
			t.Errorf("%s has a link that leads nowhere", s.Name)
		}
	}
	got := f.do(t, "read_guide", `{"section":"using-daisy: Places"}`)
	if !strings.Contains(got, "Import from Apple Maps") || !strings.Contains(got, "(https://photon.komoot.io/)") || strings.Contains(got, "](#") || strings.Contains(got, "## Time zones") {
		t.Fatal(got)
	}
	if got := f.do(t, "read_guide", `{"section":"../secrets"}`); !strings.Contains(got, "no part") {
		t.Fatal(got)
	}
}

// Reading about herself is not reading the web, so what they then ask is done.
func TestGuideIsNoOutsideText(t *testing.T) {
	f := setup(t)
	f.chat.then(call("explain_self", args(`{"topic":"start"}`)), call("read_guide", args(`{"section":"using-daisy: Lists"}`)), call("todo_add", args(`{"items":["milk"]}`)), say("Done."))
	f.send(t, "I am new, how do lists work? put milk on one")
	if got := f.lists(t); got != "todo/milk" {
		t.Fatal(got)
	}
}

func TestExplainStart(t *testing.T) {
	f := setup(t)
	f.Flights = nil
	got, err := f.explain("start")
	if err != nil || !strings.Contains(got, "Their calendar: they can add it") || !strings.Contains(got, "Following flights: the owner") || strings.Contains(got, "share groceries") || !strings.Contains(got, "is the owner") {
		t.Fatal(got, err)
	}
	anna, _ := twoPeople(t)
	anna.Guest = true
	if got, err := anna.explain("start"); err != nil || !strings.Contains(got, "share groceries") || !strings.Contains(got, "let in by the owner") {
		t.Fatal(got, err)
	}
}
