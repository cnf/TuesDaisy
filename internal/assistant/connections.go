package assistant

import (
	"errors"
	"slices"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/store"
)

// Connections are the user's calendars and mail accounts. A set that is in use
// never changes; Connect puts another in its place.
type Connections struct {
	Calendars *calendar.Feeds // links, which can only be read
	Outside   []Outside       // calendars on a service, most to write to
	Mail      []*mail.Account
}

// Connect uses these from now on, also while the assistant runs. A call that is
// under way ends with what it started with. Secrets must know theirs first.
func (a *Assistant) Connect(c Connections) { a.links.Store(&c) }

// Replace is Connect for when mail accounts are gone, or their names now stand for
// another mailbox. What waits for a tap there is called off, and what was kept of
// them is erased.
func (a *Assistant) Replace(c Connections, gone ...string) error {
	// No change can be carried out in the wrong mailbox meanwhile.
	a.deciding.Lock()
	defer a.deciding.Unlock()
	a.Connect(c)
	if len(gone) == 0 {
		return nil
	}
	stored, err := a.Store.Proposals()
	if err != nil {
		return err
	}
	var failed []error
	for _, p := range stored {
		if p.Status != store.Pending {
			continue
		}
		if change, err := p.Content(); err == nil && change.Mail != nil && slices.Contains(gone, change.Mail.Account) {
			failed = append(failed, a.Store.Outdate(p.ID, a.Now()))
		}
	}
	a.boxes.Lock()
	defer a.boxes.Unlock()
	for _, name := range gone {
		failed = append(failed, a.Store.SetState(mailState+name, ""), a.Store.SetState(mailBriefed+name, ""))
	}
	return errors.Join(failed...)
}

// Connected returns what is connected now. Ask once for all that has to agree, and
// again for the next thing, so that access that was taken away is gone at once.
func (a *Assistant) Connected() *Connections {
	if c := a.links.Load(); c != nil {
		return c
	}
	return &Connections{}
}
