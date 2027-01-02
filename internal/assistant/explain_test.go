package assistant

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

var topics = []string{"start", "kept", "forgetting", "actions", "who_sees", "leaves", "sharing"}

// Whoever adds a table has to tell the user about it: put it here, with words
// that explain_self has for it under kept.
var tablesTold = map[string]string{
	"messages": "the whole chat", "messages_fts": "the whole chat", "notes": "notes, also those dropped", "events": "events in the calendars",
	"fetches": "web pages opened", "triggers": "timers, also done", "todos": "list items", "lists": "list items", "places": "places;", "parcels": "parcels, also",
	"subscriptions": "which devices get notifications", "cards": "Cards are cleared", "hidden_cards": "Cards are cleared", "settings": "settings;",
	"wakings": "when the user got up", "signals": "Home Assistant reported", "proposals": "approvals and what was decided",
	"state": "For its own working", "request_days": "how often each service", "request_last": "how often each service",
	"choices": "The panel keeps", "cleanups": "what each cleanup did",
}

func TestExplainTellsOfEveryTable(t *testing.T) {
	source, err := os.ReadFile("../store/store.go")
	if err != nil {
		t.Fatal(err)
	}
	kept, err := setup(t).explain("kept")
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile(`CREATE (?:VIRTUAL )?TABLE IF NOT EXISTS (\w+)`).FindAllStringSubmatch(string(source), -1)
	if len(found) < len(tablesTold) {
		t.Fatal("tables not found:", len(found))
	}
	for _, m := range found {
		if words := tablesTold[m[1]]; words == "" || !strings.Contains(kept, words) {
			t.Errorf("explain.go does not tell the user about the table %s", m[1])
		}
	}
}

func TestExplainSelf(t *testing.T) {
	f := setup(t)
	for _, topic := range topics {
		if got := f.do(t, "explain_self", `{"topic":"`+topic+`"}`); !strings.HasPrefix(got, explainHead) {
			t.Error(topic, got)
		}
		if !strings.Contains(string(explainTool), `"`+topic+`"`) {
			t.Error("not offered:", topic)
		}
	}
	if got := f.do(t, "explain_self", `{"topic":"x"}`); !strings.Contains(got, "no topic") {
		t.Error(got)
	}
	f.send(t, "what do you keep?")
	if system := f.chat.seen[len(f.chat.seen)-1].Messages[0].Content; !strings.Contains(system, "explain_self") {
		t.Error("the model is not told to look")
	}
	// Only what is set up, and only what there is to share with.
	f.Flights = nil
	if got, _ := f.explain("leaves"); strings.Contains(got, "FlightByte") {
		t.Error(got)
	}
	if got, _ := f.explain("sharing"); !strings.Contains(got, "nobody else") {
		t.Error(got)
	}
	anna, _ := twoPeople(t)
	if got, _ := anna.explain("sharing"); !strings.Contains(got, "'todo' is always private") {
		t.Error(got)
	}
}

// What explain_self says of forgetting and backups: the old file keeps the text,
// and restoring it does not bring it back. archive has a test of the latter.
func TestForgottenTextStaysInOldBackups(t *testing.T) {
	f := setup(t)
	f.do(t, "todo_add", `{"items":["zebra crossing"]}`)
	path, err := f.Archive.Backup(f.now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Forget(f.todo(t, "zebra crossing").ID); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), "zebra crossing") {
		t.Fatal("old backups are clean now, so explain.go and the docs are wrong:", err)
	}
	if got, _ := f.explain("forgetting"); !strings.Contains(got, "backup files made before still have the text") {
		t.Fatal(got)
	}
}
