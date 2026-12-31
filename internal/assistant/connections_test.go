package assistant

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/mail/mailtest"
	"tuesdaisy/internal/secrets"
	"tuesdaisy/internal/store"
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

// Of an account that is gone nothing is kept, and nothing waits for a tap.
func TestReplaceForgetsMail(t *testing.T) {
	f := setup(t)
	_, box := mailtest.New(t, "personal")
	_, other := mailtest.New(t, "work")
	box.New, other.New = true, true
	f.Connect(Connections{Mail: []*mail.Account{box, other}})
	if err := f.watchMail(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"personal", "work"} {
		data, err := json.Marshal(store.Change{Mail: &store.MailChange{Account: name, Op: mail.Star}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Store.PutProposal(store.Proposal{ID: name, Created: f.now, Expires: f.now.Add(time.Hour), Change: string(data), Status: store.Pending}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"family", "own-one"} {
		data, err := json.Marshal(store.Change{Remote: &store.Remote{Calendar: name, Op: "add"}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Store.PutProposal(store.Proposal{ID: name, Created: f.now, Expires: f.now.Add(time.Hour), Change: string(data), Status: store.Pending}); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Replace(Connections{Mail: []*mail.Account{other}}, Gone{Mail: []string{"personal"}, Calendars: []string{"family"}}); err != nil {
		t.Fatal(err)
	}
	all, err := f.Store.Proposals()
	if err != nil || len(all) != 4 || all[0].Status != store.Outdated || all[1].Status != store.Pending || all[2].Status != store.Outdated || all[3].Status != store.Pending {
		t.Fatal(all, err)
	}
	// A look that was under way must not bring it back.
	if there, err := f.saveWatch(box, mailWatch{Tries: 1}); there || err != nil {
		t.Fatal(there, err)
	}
	if w, err := f.loadWatch("personal"); err != nil || len(w.Marks) != 0 || w.Tries != 0 {
		t.Fatal(w, err)
	}
	if w, err := f.loadWatch("work"); err != nil || len(w.Marks) == 0 {
		t.Fatal(w, err)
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
