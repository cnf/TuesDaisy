package assistant

import (
	"strings"
	"testing"

	"tuesdaisy/internal/store"
)

func TestWeatherCard(t *testing.T) {
	f := setup(t)
	got := f.show(t, `{"title":"Weather","text":"Take the coat.","until":"2027-06-07 18:00","sky":"rain","temp":6.4,"high":8,"low":-2.6}`)
	if strings.Contains(got[0], "plain") {
		t.Fatal(got)
	}
	want := store.Weather{Sky: "rain", Temp: 6, High: 8, Low: -3}
	cards, err := f.Cards()
	if err != nil || len(cards) != 1 || cards[0].Weather != want || cards[0].Text != "Take the coat." {
		t.Fatal(cards, err)
	}
	f.show(t, `{"title":"Weather","text":"Take the coat.","until":"2027-06-09 08:00","sky":"rain","temp":6.4,"high":8,"low":-2.6}`)
	if cards, err := f.Cards(); err != nil || len(cards) != 1 || cards[0].Expires.Sub(cards[0].AsOf) != weatherLasts {
		t.Fatal(cards, err)
	}
	f.send(t, "hi")
	if l := last(f.chat.seen[len(f.chat.seen)-1]); !strings.Contains(l, "Weather (rain, 6°, high 8°, low -3°): Take the coat.") {
		t.Fatal(l)
	}
	if _, err := f.Archive.Backup(f.now); err != nil {
		t.Fatal(err)
	}
	g := setup(t)
	if _, err := g.Archive.Restore(backupOf(t, f)); err != nil {
		t.Fatal(err)
	}
	if back, err := g.Store.Cards(); err != nil || len(back) != 1 || back[0].Weather != want {
		t.Fatal(back, err)
	}
	// What cannot be drawn is still shown, as text.
	for _, part := range []string{`"sky":"hail","temp":1,"high":2,"low":0`, `"sky":"sun","temp":20`, `"sky":"sun","temp":20,"high":900,"low":1`} {
		if got := f.show(t, `{"title":"Weather","until":"2027-06-07 18:00",`+part+`}`); !strings.Contains(got[0], "on screen") || !strings.Contains(got[0], "plain text") {
			t.Fatal(got)
		}
		if cards, err := f.Cards(); err != nil || len(cards) != 1 || cards[0].Weather.Sky != "" {
			t.Fatal(cards, err)
		}
	}
}
