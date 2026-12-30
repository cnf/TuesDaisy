package assistant

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/store"
)

const (
	maxDraft   = 10000 // characters
	maxSubject = 200
	maxPeople  = 20
)

var mailDraft = tool("mail_draft", "Write a draft of a mail or of a reply, for the user to send from their own mail program. It cannot be changed afterwards, only written anew. A reply goes to who sent the mail unless you give to.",
	`"text":{"type":"string","description":"the whole mail as plain text, without the mail it answers"},`+
		`"reply_to":{"type":"string","description":"for a reply: the id of the mail, from mail_list"},`+
		`"account":{"type":"string","description":"for a new mail: the account to write from"},`+
		`"to":{"type":"string","description":"addresses, with commas; leave it out if you do not know them, never guess"},"cc":{"type":"string"},`+
		`"subject":{"type":"string","description":"a reply has one already"}`, `"text"`)

// draftMail proposes a draft. It always waits for a tap, as the text may come
// from what someone else wrote.
func (a *Assistant) draftMail(ctx context.Context, t *turn, in input) (string, error) {
	name := in.Account
	if in.ReplyTo != "" {
		name = mail.AccountOf(in.ReplyTo)
	}
	box, err := a.mailbox(t, name)
	if err != nil {
		return "", err
	}
	if !box.Sorts {
		return "", fmt.Errorf("the mail in '%s' can only be read; the user can change that with access in the configuration file", box.Name)
	}
	if t.sorts++; t.sorts > maxSorts {
		return "", fmt.Errorf("at most %d changes per message", maxSorts)
	}
	var draft store.MailDraft
	if in.ReplyTo != "" {
		if draft, err = box.Answer(ctx, in.ReplyTo); err != nil {
			return "", err
		}
	}
	if err := fillDraft(&draft, in); err != nil {
		return "", err
	}
	return a.propose(t, alteration{change: store.Change{Mail: &store.MailChange{Account: box.Name, Op: mail.Draft, Draft: &draft}}, text: draftText(box.Name, draft)})
}

// fillDraft adds what the model wrote.
func fillDraft(d *store.MailDraft, in input) error {
	to, err := mail.People(in.To)
	if err != nil {
		return err
	}
	if len(to) > 0 {
		d.To = to
	}
	if d.Cc, err = mail.People(in.Cc); err != nil {
		return err
	}
	if subject := strings.Join(strings.Fields(in.Subject), " "); subject != "" {
		d.Subject = subject
	}
	d.Text = strings.TrimSpace(strings.ReplaceAll(in.Text, "\r\n", "\n"))
	switch {
	case d.Text == "" || len([]rune(d.Text)) > maxDraft:
		return fmt.Errorf("text must have 1 to %d characters", maxDraft)
	case len(d.To)+len(d.Cc) > maxPeople:
		return fmt.Errorf("at most %d people", maxPeople)
	case len([]rune(d.Subject)) > maxSubject && in.Subject != "":
		return errors.New("the subject is too long")
	}
	return nil
}

// draftText shows the user all of a draft. As in sortText, its first line holds
// nothing that others wrote.
func draftText(account string, d store.MailDraft) string {
	var b strings.Builder
	b.WriteString("Save a draft: your mail '" + account + "'\nTo: ")
	if len(d.To) == 0 {
		b.WriteString("nobody yet")
	}
	b.WriteString(recipients(d.To))
	if len(d.Cc) > 0 {
		b.WriteString("\nCc: " + recipients(d.Cc))
	}
	b.WriteString("\nSubject: " + strings.Join(strings.Fields(d.Subject), " ") + "\n\n" + d.Text)
	return b.String()
}

func recipients(people []store.Person) string {
	var out []string
	for _, one := range people {
		out = append(out, strings.TrimSpace(calendar.Plain(one.Name)+" ("+one.Address+")"))
	}
	return strings.Join(out, ", ")
}
