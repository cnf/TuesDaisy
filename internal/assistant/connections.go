package assistant

import (
	"errors"
	"slices"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/documents"
	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/music"
	"tuesdaisy/internal/store"
)

// Connections are the user's calendars and mail accounts. A set that is in use
// never changes; Connect puts another in its place.
type Connections struct {
	Calendars *calendar.Feeds // links, which can only be read
	Outside   []Outside       // calendars on a service, most to write to
	Mail      []*mail.Account
	Documents []*documents.Folder // can only be looked through
	Music     music.Service       // or nil
}

// Connect uses these from now on, also while the assistant runs. A call that is
// under way ends with what it started with. Secrets must know theirs first.
func (a *Assistant) Connect(c Connections) { a.links.Store(&c) }

// Gone names what is no longer connected, or now stands for another mailbox or
// calendar.
type Gone struct {
	Mail, Calendars, Folders []string
	Music, Plex              bool // Music Assistant, and Plex
}

// concerns reports whether a change is for something that is gone.
func (g Gone) concerns(c store.Change) bool {
	if f := c.File; f != nil {
		return slices.Contains(g.Folders, f.Folder) || slices.Contains(g.Mail, f.Account)
	}
	if c.Music != nil {
		if music.OfPlex(c.Music.Player) {
			return g.Plex
		}
		return g.Music
	}
	if m := c.Move; m != nil {
		return slices.Contains(g.Folders, m.Folder)
	}
	return (c.Mail != nil && slices.Contains(g.Mail, c.Mail.Account)) || (c.Remote != nil && slices.Contains(g.Calendars, remoteName(*c.Remote)))
}

// Replace is Connect for when something is gone. What waits for a tap there is
// called off, and what was kept of mail accounts is erased.
func (a *Assistant) Replace(c Connections, gone Gone) error {
	// No change can be carried out in the wrong place meanwhile.
	a.deciding.Lock()
	defer a.deciding.Unlock()
	a.Connect(c)
	if len(gone.Mail)+len(gone.Calendars)+len(gone.Folders) == 0 && !gone.Music && !gone.Plex {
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
		if change, err := p.Content(); err == nil && gone.concerns(change) {
			failed = append(failed, a.Store.Outdate(p.ID, a.Now()))
		}
	}
	a.boxes.Lock()
	defer a.boxes.Unlock()
	for _, name := range gone.Mail {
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
