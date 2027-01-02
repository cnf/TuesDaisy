package assistant

import (
	"strings"
	"testing"
	"time"
)

func TestThemedCards(t *testing.T) {
	f := setup(t)
	f.do(t, "todo_add", `{"list":"Shopping","items":["coffee","milk"]}`)
	kinds := func() map[string]Card {
		cards, err := f.Cards()
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]Card{}
		for _, c := range cards {
			out[c.Kind] = c
		}
		return out
	}
	if _, up := kinds()["todo"]; up {
		t.Fatal("a list is up unasked")
	}
	f.do(t, "todo_list", `{"list":"shopping"}`)
	if c := kinds()["todo"]; c.Title != "Shopping" || len(c.Items) != 2 {
		t.Fatal(c)
	}
	id := kinds()["todo"].Items[0].ID
	f.now = f.now.Add(time.Minute)
	f.do(t, "todo_change", `{"items":["`+id+`"],"status":"done"}`)
	if c := kinds()["todo"]; len(c.Items) != 2 || !c.Items[0].Done || c.Items[1].Done {
		t.Fatal("a ticked item left the card:", c.Items)
	}
	sent, err := f.Store.AppendReply(pressingHead+"- Lena: Thursday? (personal)\n  She waits.", "", f.now)
	if err != nil {
		t.Fatal(err)
	}
	mail := kinds()["mail"]
	if mail.Title != "Thursday?" || mail.Text != "Lena" || mail.Source != sent.ID {
		t.Fatal(mail)
	}
	if lines := cardLines([]Card{mail}, time.Local); strings.Contains(lines, "Thursday") {
		t.Fatal("a subject went to the model:", lines)
	}
	if err := f.HideCard(mail.ID); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(2 * listCardFor)
	if got := kinds(); len(got) != 0 {
		t.Fatal(got)
	}
}
