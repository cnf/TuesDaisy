package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/store"
)

const (
	maxSorted = 30 // mails in one change, all of which the user is shown
	maxSorts  = 10 // changes per exchange
)

var sortTools = []json.RawMessage{
	tool("mail_labels", "List the labels, also called tags (Gmail), or the folders that mail can be put in.", `"account":{"type":"string"}`, `"account"`),
	tool("mail_sort", "Sort, organise, tag, label, categorise, move, file, archive, star, flag or mark mails, by their ids from mail_list. Do those that get the same treatment in one call; they must be from the same folder. "+
		"label adds a label and leaves the mail where it is (Gmail only). unlabel takes off the label whose folder the mails were listed from. move puts them in another folder. archive takes them out of the inbox.",
		`"mails":{"type":"array","items":{"type":"string"}},`+
			`"action":{"type":"string","enum":["label","unlabel","move","archive","star","unstar","mark_read","mark_unread"]},`+
			`"to":{"type":"string","description":"for label and move: its name. Use one from mail_labels; another name makes a new one"}`, `"mails","action"`),
}

func (a *Assistant) mailLabels(ctx context.Context, t *turn, in input) (string, error) {
	box, err := a.mailbox(t, in.Account)
	if err != nil {
		return "", err
	}
	if t.sorts++; t.sorts > maxSorts {
		return "", fmt.Errorf("at most %d changes per message", maxSorts)
	}
	names, err := box.Labels(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, name := range names {
		b.WriteString("- " + calendar.Plain(name) + "\n")
	}
	return b.String(), nil
}

// sortMail changes where mails are or how they are marked, or proposes to.
func (a *Assistant) sortMail(ctx context.Context, t *turn, in input) (string, error) {
	if len(in.Mails) == 0 || len(in.Mails) > maxSorted {
		return "", fmt.Errorf("give 1 to %d mails", maxSorted)
	}
	box, err := a.mailbox(t, mail.AccountOf(in.Mails[0]))
	if err != nil {
		return "", err
	}
	if !box.Sorts {
		return "", fmt.Errorf("the mail in '%s' can only be read; the user can change that with access in the configuration file", box.Name)
	}
	if t.sorts++; t.sorts > maxSorts {
		return "", fmt.Errorf("at most %d changes per message", maxSorts)
	}
	change, found, err := box.Plan(ctx, in.Action, in.Mails, in.To)
	if err != nil {
		return "", err
	}
	plan := alteration{change: store.Change{Mail: &change}, text: sortText(change, found, a.Now().Location())}
	// The one thing that may follow from reading mail without a tap: it hides and
	// loses nothing.
	if change.Op == mail.Label && !change.New && box.FreeLabels {
		return a.makeDirect(t, plan, "the mail account '"+box.Name+"'", func(id string) error { return a.writeMail(id, change) })
	}
	return a.propose(t, plan)
}

// sortText tells the user what would be done, and with which mails. Its first
// line holds nothing that a sender wrote.
func sortText(m store.MailChange, found []mail.Message, loc *time.Location) string {
	mails := fmt.Sprintf("%d mails", len(found))
	if len(found) == 1 {
		mails = "1 mail"
	}
	to, from := "'"+calendar.Plain(m.Target)+"'", "'"+calendar.Plain(m.Folder)+"'"
	if m.New {
		to += " (new)"
	}
	what := map[string]string{
		mail.Label: "Add a label: " + to + " to " + mails, mail.Unlabel: "Take off a label: " + from + " from " + mails,
		mail.Move: "Move mail: " + mails + " from " + from + " to " + to, mail.Archive: "Archive: " + mails,
		mail.Star: "Star: " + mails, mail.Unstar: "Take off the star: " + mails,
		mail.MarkRead: "Mark as read: " + mails, mail.MarkUnread: "Mark as unread: " + mails,
	}[m.Op]
	var b strings.Builder
	b.WriteString(what + " (your mail '" + m.Account + "')")
	for _, one := range found {
		fmt.Fprintf(&b, "\n- %s, %s: %s", one.At.In(loc).Format(stamp), calendar.Plain(one.From), subject(one))
	}
	return b.String()
}

// writeMail carries out a change to mail. What became of the proposal is up to
// the caller, unless it is outdated.
func (a *Assistant) writeMail(id string, m store.MailChange) error {
	box := a.account(m.Account)
	if box == nil || !box.Sorts {
		return fmt.Errorf("%w: the mail account %q is not set up for this", ErrNotReached, m.Account)
	}
	ctx, cancel := context.WithTimeout(context.Background(), decideTimeout)
	defer cancel()
	carry := box.Carry
	if m.Op == mail.Draft {
		carry = box.Save
	}
	if err := a.readDraft(ctx, &m); err != nil {
		if errors.Is(err, mail.ErrGone) {
			return errors.Join(ErrOutdated, a.Store.Outdate(id, a.Now()))
		}
		return fmt.Errorf("%w: %w", ErrNotReached, err)
	}
	switch err := carry(ctx, m); {
	case errors.Is(err, mail.ErrGone):
		return errors.Join(ErrOutdated, a.Store.Outdate(id, a.Now()))
	case err != nil:
		return fmt.Errorf("%w: %w", ErrNotReached, err)
	}
	return nil
}

// approveMail carries out a change that the user has approved.
func (a *Assistant) approveMail(id string, m store.MailChange) error {
	if err := a.writeMail(id, m); err != nil {
		return err
	}
	_, err := a.Store.Approve(id, store.Change{}, a.Now())
	return err
}
