package mail_test

import (
	"testing"

	"tuesdaisy/internal/mail/mailtest"
)

func TestFresh(t *testing.T) {
	f, a := mailtest.New(t, "me")
	f.Put("INBOX", now, plain)
	got, marks, err := a.Fresh(t.Context(), nil)
	if err != nil || len(got) != 0 || len(marks) != 1 {
		t.Fatal(got, marks, err)
	}
	f.Put("Receipts", now, plain) // not where new mail comes in
	for range 11 {
		f.Put("INBOX", now, plain)
	}
	for _, want := range []int{10, 1, 0} {
		if got, marks, err = a.Fresh(t.Context(), marks); err != nil || len(got) != want {
			t.Fatal(len(got), want, err)
		}
		if want > 0 && (got[0].Text != "See you at the caf\u00e9." || !got[0].Unread) {
			t.Fatal(got[0])
		}
	}
	// A folder that was made anew starts again.
	mark := marks["INBOX"]
	mark.Validity++
	marks["INBOX"] = mark
	if got, marks, err = a.Fresh(t.Context(), marks); err != nil || len(got) != 0 || marks["INBOX"] == mark {
		t.Fatal(got, marks, err)
	}
}
