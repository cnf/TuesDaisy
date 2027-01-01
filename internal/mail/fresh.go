package mail

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

const maxFresh = 10 // messages opened in one visit

// Mark is how far a folder has been looked at.
type Mark struct {
	Validity, Next uint32
}

// watched are the folders where new mail is looked for. A label or a move makes a
// message new in its folder, so if there is an inbox it is only that.
func (a *Account) watched() []string {
	for _, folder := range a.Folders {
		if strings.EqualFold(folder, inbox) {
			return []string{folder}
		}
	}
	return a.Folders
}

// Fresh opens the messages that came in after the marks, oldest first, and
// returns the marks for the next time. A folder without one starts now. If there
// are many, the rest comes the next time.
func (a *Account) Fresh(ctx context.Context, marks map[string]Mark) (out []Message, next map[string]Mark, err error) {
	next = map[string]Mark{}
	err = a.visit(ctx, func(c *imapclient.Client) error {
		for _, folder := range a.watched() {
			found, mark, err := a.fresh(c, folder, marks[folder], maxFresh-len(out))
			if err != nil {
				return err
			}
			out, next[folder] = append(out, found...), mark
		}
		return nil
	})
	return out, next, err
}

func (a *Account) fresh(c *imapclient.Client, folder string, mark Mark, room int) (out []Message, next Mark, err error) {
	box, err := open(c, folder, true)
	if err != nil {
		return nil, mark, err
	}
	end := uint32(box.UIDNext)
	if end == 0 {
		return nil, mark, errors.New("the mail server does not tell what is new")
	}
	if mark.Next == 0 || mark.Validity != box.UIDValidity {
		return nil, Mark{box.UIDValidity, end}, nil
	}
	if mark.Next >= end || room <= 0 {
		return nil, mark, nil
	}
	var span imap.UIDSet
	span.AddRange(imap.UID(mark.Next), imap.UID(end-1))
	found, err := c.UIDSearch(&imap.SearchCriteria{UID: []imap.UIDSet{span}}, nil).Wait()
	if err != nil {
		return nil, mark, err
	}
	uids := found.AllUIDs()
	slices.Sort(uids)
	next = Mark{mark.Validity, end}
	if len(uids) > room {
		uids = uids[:room]
		next.Next = uint32(uids[room-1]) + 1
	}
	for _, uid := range uids {
		m, err := a.whole(c, folder, box.UIDValidity, uid)
		if errors.Is(err, ErrGone) {
			continue
		}
		if err != nil {
			return nil, mark, err
		}
		out = append(out, m)
	}
	return out, next, nil
}

// whole reads one message in a folder that is open.
func (a *Account) whole(c *imapclient.Client, folder string, validity uint32, uid imap.UID) (out Message, err error) {
	got, err := c.Fetch(imap.UIDSetNum(uid), &imap.FetchOptions{UID: true, Envelope: true, Flags: true, InternalDate: true,
		BodyStructure: &imap.FetchItemBodyStructure{Extended: true}}).Collect()
	if err != nil {
		return out, err
	}
	if len(got) != 1 || got[0].UID != uid || got[0].Envelope == nil || got[0].BodyStructure == nil {
		return out, ErrGone
	}
	out = a.message(folder, validity, got[0])
	return out, fill(c, uid, got[0].BodyStructure, &out)
}
