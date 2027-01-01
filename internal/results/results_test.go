package results

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

var friday = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

func decode(t *testing.T, text string) any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRecords(t *testing.T) {
	answer := decode(t, `{"currency":"EUR","categories":[{"name":"Cases","count":3}],"results":[
		{"name":"Old <b>Station","categories":["Scottish","Bar","Pub","Inn"],"rating":4.4,"review_count":923,"address":"Station Road, Spean Bridge","phone":"01397 712535","phone_e164":"+441397712535","website":"javascript:alert(1)","url":"https://x.test/a","business_status":"temporarily_closed","seller":"me"},
		{"title":"Pi 5","lowest_price":184.95,"rating":0,"link":"https://shop.test/pi"},
		{"title":"Ballet","price":"$38","start_time":"Jan 4, 8:00 PM","date":"Mon, Jan 4","venue":"Stadsschouwburg","address":"Antwerp"}]}`)
	found := Find(answer, "maps", 4)
	if len(found) != 3 || !strings.Contains(found["r5"].text("name"), "Old") {
		t.Fatal(found)
	}
	got := found["r5"].Item(friday, []string{"seller", "nothing"})
	want := Item{Title: "Old (b)Station", Kind: "Scottish, Bar, Pub", Score: "4.4", Count: "923", Fields: []Field{{Name: "seller", Value: "me"}}, Closed: "Temporarily closed", Address: "Station Road, Spean Bridge",
		Phone: "01397 712535", Call: "+441397712535", Links: []string{"https://x.test/a"}, Map: "https://www.google.com/maps/search/?api=1&query=Old+%28b%29Station%2C+Station+Road%2C+Spean+Bridge"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	if got := (Record{Fields: map[string]any{"specs": map[string]any{"memory": "16 GB"}}}); got.Value("specs.memory") != "16 GB" || got.Value("specs.x.y") != "" || (Record{}).Value("x") != "" {
		t.Fatal(got)
	}
	if got := found["r6"].Item(friday, nil); !reflect.DeepEqual(got, Item{Title: "Pi 5", Price: "\u20ac184.95", Links: []string{"https://shop.test/pi"}}) {
		t.Fatalf("%+v", got)
	}
	ballet := found["r7"].Item(friday, nil)
	if ballet.When != "Jan 4, 8:00 PM" || !strings.Contains(ballet.Map, "Stadsschouwburg") {
		t.Fatalf("%+v", ballet)
	}
	ballet.Pick, ballet.Note = true, "Nice."
	if got := (List{Title: "Out", Items: []Item{ballet}}).Text(); got != "Out:\n- Ballet (my pick): $38; Jan 4, 8:00 PM; Stadsschouwburg; Antwerp; Nice." {
		t.Fatal(got)
	}
	if got := Find(decode(t, `{"name":"Proximus","address":"Schaerbeek"}`), "kbo", 0); len(got) != 1 {
		t.Fatal(got)
	}
}

func TestHours(t *testing.T) {
	for _, text := range []string{
		`["Thursday: closed","Friday: 17:00-21:00"]`,
		`[{"day":"Friday","hours":"17:00-21:00"}]`,
		`[{"day":"fri","hours":["17:00-21:00"]}]`,
		`[{"date":"2027-01-01","open":"17:00","close":"21:00"}]`,
		`{"friday":[{"open":"17:00","close":"21:00"}],"monday":{"closed":true},"timezone":"x"}`,
	} {
		if got, shut := on(week(decode(t, text)), friday); got != "Fri 1 Jan: 17:00-21:00" || shut {
			t.Error(text, got)
		}
	}
	if got := week(decode(t, `{"sunday":"10-12","monday":"9-17","note":"x"}`)); len(got) != 2 || got[0] != (Hours{"Monday", "9-17"}) {
		t.Error(got)
	}
	for _, text := range []string{`"always"`, `[1,2]`, `{"periods":[]}`, `[{"x":1}]`, `null`} {
		if got := week(decode(t, text)); len(got) != 0 {
			t.Error(text, got)
		}
	}
}

func TestArrange(t *testing.T) {
	place := Item{Score: "4", Price: "$$", Address: "x"}
	for want, items := range map[string][]Item{
		"score": {place, place, {Price: "$"}},
		"price": {{Score: "4", Price: "$5"}, {Price: "$6"}},
		"when":  {{When: "Mon", Price: "$5", Address: "x"}},
		"":      {{Kind: "x"}, {Score: "4"}},
	} {
		l := List{Items: items}
		if l.Arrange(); l.Lead != want {
			t.Error(want, l.Lead)
		}
	}
	if !(&List{Items: []Item{{Score: "4", Links: []string{"x"}}, {Score: "5"}, place}}).Thin() || (&List{Items: []Item{place, {}}}).Thin() {
		t.Error("thin")
	}
	if (&List{Items: []Item{{Score: "4.6", Price: "\u00a38.49"}}}).Thin() {
		t.Error("a price and a score are enough for a product")
	}
	if _, shut := on([]Hours{{"Friday", "Closed"}}, friday); !shut {
		t.Error("open")
	}
}

func TestDress(t *testing.T) {
	place, bare := Item{Title: "x", Address: "y"}, Item{Title: "x"}
	for _, one := range []struct {
		list List
		look string
		want string
	}{
		{List{Items: []Item{place, place, bare}}, Menu, Menu},
		{List{Items: []Item{place, bare}}, Menu, ""},
		{List{Items: []Item{place}}, "poster", ""},
		{List{Items: []Item{place}, Rows: []Row{{Name: "x"}}}, Menu, ""},
	} {
		if one.list.Dress(one.look); one.list.Look != one.want {
			t.Error(one)
		}
	}
}
