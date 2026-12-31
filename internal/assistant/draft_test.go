package assistant

import (
	"strings"
	"testing"

	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/mail/mailtest"
)

func TestDraftingMail(t *testing.T) {
	f, id := withMail(t)
	box := f.Connected().Mail[0]
	reply := `{"reply_to":"` + id + `","text":"At eight.\n\nMe"}`
	if got := f.do(t, "mail_draft", reply); !strings.Contains(got, "can only be read") || strings.Contains(f.mailRights(), "mail_draft") {
		t.Fatal(got)
	}
	// Even where labels are free, a draft waits.
	box.Sorts, box.FreeLabels = true, true
	if !strings.Contains(f.mailRights(), "mail_draft") {
		t.Fatal(f.mailRights())
	}
	if got := f.do(t, "mail_draft", reply); !strings.Contains(got, "not done yet") || held(t, f, "Drafts") != 0 {
		t.Fatal(got)
	}
	p := f.proposals(t)[0]
	if p.Text != "Save a draft: your mail 'personal'\nTo: Lena (lena@x.test)\nSubject: Re: Dinner <now>\n\nAt eight.\n\nMe" {
		t.Fatalf("%q", p.Text)
	}
	lines, err := f.proposalLines(f.now)
	if err != nil || !strings.Contains(lines, "Save a draft") || strings.Contains(lines, "Dinner") {
		t.Fatal(lines, err)
	}
	if err := f.Decide(p.ID, true); err != nil || held(t, f, "Drafts") != 1 {
		t.Fatal(err)
	}
	if err := f.Decide(p.ID, true); err == nil || held(t, f, "Drafts") != 1 {
		t.Fatal("saved twice")
	}
	if got := f.do(t, "mail_draft", `{"account":"personal","subject":"Boiler","text":"It leaks."}`); !strings.Contains(got, "not done yet") || !strings.Contains(f.proposals(t)[0].Text, "To: nobody yet\nSubject: Boiler") {
		t.Fatal(got)
	}
	for _, bad := range []string{`{"account":"personal","text":" "}`, `{"account":"personal","text":"x","to":"Lena"}`, `{"account":"other","text":"x"}`, `{"text":"x"}`} {
		if got := f.do(t, "mail_draft", bad); !strings.HasPrefix(got, "error: ") {
			t.Error(bad, got)
		}
	}
	alone := &turn{unattended: true, readWeb: true}
	if _, err := f.draftMail(t.Context(), alone, input{Account: mail.AccountOf(id), Text: "x"}); err == nil || !strings.Contains(err.Error(), "only when they ask") {
		t.Fatal(err)
	}
}

func TestDraftWithFiles(t *testing.T) {
	f := setup(t)
	fake, box := mailtest.New(t, "personal")
	box.Sorts = true
	f.change(func(c *Connections) { c.Mail = []*mail.Account{box} })
	fake.Put("INBOX", f.now, "From: Lena <lena@x.test>\nSubject: Bill\nContent-Type: application/pdf; name=bill.pdf\nContent-Transfer-Encoding: base64\n\nUERG\n")
	list, _, err := box.List(t.Context(), mail.Query{})
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	file := mail.FileID(list[0].ID, 0)
	if got := f.do(t, "mail_read", `{"id":"`+list[0].ID+`"}`); !strings.Contains(got, "Attachment, not opened: ["+file+"] bill.pdf\n") {
		t.Fatal(got)
	}
	if got := f.do(t, "mail_draft", `{"account":"personal","to":"tom@x.test","subject":"The bill","text":"Here it is.","files":["`+file+`"]}`); !strings.Contains(got, "not done yet") {
		t.Fatal(got)
	}
	p := f.proposals(t)[0]
	if p.Text != "Save a draft: your mail 'personal'\nTo: (tom@x.test)\nSubject: The bill\nFile: bill.pdf (1 kB), from the mail of Lena (lena@x.test): Bill\n\nHere it is." {
		t.Fatalf("%q", p.Text)
	}
	if err := f.Decide(p.ID, true); err != nil || !strings.Contains(fake.Raw("Drafts"), "UERG") {
		t.Fatal(err)
	}
}
