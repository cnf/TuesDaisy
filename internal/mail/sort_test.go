package mail_test

import (
	"errors"
	"strings"
	"testing"

	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/mail/mailtest"
)

func subjects(t *testing.T, a *mail.Account, folder string, unread bool) string {
	t.Helper()
	all := *a
	all.Folders = []string{folder}
	got, _, err := all.List(t.Context(), mail.Query{Unread: unread})
	if err != nil {
		t.Fatal(folder, err)
	}
	var out []string
	for _, m := range got {
		out = append(out, m.Subject)
	}
	return strings.Join(out, ",")
}

func TestSort(t *testing.T) {
	f, a := mailtest.New(t, "me")
	for _, subject := range []string{"A", "B", "C"} {
		f.Put("INBOX", now, "From: x@x.test\nSubject: "+subject+"\n\nx\n")
	}
	ids := map[string]string{}
	list, _, err := a.List(t.Context(), mail.Query{})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range list {
		ids[m.Subject] = m.ID
	}
	do := func(op, to string, which ...string) error {
		t.Helper()
		var chosen []string
		for _, one := range which {
			chosen = append(chosen, ids[one])
		}
		plan, found, err := a.Plan(t.Context(), op, chosen, to)
		if err != nil {
			t.Fatal(op, err)
		}
		if len(found) != len(which) {
			t.Fatal(found)
		}
		return a.Carry(t.Context(), plan)
	}
	if _, _, err := a.Plan(t.Context(), mail.Label, []string{ids["A"]}, "Receipts"); err == nil {
		t.Fatal("a label where there are none")
	}
	a.Gmail = true
	if err := do(mail.Label, "Receipts", "A", "B"); err != nil {
		t.Fatal(err)
	}
	if err := do(mail.Label, "Trips/2027", "C"); err != nil {
		t.Fatal(err)
	}
	if in, there, made := subjects(t, a, "INBOX", true), subjects(t, a, "Receipts", false), subjects(t, a, "Trips/2027", false); in != "A,B,C" || there != "A,B" || made != "C" {
		t.Fatal(in, there, made)
	}
	a.Gmail = false
	if err := errors.Join(do(mail.MarkRead, "", "A"), do(mail.Star, "", "A"), do(mail.Move, "receipts", "A"), do(mail.Archive, "", "B")); err != nil {
		t.Fatal(err)
	}
	// The copies made as labels are still unread; the one moved is not.
	if in, there, all, old := subjects(t, a, "INBOX", true), subjects(t, a, "Receipts", true), subjects(t, a, "Receipts", false), subjects(t, a, "Archive", false); in != "C" || there != "A,B" || all != "A,B,A" || old != "B" {
		t.Fatal(in, there, all, old)
	}
	plan, _, err := a.Plan(t.Context(), mail.Move, []string{ids["C"]}, "Receipts")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Carry(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
	if err := a.Carry(t.Context(), plan); !errors.Is(err, mail.ErrGone) {
		t.Fatal(err)
	}
	if _, _, err := a.Plan(t.Context(), mail.Star, []string{ids["C"]}, ""); !errors.Is(err, mail.ErrGone) {
		t.Fatal(err)
	}
	a.Folders = []string{"Receipts"}
	if err := a.Carry(t.Context(), plan); !errors.Is(err, mail.ErrFolder) {
		t.Fatal(err)
	}
	labels, err := a.Labels(t.Context())
	if err != nil || strings.Join(labels, ",") != "Archive,INBOX,Private,Receipts,Trips/2027" {
		t.Fatal(labels, err)
	}
}
