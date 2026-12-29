package assistant

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/store"
)

func (f *fixture) event(t *testing.T, id, title, start, end string) {
	t.Helper()
	e, err := checkEvent(store.Event{ID: id, UID: id, Calendar: "own", Title: title, Start: start, End: end}, time.Local)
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
	if _, err := f.changeEvent(&turn{}, input{ID: "e1", Start: "2027-06-07 16:00"}); err != nil {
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
	f.Calendars = calendar.NewFeeds(srv.URL + "/a," + srv.URL + "/b")
	if err := f.Calendars.Refresh(context.Background(), f.now); err != nil {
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
