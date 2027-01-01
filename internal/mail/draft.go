package mail

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	letter "github.com/emersion/go-message/mail"

	"tuesdaisy/internal/store"
)

// Draft is the change that puts a new message in the drafts folder. The user
// sends it, from their own mail program.
const Draft = "draft"

// People reads a list of addresses, separated by commas.
func People(list string) (out []store.Person, err error) {
	if strings.TrimSpace(list) == "" {
		return nil, nil
	}
	all, err := letter.ParseAddressList(list)
	if err != nil {
		return nil, errors.New("give mail addresses, separated by commas")
	}
	for _, one := range all {
		out = append(out, store.Person{Name: one.Name, Address: one.Address})
	}
	return out, nil
}

// Answer starts a reply to a message, to its sender or to all: to whom, the
// subject and what it refers to. It also returns that message.
func (a *Account) Answer(ctx context.Context, id string, all bool) (out store.MailDraft, original Message, err error) {
	folder, validity, uid, err := a.place(id)
	if err != nil {
		return out, original, err
	}
	err = a.visit(ctx, func(c *imapclient.Client) error {
		box, err := open(c, folder, true)
		if err != nil {
			return err
		}
		if box.UIDValidity != validity {
			return ErrGone
		}
		got, err := c.Fetch(imap.UIDSetNum(uid), &imap.FetchOptions{UID: true, Envelope: true}).Collect()
		if err != nil {
			return err
		}
		if len(got) != 1 || got[0].UID != uid || got[0].Envelope == nil {
			return ErrGone
		}
		out = a.answer(got[0].Envelope, all)
		original, err = a.whole(c, folder, validity, uid)
		return err
	})
	return out, original, err
}

func (a *Account) answer(to *imap.Envelope, all bool) (out store.MailDraft) {
	out.To = a.others(to.ReplyTo)
	if len(out.To) == 0 {
		out.To = a.others(to.From)
	}
	switch {
	case len(out.To) == 0: // the user wrote it, so it goes to the same people
		out.To = a.others(to.To)
		if all {
			out.Cc = a.others(to.Cc)
		}
	case all:
		out.Cc = a.others(slices.Concat(to.To, to.Cc))
	}
	out.To, out.Cc = Once(out.To, out.Cc)
	out.Subject = strings.Join(strings.Fields(to.Subject), " ")
	if !strings.HasPrefix(strings.ToLower(out.Subject), "re:") {
		out.Subject = "Re: " + out.Subject
	}
	if to.MessageID != "" {
		out.Refers = append(slices.Clone(to.InReplyTo), to.MessageID)
	}
	return out
}

// others are the people on a list, without the user. Others wrote it, so only
// what is an address counts.
func (a *Account) others(list []imap.Address) (out []store.Person) {
	for _, one := range list {
		if addr, err := letter.ParseAddress(one.Addr()); err == nil && !strings.EqualFold(addr.Address, a.User) {
			out = append(out, store.Person{Name: one.Name, Address: addr.Address})
		}
	}
	return out
}

// Once leaves out people who are there already, first of all in to.
func Once(to, cc []store.Person) (toOnce, ccOnce []store.Person) {
	seen := map[string]bool{}
	once := func(list []store.Person) (out []store.Person) {
		for _, one := range list {
			if key := strings.ToLower(one.Address); !seen[key] {
				seen[key] = true
				out = append(out, one)
			}
		}
		return out
	}
	toOnce = once(to)
	return toOnce, once(cc)
}

// Save puts a draft in the drafts folder.
func (a *Account) Save(ctx context.Context, m store.MailChange) error {
	if m.Draft == nil {
		return errors.New("there is no draft to save")
	}
	return a.visit(ctx, func(c *imapclient.Client) error {
		files, err := a.load(c, m.Draft.Files)
		if err != nil {
			return err
		}
		text, err := a.compose(*m.Draft, files, time.Now())
		if err != nil {
			return err
		}
		all, err := folders(c)
		if err != nil {
			return err
		}
		folder, err := drafts(all)
		if err != nil {
			return err
		}
		cmd := c.Append(folder, int64(len(text)), &imap.AppendOptions{Flags: []imap.Flag{imap.FlagDraft, imap.FlagSeen}})
		_, err = cmd.Write(text)
		if err = errors.Join(err, cmd.Close()); err != nil {
			return err
		}
		_, err = cmd.Wait()
		return denied(err)
	})
}

// drafts finds the folder where mail programs look for drafts.
func drafts(all []*imap.ListData) (string, error) {
	for _, one := range all {
		if has(one, imap.MailboxAttrDrafts) {
			return one.Mailbox, nil
		}
	}
	for _, one := range all {
		name := one.Mailbox
		if one.Delim != 0 {
			name = name[strings.LastIndex(name, string(one.Delim))+1:]
		}
		if strings.EqualFold(name, "Drafts") && !has(one, imap.MailboxAttrNoSelect, imap.MailboxAttrNonExistent) {
			return one.Mailbox, nil
		}
	}
	return "", errors.New("this account shows no drafts folder; at Gmail, the user can show it to mail programs under Labels in the settings")
}

// compose writes the message out. files are the contents of those in the draft.
func (a *Account) compose(d store.MailDraft, files [][]byte, now time.Time) ([]byte, error) {
	var h letter.Header
	h.SetDate(now)
	h.SetSubject(d.Subject)
	// Some accounts sign in with a name that is no address.
	if _, host, ok := strings.Cut(a.User, "@"); ok {
		h.SetAddressList("From", []*letter.Address{{Address: a.User}})
		if err := h.GenerateMessageIDWithHostname(host); err != nil {
			return nil, err
		}
	}
	for key, people := range map[string][]store.Person{"To": d.To, "Cc": d.Cc} {
		var list []*letter.Address
		for _, one := range people {
			list = append(list, &letter.Address{Name: one.Name, Address: one.Address})
		}
		if len(list) > 0 {
			h.SetAddressList(key, list)
		}
	}
	if n := len(d.Refers); n > 0 {
		h.SetMsgIDList("In-Reply-To", d.Refers[n-1:])
		h.SetMsgIDList("References", d.Refers)
	}
	var b bytes.Buffer
	if len(files) == 0 {
		h.SetContentType("text/plain", map[string]string{"charset": "utf-8"})
		w, err := letter.CreateSingleInlineWriter(&b, h)
		err = put(w, err, []byte(d.Text))
		return b.Bytes(), err
	}
	w, err := letter.CreateWriter(&b, h)
	if err != nil {
		return nil, err
	}
	var text letter.InlineHeader
	text.SetContentType("text/plain", map[string]string{"charset": "utf-8"})
	body, err := w.CreateSingleInline(text)
	if err := put(body, err, []byte(d.Text)); err != nil {
		return nil, err
	}
	for i, data := range files {
		var h letter.AttachmentHeader
		h.SetContentType(d.Files[i].Kind, nil)
		h.SetFilename(d.Files[i].Name)
		part, err := w.CreateAttachment(h)
		if err := put(part, err, data); err != nil {
			return nil, err
		}
	}
	err = w.Close() // which writes the rest
	return b.Bytes(), err
}

// put fills a part of a message and closes it, if it could be made.
func put(w io.WriteCloser, err error, data []byte) error {
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return errors.Join(err, w.Close())
}
