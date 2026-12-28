package assistant

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestMemoryAccountsForEveryNote(t *testing.T) {
	f := setup(t)
	remember := func(text, until string) {
		f.chat.then(call("remember", args(`{"text":%q,"kind":"fact","until":%q}`, text, until)), say("ok"))
		f.send(t, "note "+text)
	}
	remember("keeps", "")
	remember("gets longer", "2027-06-20")
	remember("is reworded", "")
	remember("is removed", "")
	remember("runs out", "2027-06-07")
	remember("is dropped", "")
	ids := map[string]string{}
	for _, n := range f.notes(t) {
		ids[n.Text] = n.ID
	}
	f.chat.then(call("drop_note", args(`{"id":%q,"reason":"wrong"}`, ids["is dropped"])), say("ok"))
	f.send(t, "that was wrong")

	f.now = f.now.Add(time.Hour)
	f.tidy.then(say(fmt.Sprintf(`{
		"add":[{"kind":"open","text":"new matter","reason":"r1","source":"m1"}],
		"change":[{"id":%q,"until":"2027-07-01","reason":"r2"},{"id":%q,"text":"reworded","reason":"r3"}],
		"remove":[{"id":%q,"reason":"r4"}],
		"events":[{"title":"Dentist","start":"2027-06-24 09:00","reason":"r5"}]}`,
		ids["gets longer"], ids["is reworded"], ids["is removed"])))
	if _, err := f.Cleanup(context.Background(), "asked"); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(24 * time.Hour)
	m, err := f.Memory()
	if err != nil {
		t.Fatal(err)
	}
	texts := func(items []Item) (out []string) {
		for _, i := range items {
			out = append(out, i.Text+"|"+i.Was+"|"+i.Why)
		}
		return out
	}
	c := m.Cleanups[0]
	for name, got := range map[string]struct{ got, want any }{
		"added":   {texts(c.Added), []string{"new matter||r1", "Calendar: Dentist (2027-06-24)||r5"}},
		"changed": {texts(c.Changed), []string{"gets longer|until 2027-06-20|r2", "reworded|is reworded|r3"}},
		"removed": {texts(c.Removed), []string{"is removed||r4"}},
		"gone":    {texts(m.Gone), []string{"is dropped||dropped in chat: wrong", "runs out||expired"}},
		"counts":  {[]int{len(m.Facts), len(m.Open), len(m.Cleanups)}, []int{3, 1, 1}},
	} {
		if fmt.Sprint(got.got) != fmt.Sprint(got.want) {
			t.Errorf("%s: %q, want %q", name, got.got, got.want)
		}
	}
	// Old news drops off the list.
	f.now = f.now.Add(60 * 24 * time.Hour)
	if m, err = f.Memory(); err != nil || len(m.Gone) != 0 {
		t.Fatal(m.Gone, err)
	}
}
