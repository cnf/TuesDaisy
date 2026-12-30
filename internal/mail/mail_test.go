package mail_test

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"

	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/mail/mailtest"
)

var now = time.Date(2027, 6, 7, 12, 0, 0, 0, time.UTC)

const plain = "From: Lena <lena@x.test>\nTo: me@mail.test\nSubject: =?iso-8859-1?q?Caf=E9?=\nContent-Type: text/plain; charset=iso-8859-1\nContent-Transfer-Encoding: quoted-printable\n\nSee you at the caf=E9.\n"

func TestList(t *testing.T) {
	f, a := mailtest.New(t, "me")
	var told []string
	a.Count = func(problem string) { told = append(told, problem) }
	f.Put("INBOX", now.AddDate(0, 0, -30), "From: old@x.test\nSubject: Old\n\nx\n", imap.FlagSeen)
	f.Put("INBOX", now.Add(-time.Hour), plain)
	f.Put("Receipts", now, "From: shop@x.test\nSubject: Receipt\n\nTotal 5\n", imap.FlagSeen)
	f.Put("Private", now, "From: x@x.test\nSubject: Secret\n\nx\n")
	list := func(q mail.Query) string {
		t.Helper()
		got, more, err := a.List(t.Context(), q)
		if err != nil || more != 0 {
			t.Fatal(got, more, err)
		}
		var subjects []string
		for _, m := range got {
			subjects = append(subjects, m.Subject)
		}
		return strings.Join(subjects, ",")
	}
	for want, q := range map[string]mail.Query{
		"Receipt,Caf\u00e9,Old": {},
		"Receipt,Caf\u00e9":     {Since: now.AddDate(0, 0, -7)},
		"Caf\u00e9":             {Unread: true},
		"Receipt":               {Folder: "Receipts"},
		"Old":                   {From: "old@"},
	} {
		if got := list(q); got != want {
			t.Errorf("%+v: %s", q, got)
		}
	}
	if got := list(mail.Query{Text: "total"}); got != "Receipt" {
		t.Error(got)
	}
	if _, _, err := a.List(t.Context(), mail.Query{Folder: "Private"}); !errors.Is(err, mail.ErrFolder) {
		t.Fatal(err)
	}
	for range mail.MaxList {
		f.Put("INBOX", now.Add(time.Hour), "From: bulk@x.test\nSubject: Bulk\n\nx\n")
	}
	if got, more, err := a.List(t.Context(), mail.Query{}); err != nil || len(got) != mail.MaxList || more != 3 || got[0].Subject != "Bulk" {
		t.Fatal(len(got), more, err)
	}
	if strings.Join(told, "") != "" || len(told) == 0 {
		t.Fatal(told)
	}
}

func TestRead(t *testing.T) {
	f, a := mailtest.New(t, "me")
	html := "<style>x</style><p>Hi <b>there</b></p><p style=\"display:none\">hidden</p><p><a href=\"https://t.test/very?long=1\">Open</a></p><img src=\"https://t.test/pixel\">"
	f.Put("INBOX", now, plain)
	f.Put("INBOX", now.Add(time.Minute), "From: a@x.test\nSubject: Both\nContent-Type: multipart/mixed; boundary=o\n\n--o\nContent-Type: multipart/alternative; boundary=i\n\n--i\nContent-Type: text/plain\n\nplain one\n--i\nContent-Type: text/html\n\n<p>rich one\n--i--\n"+
		"--o\nContent-Type: application/pdf; name=a.pdf\nContent-Disposition: attachment; filename=a.pdf\n\nPDF\n--o\nContent-Type: text/plain\nContent-Disposition: attachment; filename=notes.txt\n\nattached text\n--o--\n")
	f.Put("INBOX", now.Add(2*time.Minute), "From: a@x.test\nSubject: Rich\nContent-Type: text/html; charset=utf-8\nContent-Transfer-Encoding: base64\n\n"+base64.StdEncoding.EncodeToString([]byte(html))+"\n")
	f.Put("INBOX", now.Add(3*time.Minute), "From: a@x.test\nSubject: Long\n\n"+strings.Repeat("0123456789abcde\n", 20000))
	f.Put("INBOX", now.Add(4*time.Minute), "From: a@x.test\nSubject: Odd\nContent-Type: text/plain; charset=nonsense\n\nstill here\n")
	list, _, err := a.List(t.Context(), mail.Query{Unread: true})
	if err != nil || len(list) != 5 {
		t.Fatal(list, err)
	}
	got := map[string]mail.Message{}
	for _, m := range list {
		if got[m.Subject], err = a.Read(t.Context(), m.ID); err != nil {
			t.Fatal(m.Subject, err)
		}
	}
	for subject, want := range map[string]string{"Caf\u00e9": "See you at the caf\u00e9.", "Both": "plain one", "Rich": "Hi there\n\nOpen (t.test)", "Odd": "still here"} {
		if m := got[subject]; m.Text != want || m.Cut {
			t.Errorf("%s: %q", subject, m.Text)
		}
	}
	if m := got["Both"]; strings.Join(m.Attachments, ",") != "a.pdf,notes.txt" {
		t.Error(m.Attachments)
	}
	if m := got["Long"]; !m.Cut || len(m.Text) < 200000 || len(m.Text) > 256<<10 {
		t.Error(m.Cut, len(m.Text))
	}
	if m := got["Caf\u00e9"]; m.From != "Lena <lena@x.test>" || m.To != "<me@mail.test>" || !m.At.Equal(now) {
		t.Errorf("%+v", m)
	}
	// All of it is still unread.
	if again, _, err := a.List(t.Context(), mail.Query{Unread: true}); err != nil || len(again) != 5 {
		t.Fatal(len(again), err)
	}
	for id, want := range map[string]string{"me:0:1:999": "no longer", "me:0:999:1": "no longer", "me:7:1:1": "no longer", "you:0:1:1": "not the id", "me:0:1": "not the id", "me:x:1:1": "not the id"} {
		if _, err := a.Read(t.Context(), id); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", id, err)
		}
	}
}

func TestProblems(t *testing.T) {
	_, a := mailtest.New(t, "me")
	told := ""
	a.Count = func(problem string) { told = problem }
	check := func(want string) {
		t.Helper()
		_, _, err := a.List(t.Context(), mail.Query{})
		if err == nil || !strings.Contains(told, want) || strings.Contains(err.Error(), "me@mail") || strings.Contains(err.Error(), "wrong") {
			t.Fatal(told, err)
		}
	}
	a.Folders = []string{"Nope"}
	check("no such folder")
	if _, _, err := a.List(t.Context(), mail.Query{}); !strings.Contains(err.Error(), "Receipts") {
		t.Fatal(err)
	}
	a.Password = "wrong"
	check("refused")
	a.TLS = nil // an unknown certificate
	check("reached")
	ctx, stop := context.WithCancel(t.Context())
	stop()
	told = "untouched"
	if _, _, err := a.List(ctx, mail.Query{}); err == nil || told != "untouched" {
		t.Fatal(told, err)
	}
}
