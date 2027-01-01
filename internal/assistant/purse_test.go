package assistant

import "testing"

// A household has the limits of one account, not one allowance each.
func TestSharedPurse(t *testing.T) {
	f, g := setup(t), setup(t)
	g.Purse = f.purse()
	if err := f.spend(lookupsAll); err != nil {
		t.Fatal(err)
	}
	if err := g.spend(lookupsAll); err != nil {
		t.Fatal(err)
	}
	for _, one := range []*fixture{f, g} {
		if used, _, err := one.FlightLookups(); err != nil || used != 2 {
			t.Fatal(used, err)
		}
	}
	if f.spend(2) == nil || g.spend(2) == nil {
		t.Fatal("over the limit")
	}
}
