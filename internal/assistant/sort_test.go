package assistant

import (
	"errors"
	"strings"
	"testing"

	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/store"
)

func held(t *testing.T, f *fixture, folder string) int {
	t.Helper()
	box := *f.Connected().Mail[0]
	box.Folders = []string{folder}
	got, _, err := box.List(t.Context(), mail.Query{})
	if err != nil {
		t.Fatal(err)
	}
	return len(got)
}

func TestSortingMail(t *testing.T) {
	f, id := withMail(t)
	box := f.Connected().Mail[0]
	box.Gmail = true
	label := `{"mails":["` + id + `"],"action":"label","to":"Receipts"}`
	offered := func() bool {
		for _, tool := range f.toolset() {
			if strings.Contains(string(tool), `"mail_sort"`) {
				return true
			}
		}
		return false
	}
	if got := f.do(t, "mail_sort", label); !strings.Contains(got, "can only be read") || offered() {
		t.Fatal(got)
	}
	box.Sorts = true
	if !offered() || !strings.Contains(f.mailRights(), "You can sort (tag or label, move or file, archive, star or flag, mark as read or unread) the mail in 'personal'") {
		t.Fatal(f.mailRights())
	}
	if got := f.do(t, "mail_labels", `{"account":"personal"}`); got != "- Archive\n- INBOX\n- Private\n- Receipts\n" {
		t.Fatal(got)
	}
	if got := f.do(t, "mail_sort", label); !strings.Contains(got, "not done yet") || held(t, f, "Receipts") != 0 {
		t.Fatal(got)
	}
	p := f.proposals(t)[0]
	if p.Text != "Add a label: 'Receipts' to 1 mail (your mail 'personal')\n- Mon 2027-06-07 11:00, Lena (lena@x.test): Dinner (now)" {
		t.Fatalf("%q", p.Text)
	}
	// What a sender wrote does not come back when the web is open again.
	lines, err := f.proposalLines(f.now)
	if err != nil || !strings.Contains(lines, "'Receipts' to 1 mail") || strings.Contains(lines, "Dinner") {
		t.Fatal(lines, err)
	}
	if err := f.Decide(p.ID, true); err != nil || held(t, f, "Receipts") != 1 || held(t, f, "INBOX") != 1 {
		t.Fatal(err)
	}
	if got := f.do(t, "mail_sort", `{"mails":["`+id+`"],"action":"move","to":"Trash"}`); !strings.HasPrefix(got, "error: ") {
		t.Fatal(got)
	}
}

func TestLabelsWithoutATap(t *testing.T) {
	f, id := withMail(t)
	box := f.Connected().Mail[0]
	box.Gmail, box.Sorts, box.FreeLabels = true, true, true
	// After reading mail, only a label that exists goes at once.
	f.chat.then(call("mail_list", args(`{"account":"personal"}`)),
		call("mail_sort", args(`{"mails":[%q],"action":"label","to":"receipts"}`, id)),
		call("mail_sort", args(`{"mails":[%q],"action":"label","to":"Family"}`, id)),
		call("mail_sort", args(`{"mails":[%q],"action":"star"}`, id)),
		call("mail_sort", args(`{"mails":[%q],"action":"move","to":"Receipts"}`, id)), say("ok"))
	f.send(t, "sort my mail")
	got := f.results()
	got = got[len(got)-4:]
	if got[0] != "done in the mail account 'personal'" || held(t, f, "Receipts") != 1 {
		t.Fatal(got[0])
	}
	for _, one := range got[1:] {
		if !strings.Contains(one, "not done yet") {
			t.Error(one)
		}
	}
	p := f.proposals(t)
	if len(p) != 4 || p[3].Status != store.Direct || !strings.HasPrefix(p[2].Text, "Add a label: 'Family' (new) to 1 mail") {
		t.Fatalf("%+v", p)
	}
	if err := f.Decide(p[2].ID, true); err != nil || held(t, f, "Family") != 1 {
		t.Fatal(err)
	}
	if err := f.Decide(p[0].ID, true); err != nil || held(t, f, "INBOX") != 0 || held(t, f, "Receipts") != 2 {
		t.Fatal(err)
	}
	// It is no longer where it was.
	if err := f.Decide(p[1].ID, true); !errors.Is(err, ErrOutdated) || f.proposals(t)[1].Status != store.Outdated {
		t.Fatal(err)
	}
	// Alone, she sorts only where she may look.
	alone := &turn{unattended: true, readWeb: true}
	if _, err := f.sortMail(t.Context(), alone, input{Mails: []string{id}, Action: "label", To: "Receipts"}); err == nil || !strings.Contains(err.Error(), "only when they ask") {
		t.Fatal(err)
	}
}
