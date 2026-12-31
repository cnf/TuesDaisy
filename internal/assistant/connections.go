package assistant

import (
	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/mail"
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

// Connected returns what is connected now. Ask once for all that has to agree, and
// again for the next thing, so that access that was taken away is gone at once.
func (a *Assistant) Connected() *Connections {
	if c := a.links.Load(); c != nil {
		return c
	}
	return &Connections{}
}
