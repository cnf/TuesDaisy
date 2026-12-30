// Package mailtest is a stand-in for a mail server, for tests only.
package mailtest

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	"tuesdaisy/internal/mail"
)

// Fake is one mailbox with the folders INBOX, Receipts, Private, Archive, Drafts
// and Trash.
type Fake struct {
	t       *testing.T
	user    *imapmemserver.User
	account mail.Account
}

// New starts one, and an account that may open INBOX and Receipts.
func New(t *testing.T, name string) (*Fake, *mail.Account) {
	t.Helper()
	user := imapmemserver.NewUser("me@mail.test", "pw")
	for _, folder := range []string{"INBOX", "Receipts", "Private", "Archive", "Drafts", "Trash"} {
		if err := user.Create(folder, nil); err != nil {
			t.Fatal(err)
		}
	}
	box := imapmemserver.New()
	box.AddUser(user)
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return box.NewSession(), nil, nil
		},
		Caps:   imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapMove: {}, imap.CapUIDPlus: {}},
		Logger: log.New(io.Discard, "", 0),
	})
	// Only for its certificate.
	web := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(web.Close)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = srv.Serve(tls.NewListener(l, &tls.Config{Certificates: web.TLS.Certificates, MinVersion: tls.VersionTLS12}))
	}()
	t.Cleanup(func() { _ = srv.Close() })
	roots := x509.NewCertPool()
	roots.AddCert(web.Certificate())
	account := mail.Account{Name: name, Server: l.Addr().String(), User: "me@mail.test", Password: "pw",
		Folders: []string{"INBOX", "Receipts"}, TLS: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	return &Fake{t, user, account}, &account
}

// Raw is all that was added to a folder through the server, as it was sent.
func (f *Fake) Raw(folder string) string {
	f.t.Helper()
	conn, err := tls.Dial("tcp", f.account.Server, f.account.TLS)
	if err != nil {
		f.t.Fatal(err)
	}
	c := imapclient.New(conn, nil)
	defer func() { _ = c.Close() }()
	if err := c.Login(f.account.User, f.account.Password).Wait(); err != nil {
		f.t.Fatal(err)
	}
	box, err := c.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		f.t.Fatal(err)
	}
	if box.NumMessages == 0 {
		return ""
	}
	var all imap.SeqSet
	all.AddRange(1, box.NumMessages)
	got, err := c.Fetch(all, &imap.FetchOptions{BodySection: []*imap.FetchItemBodySection{{Peek: true}}}).Collect()
	if err != nil {
		f.t.Fatal(err)
	}
	var b strings.Builder
	for _, m := range got {
		for _, section := range m.BodySection {
			b.Write(section.Bytes)
		}
	}
	return b.String()
}

// Put adds a message. The text holds the headers too.
func (f *Fake) Put(folder string, at time.Time, text string, flags ...imap.Flag) {
	f.t.Helper()
	text = strings.ReplaceAll(text, "\n", "\r\n")
	if _, err := f.user.Append(folder, bytes.NewReader([]byte(text)), &imap.AppendOptions{Time: at, Flags: flags}); err != nil {
		f.t.Fatal(err)
	}
}
