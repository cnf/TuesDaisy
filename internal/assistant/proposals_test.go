package assistant

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/archive"
	"tuesdaisy/internal/store"
)

// afterWeb has the model read the web and then call a tool.
func (f *fixture) afterWeb(t *testing.T, name, arguments string) string {
	t.Helper()
	f.chat.then(call("web_search", args(`{"query":"q"}`)))
	return f.do(t, name, arguments)
}

func (f *fixture) proposals(t *testing.T) []Proposal {
	t.Helper()
	all, err := f.Proposals()
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func TestProposalIsWhatHappens(t *testing.T) {
	f := setup(t) // Monday 2027-06-07 12:00
	withWeb(t, f)
	f.eventIn(t, "own", "e1", "Dentist", "2027-06-10 09:00", "2027-06-10 09:30")
	f.do(t, "remember", `{"text":"Likes jazz.","kind":"fact"}`)
	note := f.notes(t)[0].ID
	for _, c := range []struct{ tool, arguments, text string }{
		{"calendar_add", `{"title":"Concert","start":"2027-06-12 20:00","calendar":"shared","location":"Ghent","remind_before":60}`,
			"Add: Sat 2027-06-12 20:00 (end not known): Concert @ Ghent, reminder 60 min before (shared calendar)"},
		{"calendar_change", `{"id":"e1","start":"2027-06-11 11:00"}`,
			"Change: Thu 2027-06-10 09:00-09:30: Dentist (Daisy's calendar)\nto: Fri 2027-06-11 11:00-11:30: Dentist (Daisy's calendar)"},
		{"remember", `{"text":"Likes blues.","kind":"fact","replaces":"` + note + `"}`, "Change the note: Likes jazz.\nto: Likes blues."},
		{"remember", `{"text":"Tickets go on sale.","kind":"open","until":"2027-06-09"}`, "Remember: Tickets go on sale. (until 2027-06-09)"},
	} {
		events, notes := len(f.events(t)), len(f.notes(t))
		if got := f.afterWeb(t, c.tool, c.arguments); !strings.Contains(got, "not done yet") {
			t.Fatal(got)
		}
		p := f.proposals(t)[0]
		if p.Text != c.text || p.Status != store.Pending {
			t.Fatalf("%+v", p)
		}
		if len(f.events(t)) != events || len(f.notes(t)) != notes {
			t.Fatal("done without a tap")
		}
		// Neither saying yes nor asking twice does anything.
		if got := f.afterWeb(t, c.tool, c.arguments); !strings.Contains(got, "already proposed") {
			t.Fatal(got)
		}
		f.send(t, "yes")
		if l := last(f.chat.seen[len(f.chat.seen)-1]); !strings.Contains(l, "waits for the user's tap, not done: "+strings.ReplaceAll(c.text, "\n", " ")) {
			t.Fatal(l)
		}
		if err := f.Decide(p.ID, true); err != nil {
			t.Fatal(err)
		}
		if err := f.Decide(p.ID, true); !errors.Is(err, ErrDecided) {
			t.Fatal(err)
		}
	}
	all, err := f.calendarEvents(f.now, f.now.AddDate(0, 0, 14))
	if err != nil {
		t.Fatal(err)
	}
	events := eventLines(all, 10)
	if strings.Count(events, "\n") != 2 || !strings.Contains(events, "Fri 2027-06-11 11:00-11:30: Dentist") || !strings.Contains(events, "Concert @ Ghent") {
		t.Fatal(events)
	}
	if n := f.notes(t); len(n) != 2 || n[0].Text != "Likes blues." {
		t.Fatalf("%+v", n)
	}
}

func TestProposalsThatComeToNothing(t *testing.T) {
	f := setup(t)
	withWeb(t, f)
	f.event(t, "e1", "Dentist", "2027-06-10 09:00", "")
	drop := func() string {
		t.Helper()
		if got := f.afterWeb(t, "calendar_cancel", `{"id":"e1","reason":"r"}`); !strings.Contains(got, "Proposed as") {
			t.Fatal(got)
		}
		return f.proposals(t)[0].ID
	}
	if err := f.Decide("p0", true); !errors.Is(err, ErrNoProposal) {
		t.Fatal(err)
	}
	// Moved in the meantime.
	id := drop()
	f.do(t, "calendar_change", `{"id":"e1","start":"2027-06-10 10:00"}`)
	if err := f.Decide(id, true); !errors.Is(err, ErrOutdated) || f.proposals(t)[0].Status != store.Outdated {
		t.Fatal(err)
	}
	// Rejected, and not brought up again.
	id = drop()
	if err := f.Decide(id, false); err != nil {
		t.Fatal(err)
	}
	if err := f.Decide(id, true); !errors.Is(err, ErrDecided) {
		t.Fatal(err)
	}
	if got := f.afterWeb(t, "calendar_cancel", `{"id":"e1","reason":"again"}`); !strings.Contains(got, "rejected exactly this") {
		t.Fatal(got)
	}
	// Left alone for a day.
	f.now = f.now.Add(25 * time.Hour)
	id = drop()
	f.now = f.now.Add(proposalLasts)
	if err := f.Decide(id, true); !errors.Is(err, ErrDecided) || f.proposals(t)[0].Status != expired {
		t.Fatal(err)
	}
	if len(f.events(t)) != 1 {
		t.Fatal(f.events(t))
	}
	for i := range maxProposals + 1 {
		got := f.afterWeb(t, "remember", fmt.Sprintf(`{"text":"fact %d","kind":"fact"}`, i))
		if strings.Contains(got, "waiting already") != (i == maxProposals) {
			t.Fatal(i, got)
		}
	}
}

func TestProposalKeepsTheSystemPrompt(t *testing.T) {
	f := setup(t)
	withWeb(t, f)
	f.afterWeb(t, "remember", `{"text":"Likes jazz.","kind":"fact"}`)
	f.now = f.now.Add(20 * time.Hour)
	system := func() string { return f.chat.seen[len(f.chat.seen)-1].Messages[0].Content }
	f.send(t, "morning")
	before := system()
	if err := f.Decide(f.proposals(t)[0].ID, true); err != nil {
		t.Fatal(err)
	}
	f.send(t, "ok")
	if system() != before || !strings.Contains(last(f.chat.seen[len(f.chat.seen)-1]), "Likes jazz.") {
		t.Fatal(system())
	}
}

func TestForgettingTakesProposalsAlong(t *testing.T) {
	f := setup(t)
	withWeb(t, f)
	f.event(t, "e1", "zebra", "2027-06-10 09:00", "")
	f.afterWeb(t, "remember", `{"text":"zebra fact","kind":"fact"}`)
	source := f.proposals(t)[0].Source
	f.afterWeb(t, "calendar_cancel", `{"id":"e1","reason":"r"}`)
	if _, err := f.Archive.Backup(f.now); err != nil {
		t.Fatal(err)
	}
	g := setup(t)
	if _, err := g.Archive.Restore(backupOf(t, f)); err != nil {
		t.Fatal(err)
	}
	if got := g.proposals(t); len(got) != 2 || got[0] != f.proposals(t)[0] {
		t.Fatal("not restored:", got)
	}
	if _, err := f.Forget(source); err != nil {
		t.Fatal(err)
	}
	if got := f.proposals(t); len(got) != 1 {
		t.Fatal(got)
	}
	if _, err := f.Forget("e1"); err != nil {
		t.Fatal(err)
	}
	if got := f.proposals(t); len(got) != 0 {
		t.Fatal(got)
	}
	h := setup(t)
	h.Archive = &archive.Archive{Store: h.Store, Dir: h.Archive.Dir, Journal: f.Archive.Journal}
	if snap, err := h.Archive.Restore(backupOf(t, f)); err != nil || len(snap.Proposals) != 0 {
		t.Fatal(snap.Proposals, err)
	}
}
