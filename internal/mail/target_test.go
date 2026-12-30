package mail

import (
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
)

func TestTarget(t *testing.T) {
	box := func(name string, attrs ...imap.MailboxAttr) *imap.ListData {
		return &imap.ListData{Mailbox: name, Delim: '/', Attrs: attrs}
	}
	gmail := []*imap.ListData{box("INBOX"), box("[Gmail]", `\NoSelect`), box("[Gmail]/Alle Post", `\All`), box("[Gmail]/Prullenbak", `\Trash`), box("Receipts"), box("Werk/A")}
	other := []*imap.ListData{box("INBOX"), box("Archive"), box("Papierkorb", `\trash`), box("Spam"), box("Receipts")}
	for _, c := range []struct {
		op       string
		gmail    bool
		from, to string
		want     string // the name, with + if it is new, or part of the error
	}{
		{Label, true, "INBOX", "receipts", "Receipts"},
		{Label, true, "INBOX", "Werk/B", "+Werk/B"},
		{Label, true, "Receipts", "INBOX", "no label"},
		{Label, false, "INBOX", "Receipts", "not labels"},
		{Label, true, "INBOX", "[Gmail]/Prullenbak", "own"},
		{Label, true, "INBOX", "[Gmail]/New", "own"},
		{Label, true, "INBOX", "Trash", "own"},
		{Label, true, "INBOX", "a//b", "give the name"},
		{Label, true, "INBOX", "a*", "give the name"},
		{Label, true, "INBOX", " ", "give the name"},
		{Move, true, "INBOX", "Receipts", "Receipts"},
		{Move, false, "Receipts", "inbox", "INBOX"},
		{Move, false, "INBOX", "Papierkorb", "own"},
		{Move, false, "INBOX", "spam", "own"},
		{Move, false, "INBOX", "Sub/Deleted Items", "own"},
		{Move, false, "Papierkorb", "INBOX", "moved out of"},
		{Move, false, "Receipts", "Receipts", "already"},
		{Archive, true, "INBOX", "", "[Gmail]/Alle Post"},
		{Archive, false, "INBOX", "", "Archive"},
		{Archive, true, "Receipts", "", "only mail in the inbox"},
		{Unlabel, true, "Receipts", "", "[Gmail]/Alle Post"},
		{Unlabel, true, "INBOX", "", "only works"},
		{Unlabel, false, "Receipts", "", "only works"},
		{Star, false, "Papierkorb", "Spam", ""},
		{"delete", true, "INBOX", "", "no action"},
	} {
		all := other
		if c.gmail {
			all = gmail
		}
		name, fresh, err := target(c.op, all, c.gmail, c.from, c.to)
		if fresh {
			name = "+" + name
		}
		if err != nil {
			if name != "" || !strings.Contains(err.Error(), c.want) || c.want == "" {
				t.Errorf("%+v: %q %v", c, name, err)
			}
		} else if name != c.want {
			t.Errorf("%+v: %q", c, name)
		}
	}
	if _, _, err := target(Archive, []*imap.ListData{box("INBOX"), box("Archive")}, true, "INBOX", ""); err == nil {
		t.Error("a label called Archive is not the archive at Gmail")
	}
}
