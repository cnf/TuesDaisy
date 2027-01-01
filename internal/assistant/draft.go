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
	`"text":{"type":"string","description":"the whole mail as plain text, without the mail it answers. To answer point by point, put passages from that mail between your lines, each line starting with > and copied word for word"},`+
		`"reply_to":{"type":"string","description":"for a reply: the id of the mail, from mail_list"},`+
		`"reply_all":{"type":"boolean","description":"also to everyone else the mail went to; to and cc then add people"},`+
		`"quote_below":{"type":"boolean","description":"put the whole mail it answers below the reply; the app does that"},`+
		`"files":{"type":"array","items":{"type":"string"},"description":"files to put in: attachments of mails in the same account by the ids that mail_read shows, files in a connected folder as file:FOLDER/PATH with the path file_find shows, or upload:... of a file added to the chat"},`+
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
	draft, original, err := startDraft(ctx, box, in)
	if err != nil {
		return "", err
	}
	if err := fillDraft(&draft, in); err != nil {
		return "", err
	}
	if err := checkQuotes(draft.Text, original.Text); err != nil {
		return "", err
	}
	if in.QuoteBelow {
		draft.Text += "\n\n" + quoted(original, a.Now().Location())
	}
	files, from, err := a.draftFiles(ctx, box, in.Files)
	if err != nil {
		return "", err
	}
	draft.Files = files
	return a.propose(t, alteration{change: store.Change{Mail: &store.MailChange{Account: box.Name, Op: mail.Draft, Draft: &draft}}, text: draftText(box.Name, draft, from)})
}

func startDraft(ctx context.Context, box *mail.Account, in input) (out store.MailDraft, original mail.Message, err error) {
	if in.ReplyTo == "" {
		if in.ReplyAll || in.QuoteBelow {
			err = errors.New("reply_all and quote_below are for a reply; give reply_to")
		}
		return out, original, err
	}
	out, original, err = box.Answer(ctx, in.ReplyTo, in.ReplyAll)
	if err == nil && in.QuoteBelow && original.Text == "" {
		err = errors.New("that mail has no text to quote")
	}
	return out, original, err
}

// fillDraft adds what the model wrote.
func fillDraft(d *store.MailDraft, in input) error {
	to, err := mail.People(in.To)
	if err != nil {
		return err
	}
	cc, err := mail.People(in.Cc)
	if err != nil {
		return err
	}
	if len(to) > 0 && !in.ReplyAll {
		d.To = nil
	}
	d.To, d.Cc = mail.Once(append(d.To, to...), append(d.Cc, cc...))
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
// nothing that others wrote. from are the mails that its files are from.
func draftText(account string, d store.MailDraft, from []mail.Message) string {
	var b strings.Builder
	b.WriteString("Save a draft: your mail '" + account + "'\nTo: ")
	if len(d.To) == 0 {
		b.WriteString("nobody yet")
	}
	b.WriteString(recipients(d.To))
	if len(d.Cc) > 0 {
		b.WriteString("\nCc: " + recipients(d.Cc))
	}
	b.WriteString("\nSubject: " + strings.Join(strings.Fields(d.Subject), " "))
	for i, f := range d.Files {
		fmt.Fprintf(&b, "\nFile: %s (%s), ", calendar.Plain(f.Name), fileSize(mail.Bytes(f)))
		switch {
		case f.Stored != "":
			fmt.Fprintf(&b, "from your folder '%s': %s", f.Stored, calendar.Plain(f.At))
		case f.Upload != "":
			b.WriteString("added to the chat")
		default:
			fmt.Fprintf(&b, "from the mail of %s: %s", calendar.Plain(from[i].From), subject(from[i]))
		}
	}
	b.WriteString("\n\n" + d.Text)
	return b.String()
}

func recipients(people []store.Person) string {
	var out []string
	for _, one := range people {
		out = append(out, strings.TrimSpace(calendar.Plain(one.Name)+" ("+one.Address+")"))
	}
	return strings.Join(out, ", ")
}

func fileSize(bytes int64) string {
	if bytes < 1<<20 {
		return fmt.Sprintf("%d kB", (bytes+1023)>>10)
	}
	return fmt.Sprintf("%.1f MB", float64(bytes)/(1<<20))
}
