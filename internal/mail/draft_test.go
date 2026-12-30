package mail_test

import (
	"slices"
	"strings"
	"testing"

	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/mail/mailtest"
	"tuesdaisy/internal/store"
)

func TestDraft(t *testing.T) {
	f, a := mailtest.New(t, "me")
	f.Put("INBOX", now, "From: Lena <lena@x.test>\nReply-To: Team <team@x.test>\nMessage-ID: <two@x.test>\nIn-Reply-To: <one@x.test>\nSubject: Dinner\n\nWhen?\n")
	list, _, err := a.List(t.Context(), mail.Query{})
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	d, err := a.Answer(t.Context(), list[0].ID)
	if err != nil || d.Subject != "Re: Dinner" || !slices.Equal(d.To, []store.Person{{Name: "Team", Address: "team@x.test"}}) || !slices.Equal(d.Refers, []string{"one@x.test", "two@x.test"}) {
		t.Fatal(d, err)
	}
	d.Subject, d.Text = "Re: Dîner", "At eight, in the café.\n\nMe"
	if d.Cc, err = mail.People(`"Tom, T." <tom@x.test>, ann@x.test`); err != nil || len(d.Cc) != 2 {
		t.Fatal(d.Cc, err)
	}
	if err := a.Save(t.Context(), store.MailChange{Op: mail.Draft, Draft: &d}); err != nil {
		t.Fatal(err)
	}
	a.Folders = []string{"Drafts"}
	list, _, err = a.List(t.Context(), mail.Query{})
	if err != nil || len(list) != 1 || list[0].Unread {
		t.Fatal(list, err)
	}
	got, err := a.Read(t.Context(), list[0].ID)
	if err != nil || strings.ReplaceAll(got.Text, "\r\n", "\n") != d.Text || got.Subject != d.Subject || got.From != "<me@mail.test>" || got.To != "Team <team@x.test>, Tom, T. <tom@x.test>, <ann@x.test>" {
		t.Fatalf("%+v %v", got, err)
	}
	// What the draft answers.
	next, err := a.Answer(t.Context(), list[0].ID)
	if err != nil || next.Subject != d.Subject || len(next.Refers) != 2 || next.Refers[0] != "two@x.test" {
		t.Fatal(next, err)
	}
	// A sender cannot slip in a header.
	f.Put("INBOX", now, "From: Eve <eve@x.test>\nReply-To: \"a\\\"b c\"@x.test, eve@x.test\nSubject: =?utf-8?q?Hi=0D=0ABcc:_all@x.test?=\n\nx\n")
	a.Folders = []string{"INBOX"}
	if list, _, err = a.List(t.Context(), mail.Query{From: "eve"}); err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	if d, err = a.Answer(t.Context(), list[0].ID); err != nil {
		t.Fatal(err)
	}
	d.Text = "x"
	if err := a.Save(t.Context(), store.MailChange{Op: mail.Draft, Draft: &d}); err != nil {
		t.Fatal(err)
	}
	a.Folders = []string{"Drafts"}
	if list, _, err = a.List(t.Context(), mail.Query{Text: "Hi"}); err != nil || len(list) != 1 || strings.Contains(list[0].To, "all@") {
		t.Fatal(list, err)
	}
	if _, err := mail.People("Lena"); err == nil {
		t.Fatal("a name is no address")
	}
}
