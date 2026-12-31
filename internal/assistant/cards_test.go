package assistant

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/archive"
	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/store"
)

// event puts an event in the shared calendar.
func (f *fixture) event(t *testing.T, id, title, start, end string) {
	t.Helper()
	f.eventIn(t, "shared", id, title, start, end)
}

func (f *fixture) eventIn(t *testing.T, name, id, title, start, end string) {
	t.Helper()
	e, err := checkEvent(store.Event{ID: id, UID: id, Calendar: name, Title: title, Start: start, End: end}, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Store.PutEvent(e); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) timer(t *testing.T, id, text string, at time.Time) {
	t.Helper()
	if _, err := f.Store.PutTrigger(store.Trigger{ID: id, Kind: "remind", Text: text, At: at, Created: f.now, Status: store.Pending}); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) titles(t *testing.T) string {
	t.Helper()
	cards, err := f.Cards()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range cards {
		out = append(out, c.Title)
	}
	return strings.Join(out, ",")
}

func TestCardsComeAndGo(t *testing.T) {
	f := setup(t) // 2027-06-07 12:00
	f.event(t, "e1", "over", "2027-06-07 10:00", "2027-06-07 12:00")
	f.event(t, "e2", "running", "2027-06-07 11:30", "2027-06-07 12:30")
	f.event(t, "e3", "open", "2027-06-07 11:15", "")
	f.event(t, "e4", "holiday", "2027-06-01", "2027-06-07")
	f.event(t, "e5", "morning", "2027-06-08 11:59", "")
	f.event(t, "e6", "later", "2027-06-08 12:00", "")
	f.timer(t, "t1", "laundry", f.now.Add(25*time.Minute))
	f.timer(t, "t2", "next week", f.now.Add(7*24*time.Hour))
	for _, step := range []struct {
		pass time.Duration
		want string
	}{
		{0, "open,running,laundry,morning,holiday"},
		{15 * time.Minute, "running,laundry,morning,later,holiday"},
		{15 * time.Minute, "morning,later,holiday"},
		{11*time.Hour + 30*time.Minute, "morning,later"},
	} {
		f.now = f.now.Add(step.pass)
		if got := f.titles(t); got != step.want {
			t.Errorf("%s: got %s, want %s", f.now.Format(stamp), got, step.want)
		}
	}
}

func TestOwnPlanningIsNoCard(t *testing.T) {
	f := setup(t)
	f.event(t, "e1", "concert", "2027-06-07 20:00", "")
	f.eventIn(t, "own", "e2", "look up trains", "2027-06-07 15:00", "")
	if got := f.titles(t); got != "concert" {
		t.Fatal(got)
	}
	// The assistant can still choose to show it.
	f.show(t, `{"title":"look up trains","event_start":"2027-06-07 15:00","until":"2027-06-07 18:00"}`)
	if got := f.titles(t); got != "look up trains,concert" {
		t.Fatal(got)
	}
}

func TestCardsAreFew(t *testing.T) {
	f := setup(t)
	f.event(t, "e1", "birthday", "2027-06-07", "")
	for i, title := range []string{"a", "b", "c", "d", "e", "f"} {
		f.timer(t, "t"+title, title, f.now.Add(time.Duration(i+1)*time.Minute))
	}
	if got := f.titles(t); got != "a,b,c,d,e" {
		t.Fatal(got)
	}
	if err := f.HideCard("ta"); err != nil {
		t.Fatal(err)
	}
	if got := f.titles(t); got != "b,c,d,e,f" {
		t.Fatal(got)
	}
}

func TestHiddenCardLeavesTheRest(t *testing.T) {
	f := setup(t)
	f.event(t, "e1", "dentist", "2027-06-07 15:00", "")
	f.timer(t, "t1", "laundry", f.now.Add(10*time.Minute))
	cards, err := f.Cards()
	if err != nil || len(cards) != 2 {
		t.Fatal(cards, err)
	}
	for _, c := range cards {
		if err := f.HideCard(c.ID); err != nil {
			t.Fatal(err)
		}
		if err := f.HideCard(c.ID); !errors.Is(err, ErrNoCard) {
			t.Fatal(err)
		}
	}
	if got := f.titles(t); got != "" {
		t.Fatal(got)
	}
	// Moving the appointment is news.
	if _, err := f.alter(t.Context(), &turn{}, "calendar_change", input{ID: "e1", Start: "2027-06-07 16:00"}); err != nil {
		t.Fatal(err)
	}
	if got := f.titles(t); got != "dentist" {
		t.Fatal(got)
	}
	if got := f.run(10 * time.Minute); len(got) != 1 {
		t.Fatal("a hidden timer must still fire:", got)
	}
}

func TestForgottenEventLosesItsCard(t *testing.T) {
	f := setup(t)
	f.event(t, "e1", "dentist", "2027-06-07 15:00", "")
	if _, err := f.Forget("e1"); err != nil {
		t.Fatal(err)
	}
	if got := f.titles(t); got != "" {
		t.Fatal(got)
	}
}

func TestCardsFromFeeds(t *testing.T) {
	f := setup(t)
	at := f.now.Add(2 * time.Hour).UTC().Format("20060102T150405Z")
	ics := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:x\r\nBEGIN:VEVENT\r\nUID:1\r\nDTSTAMP:" + at + "\r\nDTSTART:" + at + "\r\nSUMMARY:Lunch\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(ics)) }))
	defer srv.Close()
	f.change(func(c *Connections) { c.Calendars = calendar.NewFeeds(srv.URL + "/a," + srv.URL + "/b") })
	if err := f.Connected().Calendars.Refresh(context.Background(), f.now); err != nil {
		t.Fatal(err)
	}
	cards, err := f.Cards()
	if err != nil || len(cards) != 1 || cards[0].Title != "Lunch" {
		t.Fatal(cards, err)
	}
	if err := f.HideCard(cards[0].ID); err != nil {
		t.Fatal(err)
	}
	if got := f.titles(t); got != "" {
		t.Fatal(got)
	}
}

// show has the model put up cards in one turn and returns what it was told.
func (f *fixture) show(t *testing.T, cards ...string) []string {
	t.Helper()
	before := len(f.results())
	for _, c := range cards {
		f.chat.then(call("show_card", args("%s", c)))
	}
	f.chat.then(say("ok"))
	f.send(t, "show me")
	return f.results()[before:]
}

func TestOwnCards(t *testing.T) {
	f := setup(t) // 2027-06-07 12:00
	for i, title := range []string{"a", "b", "c", "d", "e", "f"} {
		f.timer(t, "t"+title, title, f.now.Add(time.Duration(i+10)*time.Minute))
	}
	got := f.show(t,
		`{"title":"Weather","text":"26 <b> sunny","until":"2027-06-07 18:00"}`,
		`{"title":"Train","at":"2027-06-07 12:12","until":"2027-06-07 12:15"}`,
		`{"title":"weather","text":"rain","until":"2027-06-07 19:00"}`,
		`{"title":"x","until":"2027-06-07 11:00"}`)
	got = append(got, f.show(t,
		`{"title":"x","until":"2027-06-17 11:00"}`,
		`{"title":"x","until":"2027-06-08"}`,
		`{"title":"x","until":"2027-06-07 18:00","replaces":"k0"}`,
		`{"title":"x","until":"2027-06-07 18:00","url":"https://made-up.test/?q=secret"}`)...)
	for i, r := range got {
		if strings.HasPrefix(r, "error: ") != (i > 2) {
			t.Errorf("card %d: %s", i, r)
		}
	}
	if got := f.titles(t); got != "a,b,Train,c,weather" {
		t.Fatal(got)
	}
	if got := f.show(t, `{"title":"third","until":"2027-06-07 18:00"}`, `{"title":"fourth","until":"2027-06-07 18:00"}`); !strings.Contains(got[1], "already have 3") {
		t.Fatal(got)
	}
	f.send(t, "hi")
	if l := last(f.chat.seen[len(f.chat.seen)-1]); !strings.Contains(l, "weather: rain (as of ") {
		t.Fatal(l)
	}
	f.now = f.now.Add(20 * time.Minute)
	if got := f.titles(t); strings.Contains(got, "Train") {
		t.Fatal(got)
	}
	up, err := f.ownCards(f.now)
	if err != nil {
		t.Fatal(err)
	}
	f.chat.then(call("remove_card", args(`{"id":%q}`, up[0].own)), call("remove_card", args(`{"id":"ta"}`)), say("ok"))
	f.send(t, "take the weather away")
	if got := f.titles(t); strings.Contains(got, "weather") || !strings.Contains(got, "third") {
		t.Fatal(got)
	}
}

func TestCardFromTheWebNamesItsSource(t *testing.T) {
	f := setup(t)
	withWeb(t, f)
	f.chat.then(call("web_search", args(`{"query":"weather"}`)))
	got := f.show(t,
		`{"title":"Weather","until":"2027-06-07 18:00"}`,
		`{"title":"Weather","until":"2027-06-07 18:00","url":"https://evil.test/"}`,
		`{"title":"Weather","until":"2027-06-07 18:00","url":"https://hit.test/page"}`)
	if !strings.Contains(got[1], "give the address") || !strings.Contains(got[2], "give the address") {
		t.Fatal(got)
	}
	cards, err := f.Cards()
	if err != nil || len(cards) != 1 || cards[0].URL != "https://hit.test/page" {
		t.Fatal(cards, err)
	}
}

func TestCardForAnEventFurtherOff(t *testing.T) {
	f := setup(t)
	f.event(t, "e1", "dentist", "2027-06-20 15:00", "")
	f.event(t, "e2", "lunch", "2027-06-20 15:00", "")
	card := `{"title":%q,"event_start":"2027-06-20 15:00","until":"2027-06-07 18:00"}`
	if got := f.show(t, fmt.Sprintf(card, "neither")); !strings.Contains(got[0], "2 events") {
		t.Fatal(got)
	}
	f.show(t, fmt.Sprintf(card, "Dentist"), fmt.Sprintf(card, "dentist"))
	cards, err := f.Cards()
	if err != nil || len(cards) != 1 || cards[0].Kind != "event" || cards[0].Title != "dentist" {
		t.Fatal(cards, err)
	}
	// Hidden, and shown again when asked for again.
	if err := f.HideCard(cards[0].ID); err != nil {
		t.Fatal(err)
	}
	if got := f.titles(t); got != "" {
		t.Fatal(got)
	}
	f.show(t, fmt.Sprintf(card, "dentist"))
	// It follows the event.
	if _, err := f.alter(t.Context(), &turn{}, "calendar_change", input{ID: "e1", Title: "dental surgeon", Start: "2027-06-21 09:00"}); err != nil {
		t.Fatal(err)
	}
	if got := f.titles(t); got != "dental surgeon" {
		t.Fatal(got)
	}
	if _, err := f.Forget("e1"); err != nil {
		t.Fatal(err)
	}
	if left, err := f.Store.Cards(); err != nil || len(left) != 0 {
		t.Fatal(left, err)
	}
}

func TestCardForAFeedEvent(t *testing.T) {
	f := setup(t)
	at := time.Date(2027, 6, 20, 15, 0, 0, 0, time.Local)
	title := "Lunch"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		start := at.UTC().Format("20060102T150405Z")
		_, _ = w.Write([]byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:x\r\nBEGIN:VEVENT\r\nUID:1\r\nDTSTAMP:" + start + "\r\nDTSTART:" + start + "\r\nSUMMARY:" + title + "\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"))
	}))
	defer srv.Close()
	f.change(func(c *Connections) { c.Calendars = calendar.NewFeeds(srv.URL) })
	if err := f.Connected().Calendars.Refresh(context.Background(), f.now); err != nil {
		t.Fatal(err)
	}
	f.show(t, `{"title":"Lunch","event_start":"2027-06-20 15:00","until":"2027-06-07 18:00"}`)
	if got := f.titles(t); got != "Lunch" {
		t.Fatal(got)
	}
	if stored, _ := f.Store.Cards(); stored[0].Title != "" {
		t.Fatal("copied text from the feed", stored)
	}
	title = "Something else"
	f.now = f.now.Add(time.Hour)
	if err := f.Connected().Calendars.Refresh(context.Background(), f.now); err != nil {
		t.Fatal(err)
	}
	if got := f.titles(t); got != "" {
		t.Fatal(got)
	}
}

func TestForgettingTakesCardsAlong(t *testing.T) {
	f := setup(t)
	f.chat.then(call("show_card", args(`{"title":"zebra","until":"2027-06-08 11:00"}`)), say("ok"))
	out := f.send(t, "keep an eye on it")
	want, err := f.Store.Cards()
	if err != nil || len(want) != 1 {
		t.Fatal(want, err)
	}
	if _, err := f.Archive.Backup(f.now); err != nil {
		t.Fatal(err)
	}
	g := setup(t)
	if _, err := g.Archive.Restore(backupOf(t, f)); err != nil {
		t.Fatal(err)
	}
	if got, _ := g.Store.Cards(); len(got) != 1 || got[0] != want[0] {
		t.Fatal("not restored:", got)
	}
	if _, err := f.Forget(out.User.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.Store.Cards(); len(got) != 0 {
		t.Fatal("left behind:", got)
	}
	h := setup(t)
	h.Archive = &archive.Archive{Store: h.Store, Dir: h.Archive.Dir, Journal: f.Archive.Journal}
	if snap, err := h.Archive.Restore(backupOf(t, f)); err != nil || len(snap.Cards) != 0 {
		t.Fatal(snap.Cards, err)
	}
	// A card put up by a check goes with what the check sent.
	g.chat.then(call("schedule", args(`{"kind":"check","text":"look","in_minutes":5}`)), say("ok"))
	g.send(t, "look later")
	g.chat.then(call("show_card", args(`{"title":"result","until":"2027-06-08 11:00"}`)), say("done"))
	g.run(5 * time.Minute)
	if got := g.titles(t); got != "zebra,result" {
		t.Fatal(got)
	}
	if _, err := g.Forget(g.timers(t)[0].Result); err != nil {
		t.Fatal(err)
	}
	if got := g.titles(t); got != "zebra" {
		t.Fatal(got)
	}
}
