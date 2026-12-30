package mail_test

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/mail/mailtest"
	"tuesdaisy/internal/store"
)

func TestFiles(t *testing.T) {
	f, a := mailtest.New(t, "me")
	pdf := strings.Repeat("\x00\xff\r\n%PDF", 500)
	f.Put("INBOX", now, "From: a@x.test\nSubject: Files\nContent-Type: multipart/mixed; boundary=o\n\n--o\n\nhi\n"+
		"--o\nContent-Type: application/pdf\nContent-Transfer-Encoding: base64\nContent-Disposition: attachment; filename=\"../a b.pdf\"\n\n"+base64.StdEncoding.EncodeToString([]byte(pdf))+"\n"+
		"--o\nContent-Type: text/plain; charset=iso-8859-1\nContent-Transfer-Encoding: quoted-printable\nContent-Disposition: attachment; filename=n.txt\n\ncaf=E9\n"+
		"--o\nContent-Type: image/png\nContent-Transfer-Encoding: base64\nContent-Disposition: attachment; filename=bad.png\n\n!!!!\n--o--\n")
	list, _, err := a.List(t.Context(), mail.Query{})
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	id := list[0].ID
	files, from, err := a.Files(t.Context(), []string{mail.FileID(id, 0), mail.FileID(id, 1)})
	if err != nil || len(files) != 2 || from[1].Subject != "Files" || files[0].Name != ".._a b.pdf" || files[0].Kind != "application/pdf" || files[1].Kind != "application/octet-stream" {
		t.Fatalf("%+v %v", files, err)
	}
	save := func(files []store.MailFile) error {
		return a.Save(t.Context(), store.MailChange{Op: mail.Draft, Draft: &store.MailDraft{Subject: "New", Text: "Here, caf\u00e9.", Files: files}})
	}
	if err := save(files); err != nil {
		t.Fatal(err)
	}
	// They arrive as they were, and the mail they are from stays unread.
	drafts := *a
	drafts.Folders = []string{"Drafts"}
	saved, _, err := drafts.List(t.Context(), mail.Query{})
	if err != nil || len(saved) != 1 || subjects(t, a, "INBOX", true) != "Files" {
		t.Fatal(saved, err)
	}
	got, err := drafts.Read(t.Context(), saved[0].ID)
	if err != nil || got.Text != "Here, caf\u00e9." || strings.Join(got.Attachments, "|") != ".._a b.pdf|n.txt" {
		t.Fatalf("%+v %v", got, err)
	}
	raw := f.Raw("Drafts")
	flat := strings.ReplaceAll(raw, "\r\n", "")
	if !strings.Contains(flat, base64.StdEncoding.EncodeToString([]byte(pdf))) || !strings.Contains(flat, base64.StdEncoding.EncodeToString([]byte("caf\xe9"))) {
		t.Fatal(raw)
	}

	for _, bad := range []string{id, id + "#0", id + "#4", "other:0:1:1#1"} {
		if _, _, err := a.Files(t.Context(), []string{bad}); err == nil {
			t.Error(bad)
		}
	}
	broken, _, err := a.Files(t.Context(), []string{mail.FileID(id, 2)})
	if err != nil {
		t.Fatal(err)
	}
	if err := save(broken); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Fatal(err)
	}
	gone := files[0]
	gone.UID = 99
	if err := save([]store.MailFile{gone}); !errors.Is(err, mail.ErrGone) {
		t.Fatal(err)
	}
	closed := files[0]
	closed.Folder = "Private"
	if err := save([]store.MailFile{closed}); !errors.Is(err, mail.ErrFolder) {
		t.Fatal(err)
	}
	f.Put("INBOX", now, "From: b@x.test\nSubject: Big\nContent-Type: application/zip; name=big.zip\n\n"+strings.Repeat(strings.Repeat("x", 1023)+"\n", 16<<10))
	list, _, err = a.List(t.Context(), mail.Query{From: "b@x.test"})
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	if _, _, err := a.Files(t.Context(), []string{mail.FileID(list[0].ID, 0)}); err == nil || !strings.Contains(err.Error(), "too big") {
		t.Fatal(err)
	}
	if len(f.Raw("Drafts")) != len(raw) {
		t.Fatal("something was saved after all")
	}
}
