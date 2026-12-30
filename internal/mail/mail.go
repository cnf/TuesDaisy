// Package mail reads and sorts mailboxes over IMAP. It cannot send or delete
// anything, and reading does not mark a message as read.
package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/charset"
)

const (
	timeout = 40 * time.Second
	port    = "993"
	// MaxList is how many messages a list holds.
	MaxList = 20
)

// What can go wrong, in words that hold no secret.
var (
	ErrRefused = errors.New("the server refused the name or password; most need an app password")
	ErrFolder  = errors.New("no such folder")
	ErrGone    = errors.New("that message is no longer there; list the mail again")
	errReach   = errors.New("the mail server could not be reached")
)

// Account is one mailbox.
type Account struct {
	Name           string // what it is called here
	Server         string // host, or host:port; always over TLS
	User, Password string
	Folders        []string // the only ones that are opened
	For            string   // what it is for, in the user's words; may be empty
	Brief          bool     // may be read without the user there
	Sorts          bool     // may be sorted, see Plan
	FreeLabels     bool     // adding a label that exists needs no tap

	Count func(problem string) // told of each visit, if set
	TLS   *tls.Config          // only set by tests
	Gmail bool                 // only set by tests; else the server tells
}

// Query says which messages to list. Zero values do not narrow it down.
type Query struct {
	Folder string // one of the account's, or "" for all of them
	Text   string // anywhere in the message
	From   string
	Unread bool
	Since  time.Time // only the date counts
}

// Message is one message. Text, Attachments and Cut are only set by Read.
type Message struct {
	ID, Folder string
	From, To   string
	Subject    string
	At         time.Time // when it came in
	Unread     bool

	Text        string
	Attachments []string
	Cut         bool // there is more than Text has
}

// List returns the newest messages that match, newest first, and how many more
// there are.
func (a *Account) List(ctx context.Context, q Query) (out []Message, more int, err error) {
	folders := a.Folders
	if q.Folder != "" {
		if !slices.Contains(folders, q.Folder) {
			return nil, 0, fmt.Errorf("%w: %q; there are: %s", ErrFolder, q.Folder, strings.Join(folders, ", "))
		}
		folders = []string{q.Folder}
	}
	err = a.visit(ctx, func(c *imapclient.Client) error {
		for _, folder := range folders {
			found, rest, err := a.list(c, folder, q)
			if err != nil {
				return err
			}
			out, more = append(out, found...), more+rest
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	slices.SortStableFunc(out, func(x, y Message) int { return y.At.Compare(x.At) })
	if len(out) > MaxList {
		out, more = out[:MaxList], more+len(out)-MaxList
	}
	return out, more, nil
}

func (a *Account) list(c *imapclient.Client, folder string, q Query) (out []Message, more int, err error) {
	box, err := open(c, folder, true)
	if err != nil {
		return nil, 0, err
	}
	want := &imap.SearchCriteria{Since: q.Since}
	if q.Text != "" {
		want.Text = []string{q.Text}
	}
	if q.From != "" {
		want.Header = []imap.SearchCriteriaHeaderField{{Key: "From", Value: q.From}}
	}
	if q.Unread {
		want.NotFlag = []imap.Flag{imap.FlagSeen}
	}
	found, err := c.UIDSearch(want, nil).Wait()
	if err != nil {
		return nil, 0, err
	}
	uids := found.AllUIDs()
	if len(uids) == 0 {
		return nil, 0, nil
	}
	slices.Sort(uids)
	if len(uids) > MaxList {
		more = len(uids) - MaxList
		uids = uids[more:]
	}
	got, err := c.Fetch(imap.UIDSetNum(uids...), &imap.FetchOptions{UID: true, Envelope: true, Flags: true, InternalDate: true}).Collect()
	if err != nil {
		return nil, 0, err
	}
	for _, m := range got {
		if m.Envelope != nil {
			out = append(out, a.message(folder, box.UIDValidity, m))
		}
	}
	return out, more, nil
}

func (a *Account) message(folder string, validity uint32, m *imapclient.FetchMessageBuffer) Message {
	return Message{
		ID:     fmt.Sprintf("%s:%d:%d:%d", a.Name, slices.Index(a.Folders, folder), validity, m.UID),
		Folder: folder, From: people(m.Envelope.From), To: people(slices.Concat(m.Envelope.To, m.Envelope.Cc)),
		Subject: m.Envelope.Subject, At: m.InternalDate, Unread: !slices.Contains(m.Flags, imap.FlagSeen),
	}
}

func people(list []imap.Address) string {
	var out []string
	for _, one := range list {
		if addr := one.Addr(); addr != "" {
			out = append(out, strings.TrimSpace(one.Name+" <"+addr+">"))
		}
	}
	return strings.Join(out, ", ")
}

// AccountOf is the name of the account that a message ID belongs to.
func AccountOf(id string) string {
	name, _, _ := strings.Cut(id, ":")
	return name
}

// place takes an ID apart.
func (a *Account) place(id string) (folder string, validity uint32, uid imap.UID, err error) {
	parts := strings.Split(id, ":")
	if len(parts) != 4 || parts[0] != a.Name {
		return "", 0, 0, errors.New("that is not the id of a message")
	}
	var numbers [3]uint64
	for i, part := range parts[1:] {
		if numbers[i], err = strconv.ParseUint(part, 10, 32); err != nil {
			return "", 0, 0, errors.New("that is not the id of a message")
		}
	}
	if numbers[0] >= uint64(len(a.Folders)) || numbers[2] == 0 {
		return "", 0, 0, ErrGone
	}
	return a.Folders[numbers[0]], uint32(numbers[1]), imap.UID(numbers[2]), nil
}

// Read opens a message, which stays unread if it was.
func (a *Account) Read(ctx context.Context, id string) (out Message, err error) {
	folder, validity, uid, err := a.place(id)
	if err != nil {
		return out, err
	}
	err = a.visit(ctx, func(c *imapclient.Client) error {
		box, err := open(c, folder, true)
		if err != nil {
			return err
		}
		if box.UIDValidity != validity {
			return ErrGone
		}
		got, err := c.Fetch(imap.UIDSetNum(uid), &imap.FetchOptions{UID: true, Envelope: true, Flags: true, InternalDate: true,
			BodyStructure: &imap.FetchItemBodyStructure{Extended: true}}).Collect()
		if err != nil {
			return err
		}
		if len(got) != 1 || got[0].UID != uid || got[0].Envelope == nil || got[0].BodyStructure == nil {
			return ErrGone
		}
		out = a.message(folder, validity, got[0])
		return fill(c, uid, got[0].BodyStructure, &out)
	})
	return out, err
}

// open looks into a folder. With readOnly nothing in it can be changed.
func open(c *imapclient.Client, folder string, readOnly bool) (*imap.SelectData, error) {
	box, err := c.Select(folder, &imap.SelectOptions{ReadOnly: readOnly}).Wait()
	var refused *imap.Error
	if !errors.As(err, &refused) {
		return box, err
	}
	var names []string
	if list, err := c.List("", "*", nil).Collect(); err == nil {
		for _, one := range list {
			names = append(names, one.Mailbox)
		}
	}
	return nil, fmt.Errorf("%w: %q; there are: %s", ErrFolder, folder, strings.Join(names, ", "))
}

// visit signs in, does something and leaves.
func (a *Account) visit(ctx context.Context, do func(*imapclient.Client) error) (err error) {
	outer := ctx
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	defer func() {
		if a.Count != nil && outer.Err() == nil {
			a.Count(problem(err))
		}
	}()
	address := a.Server
	if !strings.Contains(address, ":") {
		address = net.JoinHostPort(address, port)
	}
	conn, err := (&tls.Dialer{NetDialer: &net.Dialer{Timeout: 15 * time.Second}, Config: a.TLS}).DialContext(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("%w: %w", errReach, err)
	}
	// The client has no idea of a context, but ends when its connection does.
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()
	c := imapclient.New(conn, &imapclient.Options{WordDecoder: &mime.WordDecoder{CharsetReader: charset.Reader}})
	defer func() { _ = c.Close() }()
	if err := c.Login(a.User, a.Password).Wait(); err != nil {
		var refused *imap.Error
		if errors.As(err, &refused) {
			return ErrRefused // what the server says can name the account
		}
		return fmt.Errorf("%w: %w", errReach, err)
	}
	if err := do(c); err != nil {
		return err
	}
	_ = c.Logout().Wait()
	return nil
}

// problem says what is wrong with the account, or "" if nothing is.
func problem(err error) string {
	switch {
	case err == nil, errors.Is(err, ErrGone):
		return ""
	case errors.Is(err, ErrRefused):
		return "refused the name or password"
	case errors.Is(err, ErrFolder):
		return "has no such folder"
	case errors.Is(err, errDenied):
		return "did not accept a change"
	case errors.Is(err, errReach):
		return "could not be reached"
	}
	return "gave an answer that made no sense"
}
