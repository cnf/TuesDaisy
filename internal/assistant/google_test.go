package assistant

import (
	"errors"
	"strings"
	"testing"

	"tuesdaisy/internal/caldav/caldavtest"
	"tuesdaisy/internal/google/googletest"
	"tuesdaisy/internal/store"
)

func withGoogle(t *testing.T) (*fixture, *googletest.Fake) {
	t.Helper()
	f := setup(t) // Monday 2027-06-07 12:00
	fake, client := googletest.New(t)
	f.change(func(c *Connections) {
		c.Outside = []Outside{{Name: client.Name, Writable: client, For: "appointments"}}
	})
	timed := func(day, from, to string) googletest.Event {
		at := func(clock string) googletest.Event {
			_, start, _, err := when(day+" "+clock, f.now.Location())
			if err != nil {
				t.Fatal(err)
			}
			return googletest.Event{"dateTime": start.Format("2006-01-02T15:04:05Z07:00")}
		}
		return googletest.Event{"start": at(from), "end": at(to)}
	}
	dentist := timed("2027-06-10", "09:00", "09:30")
	dentist["summary"], dentist["location"], dentist["description"] = "Dentist <Ghent>", "Main street", "bring papers"
	fake.Put("dentist", dentist)
	yoga := timed("2027-06-11", "18:00", "19:00")
	yoga["summary"], yoga["recurringEventId"] = "Yoga", "yoga"
	fake.Put("yoga_1", yoga)
	party := timed("2027-06-12", "20:00", "23:00")
	party["summary"], party["attendees"] = "Party", []googletest.Event{{"self": true}, {}}
	fake.Put("party", party)
	if err := client.Refresh(t.Context(), f.now); err != nil {
		t.Fatal(err)
	}
	return f, fake
}

func TestGoogleChangesNeedATap(t *testing.T) {
	f, fake := withGoogle(t)
	for _, c := range []struct{ tool, arguments, text string }{
		{"calendar_add", `{"title":"Concert","start":"2027-06-13 20:00","calendar":"google","location":"Ghent"}`,
			"Add: Sun 2027-06-13 20:00-21:00: Concert @ Ghent (your Google calendar)\nNo end was given, so it gets an hour."},
		{"calendar_add", `{"title":"Trip","start":"2027-06-14","end":"2027-06-16","calendar":"google","tentative":true}`,
			"Add: Mon 2027-06-14 to Wed 2027-06-16, all day: Trip (tentative) (your Google calendar)"},
		{"calendar_change", `{"id":"g:dentist","start":"2027-06-11 11:00"}`,
			"Change: Thu 2027-06-10 09:00-09:30: Dentist (Ghent) @ Main street (your Google calendar)\nto: Fri 2027-06-11 11:00-11:30: Dentist (Ghent) @ Main street (your Google calendar)"},
		{"calendar_cancel", `{"id":"g:yoga_1","reason":"r"}`, "Remove on that date only: Fri 2027-06-11 18:00-19:00: Yoga (your Google calendar)"},
	} {
		writes := fake.Writes()
		// Asked for in the chat, without any web page, and still a proposal.
		if got := f.do(t, c.tool, c.arguments); !strings.Contains(got, "not done yet") {
			t.Fatal(got)
		}
		p := f.proposals(t)[0]
		if p.Text != c.text || fake.Writes() != writes {
			t.Fatalf("%q", p.Text)
		}
		if err := f.Decide(p.ID, true); err != nil {
			t.Fatal(err)
		}
		if fake.Writes() != writes+1 || f.proposals(t)[0].Status != store.Approved {
			t.Fatal("not done")
		}
	}
	// What was not to change is left as it was, word for word.
	if e := fake.Get("dentist"); e["summary"] != "Dentist <Ghent>" || e["description"] != "bring papers" {
		t.Fatal(e)
	}
	got := f.do(t, "calendar_list", `{"from":"2027-06-07","to":"2027-06-20"}`)
	for _, want := range []string{"Fri 2027-06-11 11:00-11:30: Dentist (Ghent) @ Main street [g:dentist, google]", "Sun 2027-06-13 20:00-21:00: Concert", "Mon 2027-06-14 to Wed 2027-06-16, all day: Trip (tentative)"} {
		if !strings.Contains(got, want) {
			t.Error(got)
		}
	}
	if strings.Contains(got, "Yoga") || len(f.events(t)) != 0 {
		t.Fatal(got)
	}
	// All day, and back to a time.
	for _, start := range []string{"2027-06-15", "2027-06-15 10:00"} {
		f.do(t, "calendar_change", `{"id":"g:dentist","start":"`+start+`"}`)
		if err := f.Decide(f.proposals(t)[0].ID, true); err != nil {
			t.Fatal(err)
		}
		begin := fake.Get("dentist")["start"].(map[string]any)
		if (begin["date"] == nil) == (begin["dateTime"] == nil) || (begin["date"] == nil) != strings.Contains(start, ":") {
			t.Fatal(begin)
		}
	}
}

func TestGoogleChangeThatDoesNotGoThrough(t *testing.T) {
	f, fake := withGoogle(t)
	move := func(start string) string {
		t.Helper()
		if got := f.do(t, "calendar_change", `{"id":"g:dentist","start":"`+start+`"}`); !strings.Contains(got, "Proposed as") {
			t.Fatal(got)
		}
		return f.proposals(t)[0].ID
	}
	// Edited by the user in the meantime.
	id := move("2027-06-10 10:00")
	e := fake.Get("dentist")
	e["summary"] = "Dentist"
	fake.Put("dentist", e)
	if err := f.Decide(id, true); !errors.Is(err, ErrOutdated) || f.proposals(t)[0].Status != store.Outdated || fake.Writes() != 0 {
		t.Fatal(err)
	}
	// Out of reach: it stays open, and can be tried again.
	id = move("2027-06-10 11:00")
	fake.Fail(503)
	if err := f.Decide(id, true); !errors.Is(err, ErrNotReached) || f.proposals(t)[0].Status != store.Pending {
		t.Fatal(err)
	}
	fake.Fail(0)
	// Done, but the answer got lost.
	fake.LoseAnswer()
	if err := f.Decide(id, true); !errors.Is(err, ErrNotReached) {
		t.Fatal(err)
	}
	if err := f.Decide(id, true); err != nil || fake.Writes() != 1 {
		t.Fatal(err)
	}
	f.do(t, "calendar_add", `{"title":"Once","start":"2027-06-13","calendar":"google"}`)
	id = f.proposals(t)[0].ID
	fake.LoseAnswer()
	if err := f.Decide(id, true); !errors.Is(err, ErrNotReached) {
		t.Fatal(err)
	}
	if err := f.Decide(id, true); err != nil || len(fake.IDs()) != 4 {
		t.Fatal(err, fake.IDs())
	}
	// Rejected by mistake: asking again in the chat brings it back.
	f.do(t, "calendar_cancel", `{"id":"g:dentist","reason":"r"}`)
	if err := f.Decide(f.proposals(t)[0].ID, false); err != nil {
		t.Fatal(err)
	}
	if got := f.do(t, "calendar_cancel", `{"id":"g:dentist","reason":"r"}`); !strings.Contains(got, "Proposed as") {
		t.Fatal(got)
	}
}

func TestWhatGoogleDoesNotTake(t *testing.T) {
	f, fake := withGoogle(t)
	f.event(t, "e1", "mine", "2027-06-10 09:00", "")
	for _, c := range []struct{ tool, arguments, want string }{
		{"calendar_change", `{"id":"g:party","start":"2027-06-13 20:00"}`, "guests"},
		{"calendar_cancel", `{"id":"g:party","reason":"r"}`, "guests"},
		{"calendar_cancel", `{"id":"g:none","reason":"r"}`, "not there"},
		{"calendar_change", `{"id":"g:dentist","title":"Dentist (Ghent)"}`, "like that already"},
		{"calendar_change", `{"id":"g:dentist","calendar":"own"}`, "cannot move"},
		{"calendar_change", `{"id":"e1","calendar":"google"}`, "cannot move"},
		{"calendar_add", `{"title":"x","start":"2027-06-13 20:00","calendar":"google","remind_before":5}`, "not possible"},
		{"calendar_add", `{"title":"x","start":"soon","calendar":"google"}`, "start:"},
	} {
		if got := f.do(t, c.tool, c.arguments); !strings.HasPrefix(got, "error: ") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %s", c.arguments, got)
		}
	}
	if fake.Writes() != 0 || len(f.proposals(t)) != 0 {
		t.Fatal(f.proposals(t))
	}
	system := f.chat.seen[0].Messages[0].Content
	offered := func() bool {
		for _, tool := range f.toolset() {
			if strings.Contains(string(tool), `"google"`) {
				return true
			}
		}
		return false
	}
	if !strings.Contains(system, "'google'") || !offered() {
		t.Fatal(system)
	}
	f.change(func(c *Connections) { c.Outside = nil })
	if got := f.do(t, "calendar_add", `{"title":"x","start":"2027-06-13","calendar":"google"}`); !strings.Contains(got, `no calendar`) || offered() {
		t.Fatal(got)
	}
}

func TestCardForAGoogleEvent(t *testing.T) {
	f, fake := withGoogle(t)
	f.show(t, `{"title":"Dentist (Ghent)","event_start":"2027-06-10 09:00","until":"2027-06-08 11:00"}`)
	if got := f.titles(t); got != "Dentist (Ghent)" {
		t.Fatal(got)
	}
	e := fake.Get("dentist")
	e["summary"] = "Dental surgeon"
	fake.Put("dentist", e)
	if err := f.Connected().Outside[0].Refresh(t.Context(), f.now); err != nil {
		t.Fatal(err)
	}
	if got := f.titles(t); got != "Dental surgeon" {
		t.Fatal(got)
	}
}

func TestCalendarWithoutATap(t *testing.T) {
	f, fake := withGoogle(t)
	withWeb(t, f)
	family, client := googletest.Named(t, "family")
	f.change(func(c *Connections) {
		c.Outside = append(c.Outside, Outside{Name: client.Name, Writable: client, For: "for my partner too", Direct: true})
	})
	if err := client.Refresh(t.Context(), f.now); err != nil {
		t.Fatal(err)
	}
	const add = `{"title":"Dinner","start":"2027-06-13 19:00","end":"2027-06-13 21:00","calendar":"family"}`
	if got := f.do(t, "calendar_add", add); got != "done in the calendar 'family'" {
		t.Fatal(got)
	}
	if p := f.proposals(t); len(p) != 1 || p[0].Status != store.Direct || p[0].Text != "Add: Sun 2027-06-13 19:00-21:00: Dinner (your calendar 'family')" {
		t.Fatalf("%+v", p)
	}
	id := "family:" + family.IDs()[0]
	if got := f.do(t, "calendar_list", `{"from":"2027-06-07","to":"2027-06-20"}`); !strings.Contains(got, "["+id+", family]") || !strings.Contains(got, "[g:dentist, google]") {
		t.Fatal(got)
	}
	if got := f.do(t, "calendar_change", `{"id":"`+id+`","start":"2027-06-13 20:00"}`); !strings.HasPrefix(got, "done") || family.Writes() != 2 {
		t.Fatal(got)
	}
	// The other one still asks, and nothing moves between them.
	if got := f.do(t, "calendar_cancel", `{"id":"g:dentist","reason":"r"}`); !strings.Contains(got, "not done yet") {
		t.Fatal(got)
	}
	if got := f.do(t, "calendar_change", `{"id":"`+id+`","calendar":"google"}`); !strings.Contains(got, "cannot move") {
		t.Fatal(got)
	}
	// After reading the web it needs a tap here too.
	f.chat.then(call("web_search", args(`{"query":"q"}`)), call("calendar_cancel", args(`{"id":%q,"reason":"r"}`, id)), say("ok"))
	f.send(t, "look it up")
	if all := f.results(); !strings.Contains(all[len(all)-1], "not done yet") || family.Writes() != 2 || fake.Writes() != 0 {
		t.Fatal(all[len(all)-1])
	}
	if err := f.Decide(f.proposals(t)[0].ID, true); err != nil || len(family.IDs()) != 0 || len(fake.IDs()) != 3 {
		t.Fatal(err, family.IDs(), fake.IDs())
	}
	// Out of reach: it is left as a proposal, and done once.
	family.LoseAnswer()
	if got := f.do(t, "calendar_add", add); !strings.HasPrefix(got, "not done, as") {
		t.Fatal(got)
	}
	if err := f.Decide(f.proposals(t)[0].ID, true); err != nil || len(family.IDs()) != 1 {
		t.Fatal(err, family.IDs())
	}
	// One that cannot be read does not hide the other.
	family.Fail(503)
	if err := f.refreshOutside(t.Context()); err == nil || !strings.Contains(err.Error(), "calendar family") {
		t.Fatal(err)
	}
	if e, ok := f.Connected().Outside[0].Event("g:dentist", f.now.Location()); !ok || e.Calendar != "google" {
		t.Fatal(e)
	}
}

func TestOlderProposalIsForGoogle(t *testing.T) {
	f, fake := withGoogle(t)
	f.do(t, "calendar_cancel", `{"id":"g:dentist","reason":"r"}`)
	stored, err := f.Store.Proposals()
	if err != nil {
		t.Fatal(err)
	}
	old := stored[0]
	old.ID, old.Change = "p-old", strings.Replace(old.Change, `"Calendar":"google",`, "", 1)
	if old.Change == stored[0].Change {
		t.Fatal(old.Change)
	}
	if _, err := f.Store.PutProposal(old); err != nil {
		t.Fatal(err)
	}
	if err := f.Decide("p-old", true); err != nil || fake.Get("dentist") != nil {
		t.Fatal(err)
	}
}

func TestCalDAVCalendar(t *testing.T) {
	f := setup(t) // Monday 2027-06-07 12:00
	fake, client := caldavtest.New(t, "family")
	f.change(func(c *Connections) {
		c.Outside = []Outside{{Name: "family", Writable: client, For: "for my partner too"}}
	})
	if got := f.do(t, "calendar_add", `{"title":"Dinner","start":"2027-06-13 19:00","calendar":"family"}`); !strings.Contains(got, "not done yet") || fake.Writes() != 0 {
		t.Fatal(got)
	}
	if err := f.Decide(f.proposals(t)[0].ID, true); err != nil || len(fake.Names()) != 1 {
		t.Fatal(err)
	}
	id := "family:" + fake.Names()[0]
	if got := f.do(t, "calendar_list", `{"from":"2027-06-07","to":"2027-06-20"}`); !strings.Contains(got, "Sun 2027-06-13 19:00-20:00: Dinner ["+id+", family]") {
		t.Fatal(got)
	}
	f.do(t, "calendar_change", `{"id":"`+id+`","start":"2027-06-13 20:00"}`)
	if p := f.proposals(t)[0]; p.Text != "Change: Sun 2027-06-13 19:00-20:00: Dinner (your calendar 'family')\nto: Sun 2027-06-13 20:00-21:00: Dinner (your calendar 'family')" {
		t.Fatal(p.Text)
	}
	if err := f.Decide(f.proposals(t)[0].ID, true); err != nil || fake.Writes() != 2 {
		t.Fatal(err)
	}
	f.do(t, "calendar_cancel", `{"id":"`+id+`","reason":"r"}`)
	if err := f.Decide(f.proposals(t)[0].ID, true); err != nil || len(fake.Names()) != 0 {
		t.Fatal(err)
	}
}

func TestReadOnlyCalendar(t *testing.T) {
	f, fake := withGoogle(t)
	f.do(t, "calendar_cancel", `{"id":"g:dentist","reason":"r"}`)
	f.Connected().Outside[0].ReadOnly = true
	for tool, arguments := range map[string]string{
		"calendar_add":    `{"title":"x","start":"2027-06-13","calendar":"google"}`,
		"calendar_change": `{"id":"g:dentist","title":"x"}`,
		"calendar_cancel": `{"id":"g:dentist","reason":"r"}`,
	} {
		if got := f.do(t, tool, arguments); !strings.Contains(got, "is read-only") {
			t.Error(tool, got)
		}
	}
	// One that was proposed before.
	if err := f.Decide(f.proposals(t)[0].ID, true); err == nil || !strings.Contains(err.Error(), "read-only") || fake.Writes() != 0 || len(f.proposals(t)) != 1 {
		t.Fatal(err)
	}
	if got := f.do(t, "calendar_list", `{"from":"2027-06-07","to":"2027-06-20"}`); !strings.Contains(got, "[g:dentist, google, read-only]") {
		t.Fatal(got)
	}
	for _, tool := range f.toolset() {
		if strings.Contains(string(tool), `"google"`) {
			t.Fatal(string(tool))
		}
	}
	if got := f.calendarRights(); strings.Contains(got, "can be written to") || !strings.Contains(got, `only read, in their words:`+"\n"+`- 'google': "appointments"`) || strings.Contains(got, "cannot see") {
		t.Fatal(got)
	}
}
