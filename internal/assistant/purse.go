package assistant

import (
	"sync"
	"time"

	"tuesdaisy/internal/store"
)

// Purse is where the use of paid services is counted. A household shares one, as
// the limits are those of its accounts. It has one clock: with each person's own,
// two time zones would keep starting the day again.
type Purse struct {
	Store *store.Store
	Now   func() time.Time

	mu sync.Mutex // guards the counts
}

// purse is the shared one, or else one in the assistant's own database.
func (a *Assistant) purse() *Purse {
	a.purseOnce.Do(func() {
		if a.Purse == nil {
			a.Purse = &Purse{Store: a.Store, Now: func() time.Time { return a.Now() }}
		}
	})
	return a.Purse
}
