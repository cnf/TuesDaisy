package mail

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"tuesdaisy/internal/store"
)

// What can be done with messages. None of it deletes any.
const (
	Label      = "label"
	Unlabel    = "unlabel"
	Move       = "move"
	Archive    = "archive"
	Star       = "star"
	Unstar     = "unstar"
	MarkRead   = "mark_read"
	MarkUnread = "mark_unread"
)

const (
	inbox     = "INBOX"
	maxFolder = 100 // characters in a new name
)

var (
	errDenied  = errors.New("the mail server did not accept that")
	errSpecial = errors.New("that folder is one of the mail service's own, such as trash, spam or sent mail; only the user can put mail there")
)

var flags = map[string]imap.StoreFlags{
	Star:       {Op: imap.StoreFlagsAdd, Flags: []imap.Flag{imap.FlagFlagged}},
	Unstar:     {Op: imap.StoreFlagsDel, Flags: []imap.Flag{imap.FlagFlagged}},
	MarkRead:   {Op: imap.StoreFlagsAdd, Flags: []imap.Flag{imap.FlagSeen}},
	MarkUnread: {Op: imap.StoreFlagsDel, Flags: []imap.Flag{imap.FlagSeen}},
}

// Labels lists the folders or labels that mail can be put in.
func (a *Account) Labels(ctx context.Context) (out []string, err error) {
	err = a.visit(ctx, func(c *imapclient.Client) error {
		all, err := folders(c)
		for _, one := range all {
			if !special(one) {
				out = append(out, one.Mailbox)
			}
		}
		return err
	})
	return out, err
}

// AllFolders lists every folder that can be opened.
func (a *Account) AllFolders(ctx context.Context) (out []string, err error) {
	err = a.visit(ctx, func(c *imapclient.Client) error {
		all, err := folders(c)
		for _, one := range all {
			if !has(one, imap.MailboxAttrNoSelect, imap.MailboxAttrNonExistent) {
				out = append(out, one.Mailbox)
			}
		}
		return err
	})
	return out, err
}

// Plan works out a change to messages in one folder, without making it. It also
// returns the messages, newest first.
func (a *Account) Plan(ctx context.Context, op string, ids []string, to string) (out store.MailChange, found []Message, err error) {
	out = store.MailChange{Account: a.Name, Op: op}
	for i, id := range ids {
		folder, validity, uid, err := a.place(id)
		if err != nil {
			return out, nil, err
		}
		if i > 0 && (folder != out.Folder || validity != out.Validity) {
			return out, nil, errors.New("these are not all in the same folder; do each folder by itself")
		}
		out.Folder, out.Validity = folder, validity
		if !slices.Contains(out.UIDs, uint32(uid)) {
			out.UIDs = append(out.UIDs, uint32(uid))
		}
	}
	err = a.visit(ctx, func(c *imapclient.Client) error {
		all, err := folders(c)
		if err != nil {
			return err
		}
		if out.Target, out.New, err = target(op, all, a.labels(c), out.Folder, to); err != nil {
			return err
		}
		box, err := open(c, out.Folder, true)
		if err != nil {
			return err
		}
		if box.UIDValidity != out.Validity {
			return ErrGone
		}
		got, err := c.Fetch(uidsOf(out), &imap.FetchOptions{UID: true, Envelope: true, Flags: true, InternalDate: true}).Collect()
		if err != nil {
			return err
		}
		for _, m := range got {
			if m.Envelope != nil {
				found = append(found, a.message(out.Folder, out.Validity, m))
			}
		}
		if len(found) != len(out.UIDs) {
			return ErrGone
		}
		return nil
	})
	slices.SortStableFunc(found, func(x, y Message) int { return y.At.Compare(x.At) })
	return out, found, err
}

// Carry makes a planned change. Messages that have left the folder since are
// passed over; it returns ErrGone if none is left.
func (a *Account) Carry(ctx context.Context, m store.MailChange) error {
	if !slices.Contains(a.Folders, m.Folder) {
		return fmt.Errorf("%w: %q is no longer among those that may be opened", ErrFolder, m.Folder)
	}
	return a.visit(ctx, func(c *imapclient.Client) error {
		all, err := folders(c)
		if err != nil {
			return err
		}
		// The folders may have changed, so this looks again.
		to, fresh, err := target(m.Op, all, a.labels(c), m.Folder, m.Target)
		if err != nil {
			return err
		}
		if to != m.Target || (fresh && !m.New) {
			return ErrGone
		}
		box, err := open(c, m.Folder, m.Op == Label)
		if err != nil {
			return err
		}
		if box.UIDValidity != m.Validity {
			return ErrGone
		}
		left, err := c.UIDSearch(&imap.SearchCriteria{UID: []imap.UIDSet{uidsOf(m)}}, nil).Wait()
		if err != nil {
			return err
		}
		uids := left.AllUIDs()
		if len(uids) == 0 {
			return ErrGone
		}
		if fresh {
			if err := denied(c.Create(to, nil).Wait()); err != nil {
				return err
			}
			_ = c.Subscribe(to).Wait() // other mail programs may show only those
		}
		return denied(carry(c, m.Op, imap.UIDSetNum(uids...), to))
	})
}

func carry(c *imapclient.Client, op string, uids imap.UIDSet, to string) error {
	if op == Label {
		_, err := c.Copy(uids, to).Wait()
		return err
	}
	if change, ok := flags[op]; ok {
		change.Silent = true
		return c.Store(uids, &change, nil).Close()
	}
	// Without it the client would copy, and then delete for good.
	if !c.Caps().Has(imap.CapMove) {
		return errors.New("this mail server cannot move mail safely")
	}
	_, err := c.Move(uids, to).Wait()
	return err
}

// denied keeps what a server says to itself, as it can name the account.
func denied(err error) error {
	var refused *imap.Error
	if errors.As(err, &refused) {
		return errDenied
	}
	return err
}

func uidsOf(m store.MailChange) imap.UIDSet {
	var set imap.UIDSet
	for _, uid := range m.UIDs {
		set.AddNum(imap.UID(uid))
	}
	return set
}

// labels reports whether folders are labels, as at Gmail. Elsewhere a copy would
// be a second message.
func (a *Account) labels(c *imapclient.Client) bool {
	return a.Gmail || c.Caps().Has("X-GM-EXT-1")
}

func folders(c *imapclient.Client) ([]*imap.ListData, error) {
	var options *imap.ListOptions
	if caps := c.Caps(); caps.Has(imap.CapSpecialUse) && caps.Has(imap.CapListExtended) {
		options = &imap.ListOptions{ReturnSpecialUse: true}
	}
	return c.List("", "*", options).Collect()
}

func has(f *imap.ListData, kinds ...imap.MailboxAttr) bool {
	return slices.ContainsFunc(f.Attrs, func(is imap.MailboxAttr) bool {
		return slices.ContainsFunc(kinds, func(kind imap.MailboxAttr) bool { return strings.EqualFold(string(is), string(kind)) })
	})
}

// special reports whether a folder is one of the service's own, other than the
// inbox. Not every server says so, so the usual names count too.
func special(f *imap.ListData) bool {
	if has(f, imap.MailboxAttrTrash, imap.MailboxAttrJunk, imap.MailboxAttrAll, imap.MailboxAttrArchive, imap.MailboxAttrDrafts,
		imap.MailboxAttrFlagged, imap.MailboxAttrSent, imap.MailboxAttrImportant, imap.MailboxAttrNoSelect, imap.MailboxAttrNonExistent) {
		return true
	}
	parts := []string{f.Mailbox}
	if f.Delim != 0 {
		parts = strings.Split(f.Mailbox, string(f.Delim))
	}
	return slices.ContainsFunc(parts, func(part string) bool {
		return slices.Contains([]string{"[gmail]", "[google mail]", "[googlemail]", "trash", "bin", "junk", "junk e-mail", "junk email", "spam",
			"deleted", "deleted items", "deleted messages", "drafts"}, strings.ToLower(strings.TrimSpace(part)))
	})
}

// target finds where a change puts messages, and whether that is still to be
// made. It is "" for one that leaves them where they are.
func target(op string, all []*imap.ListData, labels bool, from, to string) (name string, fresh bool, err error) {
	if _, ok := flags[op]; ok {
		return "", false, nil
	}
	source := &imap.ListData{Mailbox: from}
	for _, one := range all {
		if one.Mailbox == from {
			source = one
		}
	}
	isInbox := strings.EqualFold(from, inbox)
	switch op {
	case Archive:
		if !isInbox {
			return "", false, errors.New("only mail in the inbox can be archived")
		}
		name, err = archive(all, labels)
		return name, false, err
	case Unlabel:
		if !labels || isInbox || special(source) {
			return "", false, errors.New("this only works for Gmail, on mail listed from the folder of the label to take off")
		}
		name, err = archive(all, labels)
		return name, false, err
	case Label:
		if !labels {
			return "", false, errors.New("this account has folders, not labels; move the mail instead")
		}
	case Move:
		if special(source) {
			return "", false, errors.New("mail can only be moved out of the inbox and the user's own folders")
		}
	default:
		return "", false, fmt.Errorf("no action %q", op)
	}
	return named(op, all, from, to)
}

// named finds a folder by the name a model gives, in any case.
func named(op string, all []*imap.ListData, from, to string) (string, bool, error) {
	to = strings.TrimSpace(to)
	delim := '/'
	for _, one := range all {
		if one.Delim != 0 {
			delim = one.Delim
		}
		if !strings.EqualFold(one.Mailbox, to) {
			continue
		}
		switch {
		case special(one):
			return "", false, errSpecial
		case one.Mailbox == from:
			return "", false, errors.New("it is there already")
		case op == Label && strings.EqualFold(to, inbox):
			return "", false, errors.New("the inbox is no label")
		}
		return one.Mailbox, false, nil
	}
	if to == "" || len([]rune(to)) > maxFolder || strings.ContainsAny(to, `*%"\\`) || strings.ContainsFunc(to, unicode.IsControl) ||
		slices.Contains(strings.Split(to, string(delim)), "") {
		return "", false, errors.New("give the name of a folder or label in to")
	}
	if special(&imap.ListData{Mailbox: to, Delim: delim}) {
		return "", false, errSpecial
	}
	return to, true, nil
}

// archive finds where mail goes that leaves the inbox.
func archive(all []*imap.ListData, labels bool) (string, error) {
	kind := imap.MailboxAttrArchive
	if labels {
		kind = imap.MailboxAttrAll // where all of it is, whatever its labels
	}
	for _, one := range all {
		if has(one, kind) {
			return one.Mailbox, nil
		}
	}
	if labels {
		return "", errors.New("the folder All Mail is hidden; the user can show it to mail programs under Labels in Gmail's settings")
	}
	for _, one := range all {
		if strings.EqualFold(one.Mailbox, "Archive") {
			return one.Mailbox, nil
		}
	}
	return "", errors.New("this account has no archive folder")
}
