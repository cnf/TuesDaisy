package assistant

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"tuesdaisy/internal/parcels"
)

// chargedKey is the state with the parcels that a service charged for this month,
// by our own count.
func chargedKey(id string) string { return id + "_parcels" }

// countParcel notes that a service has charged for a parcel.
func (a *Assistant) countParcel(id string) {
	p := a.purse()
	p.mu.Lock()
	defer p.mu.Unlock()
	n, err := a.parcelsCharged(id)
	if err == nil {
		err = p.Store.SetState(chargedKey(id), fmt.Sprint(p.Now().Format("2006-01"), " ", n+1))
	}
	if err != nil {
		log.Printf("counting parcels: %v", err)
	}
}

func (a *Assistant) parcelsCharged(id string) (n int, err error) {
	p := a.purse()
	kept, err := p.Store.State(chargedKey(id))
	var in string
	if _, serr := fmt.Sscan(kept, &in, &n); serr != nil || in != p.Now().Format("2006-01") {
		n = 0
	}
	return n, err
}

// ParcelCredits says how much of a parcel service's plan is used.
func (a *Assistant) ParcelCredits(ctx context.Context, id string) (string, error) {
	used, err := a.Parcels.Usage(ctx, id)
	if errors.Is(err, parcels.ErrNoUsage) {
		n, err := a.parcelsCharged(id)
		return fmt.Sprintf("%d added this month by Daisy's count; the free plan has 10", n), err
	}
	if err != nil {
		return "how many parcels are used could not be read", nil
	}
	text := fmt.Sprintf("%d parcels used", used.Used)
	if used.Limit > 0 {
		text = fmt.Sprintf("%d of %d parcels used", used.Used, used.Limit)
	}
	if !used.Until.IsZero() {
		text += ", until " + used.Until.In(a.Now().Location()).Format("2 Jan")
	}
	return text, nil
}

// creditLines tells the model of all parcel services.
func (a *Assistant) creditLines(ctx context.Context) (string, error) {
	if a.Parcels == nil {
		return "", nil
	}
	var b strings.Builder
	for _, s := range a.Parcels.Services() {
		if !a.Parcels.Counts(s.ID) {
			continue
		}
		text, err := a.ParcelCredits(ctx, s.ID)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%s: %s.\n", s.Name, text)
	}
	return b.String(), nil
}
