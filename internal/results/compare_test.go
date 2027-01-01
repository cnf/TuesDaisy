package results

import (
	"slices"
	"testing"
)

func TestWinners(t *testing.T) {
	for _, one := range []struct {
		better string
		cells  []string
		want   []int
	}{
		{Low, []string{"\u20ac599", "\u20ac1,099.00", "", "\u20ac549.95"}, []int{3}},
		{Low, []string{"\u20ac1.099,00", "\u20ac549,95"}, []int{1}},
		{High, []string{"16 GB", "24GB", "24 gb"}, []int{1, 2}},
		{High, []string{"125,769", "1,571"}, []int{0}},
		{High, []string{"4.6", "4.6"}, nil},
		{High, []string{"16 GB", "300 W"}, nil},
		{Low, []string{"\u20ac5", "$4"}, nil},
		{Low, []string{"\u20ac344 for 2 nights", "\u20ac300 for 2 nights"}, nil},
		{Low, []string{"1.234", "999"}, nil},
		{High, []string{"4.6", "good"}, nil},
		{High, []string{"4.6", ""}, nil},
		{Low, []string{"-5", "3"}, nil},
		{"", []string{"1", "2"}, nil},
	} {
		if got := winners(one.cells, one.better); !slices.Equal(got, one.want) {
			t.Error(one, got)
		}
	}
}

func TestCompare(t *testing.T) {
	gpu := func(price, score, memory string) Item {
		return Item{Title: "x", Price: price, Score: score, Fields: []Field{{Name: "Memory", Value: memory, Own: true}, {Name: "price", Value: "made up", Own: true}}}
	}
	l := List{Source: "shop", Items: []Item{gpu("\u20ac600", "4.5", "16 GB"), gpu("\u20ac550", "4.7", "")}}
	l.Compare(map[string]string{"Memory": High})
	if len(l.Rows) != 0 {
		t.Fatal("two rows that can be compared are too few", l.Rows)
	}
	l.Items = append(l.Items, gpu("\u20ac300", "4.1", "12 GB"))
	l.Compare(map[string]string{"Memory": High})
	if len(l.Rows) != 3 || l.Rows[0].Cells[0] != "\u20ac600" || l.Rows[0].Own || !slices.Equal(l.Rows[0].Best, []int{2}) ||
		!slices.Equal(l.Rows[1].Best, []int{1}) || !l.Rows[2].Own || !slices.Equal(l.Rows[2].Best, []int{0}) {
		t.Fatalf("%+v", l.Rows)
	}
	l.Rows, l.Source = nil, "a, b"
	if l.Compare(nil); len(l.Rows) != 3 || l.Rows[1].Best != nil {
		t.Fatalf("%+v", l.Rows)
	}
	l.Rows, l.Items = nil, slices.Repeat(l.Items, 2)
	if l.Compare(nil); l.Rows != nil {
		t.Fatal("six side by side")
	}
}
