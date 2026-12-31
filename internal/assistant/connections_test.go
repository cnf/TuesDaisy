package assistant

import (
	"strings"
	"sync"
	"testing"
	"time"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/mail/mailtest"
	"tuesdaisy/internal/secrets"
)

// What is connected while she runs works at once, and is gone at once.
func TestConnectWhileRunning(t *testing.T) {
	f := setup(t)
	offered := func() bool {
		for _, tool := range f.toolset() {
			if strings.Contains(string(tool), `"mail_list"`) {
				return true
			}
		}
		return false
	}
	if offered() || f.mailRights() != "" || !strings.Contains(f.calendarRights(), "cannot see") {
		t.Fatal("something is connected")
	}
	if err := f.watchMail(t.Context()); err != nil {
		t.Fatal(err)
	}
	fake, box := mailtest.New(t, "personal")
	box.New = true
	fake.Put("INBOX", f.now, "From: Lena <lena@x.test>\nSubject: Hello\n\nBody\n")
	f.Connect(Connections{Mail: []*mail.Account{box}, Calendars: calendar.NewFeeds("https://x.test/a")})
	if !offered() || !strings.Contains(f.mailRights(), "'personal'") || strings.Contains(f.calendarRights(), "cannot see") {
		t.Fatal(f.mailRights(), f.calendarRights())
	}
	if got := f.do(t, "mail_list", `{"account":"personal"}`); !strings.Contains(got, "Hello") {
		t.Fatal(got)
	}
	if err := f.watchMail(t.Context()); err != nil {
		t.Fatal(err)
	}
	if w, err := f.loadWatch("personal"); err != nil || len(w.Marks) == 0 {
		t.Fatal("new mail is not watched:", w, err)
	}
	f.Connect(Connections{})
	if got := f.do(t, "mail_list", `{"account":"personal"}`); offered() || !strings.Contains(got, "no mail account") {
		t.Fatal(got)
	}
}

// This is for the race detector.
func TestConnectDuringUse(t *testing.T) {
	f := setup(t)
	f.Secrets = secrets.New("the first secret")
	var all sync.WaitGroup
	for _, use := range []func(){
		func() { f.Connect(Connections{Calendars: calendar.NewFeeds("a=https://x.test/a")}) },
		func() { f.Connect(Connections{Mail: []*mail.Account{{Name: "me", Sorts: true}}}) },
		func() { f.Secrets.Add("another secret " + time.Now().String()) },
		func() { f.Secrets.Censor("the first secret") },
		func() { f.toolset() },
		func() { _ = f.mailRights() + f.calendarRights() },
		func() {
			if _, err := f.calendarEvents(f.now, f.now.Add(time.Hour)); err != nil {
				t.Error(err)
			}
		},
	} {
		all.Go(func() {
			for range 20 {
				use()
			}
		})
	}
	all.Wait()
}
