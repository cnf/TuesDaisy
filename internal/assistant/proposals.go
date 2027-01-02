package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/google"
	"tuesdaisy/internal/store"
)

const (
	proposalLasts = 24 * time.Hour
	maxProposals  = 10 // waiting at once
	expired       = "expired"
)

// Proposal is a change that Daisy would like to make, as the user sees it.
type Proposal struct {
	ID      string    `json:"id"`
	Text    string    `json:"text"`
	Status  string    `json:"status"`
	Created time.Time `json:"created_at"`
	Expires time.Time `json:"expires_at"`
	Decided time.Time `json:"decided_at,omitzero"`
	Source  string    `json:"source,omitempty"`

	forModel string // Text, without what others wrote
}

// Reasons why a proposal cannot be decided.
var (
	ErrNoProposal = errors.New("no such proposal")
	ErrDecided    = errors.New("that proposal is no longer open")
	ErrOutdated   = errors.New("not done: what it was about has changed since")
)

// alteration is a change to notes, events or lists that is ready to be made.
type alteration struct {
	change store.Change
	done   string // for the model, once made
	text   string // for the user, if they have to agree. The code writes it, not the model.
}

// harmless reports whether a change may be made without the user, even if a web
// page may have led to it: new plain entries in the own and shared calendars.
func harmless(c store.Change) bool {
	return c.Remote == nil && c.Mail == nil && c.Data == nil && c.File == nil && c.Move == nil && c.Music == nil && c.Shared == nil && len(c.DropTodos) == 0 && len(c.Add)+len(c.Retire)+len(c.RetireEvents)+len(c.AddTodos)+len(c.EditTodos)+len(c.AddPlaces)+len(c.EditPlaces)+len(c.AddParcels)+len(c.StopParcels) == 0 &&
		!slices.ContainsFunc(c.AddEvents, func(e store.Event) bool { return e.Repeat != "" || e.Remind })
}

// alter changes notes, events, lists, places or parcels, or proposes to.
func (a *Assistant) alter(ctx context.Context, t *turn, name string, in input) (string, error) {
	if o, there, err := a.target(name, in); err != nil {
		return "", err
	} else if there {
		return a.alterOutside(ctx, t, o, name, in)
	}
	var plan alteration
	var err error
	hint := false
	switch name {
	case "remember":
		plan, err = a.noteDown(t, in)
	case "drop_note":
		plan, err = a.dropNote(in)
	case "todo_add", "todo_change", "list_share", "place_add", "place_change", "parcel_add", "parcel_stop":
		plan, err = a.planKept(ctx, t, name, in)
	case "calendar_add":
		plan, err = a.addEvent(t, in)
	case "calendar_change":
		plan, err = a.changeEvent(t, in)
		hint = true
	case "calendar_cancel":
		plan, err = a.cancelEvent(in)
		hint = true
	}
	if err != nil {
		return "", err
	}
	if t.readWeb && (t.readMail || !harmless(plan.change)) {
		return a.propose(t, plan)
	}
	err = a.apply(plan.change, a.Now())
	if hint {
		return a.withTimerHint(plan.done, err)
	}
	return plan.done, err
}

func (a *Assistant) noteDown(t *turn, in input) (out alteration, err error) {
	note, err := cleanNote(in.Kind, in.Text, in.Until)
	if err != nil {
		return out, err
	}
	note.Created, note.Source = a.Now().UTC().Truncate(time.Millisecond), t.current
	out = alteration{change: store.Change{Add: []store.Note{note}}, done: "noted as " + note.ID, text: "Remember: " + noteText(note)}
	if in.Replaces != "" {
		old, err := a.activeNote(in.Replaces)
		if err != nil {
			return out, err
		}
		out.change.Retire = []store.Retirement{{ID: old.ID, ReplacedBy: note.ID, Reason: "corrected in conversation"}}
		out.text = "Change the note: " + noteText(old) + "\nto: " + noteText(note)
	}
	return out, nil
}

func (a *Assistant) dropNote(in input) (alteration, error) {
	old, err := a.activeNote(in.ID)
	return alteration{change: store.Change{Retire: []store.Retirement{{ID: in.ID, Reason: in.Reason}}}, done: "dropped", text: "Drop the note: " + noteText(old)}, err
}

func noteText(n store.Note) string {
	if n.Until != "" {
		return n.Text + " (until " + n.Until + ")"
	}
	return n.Text
}

// eventDetail describes an event in full, for the user to agree to.
func eventDetail(s store.Event, loc *time.Location) string {
	e, err := calendar.FromStored(s, loc)
	if err != nil {
		return s.Title
	}
	text := describe(e)
	if s.Repeat != "" {
		text += ", repeats " + s.Repeat
	}
	if s.Remind {
		text += fmt.Sprintf(", reminder %d min before", s.Lead)
	}
	switch s.Calendar {
	case "shared":
		return text + " (shared calendar)"
	case google.Name:
		return text + " (your Google calendar)"
	case "own", "":
		return text + " (Daisy's calendar)"
	}
	return text + " (your calendar '" + s.Calendar + "')"
}

func changeText(occurrence string, from, to store.Event, loc *time.Location) string {
	what := "Change: "
	if occurrence != "" {
		what = "Change on that date only: "
	}
	return what + eventDetail(from, loc) + "\nto: " + eventDetail(to, loc)
}

// propose puts a change to the user. Only a tap on the page carries it out;
// nothing that is said in the chat does.
func (a *Assistant) propose(t *turn, plan alteration) (string, error) {
	p, again, err := a.record(t, plan)
	if err != nil {
		return "", err
	}
	if again {
		return alreadyProposed(p.ID), nil
	}
	t.proposed++
	return "not done yet: this needs the user's approval. " + waits(p.ID), nil
}

func alreadyProposed(id string) string {
	return "already proposed as " + id + "; it waits for the user's tap"
}

func waits(id string) string {
	return "Proposed as " + id +
		"; they see it with an Approve and a Reject button. Only that tap does it, so do not ask them to answer yes, and do not say it is done."
}

// record stores a change as a proposal. again says that the same one was waiting
// already, and returns that.
func (a *Assistant) record(t *turn, plan alteration) (p store.Proposal, again bool, err error) {
	all, err := a.Proposals()
	if err != nil {
		return p, false, err
	}
	now, waiting := a.Now(), 0
	for _, old := range all {
		if old.Status == store.Pending {
			waiting++
		}
		if old.Text != plan.text {
			continue
		}
		if old.Status == store.Pending {
			return store.Proposal{ID: old.ID}, true, nil
		}
		// If the user asks for it in the chat they have changed their mind.
		if t.readWeb && old.Status == store.Rejected && now.Sub(old.Decided) < proposalLasts {
			return p, false, errors.New("the user rejected exactly this; leave it unless they bring it up")
		}
	}
	if waiting >= maxProposals {
		return p, false, fmt.Errorf("%d proposals are waiting already; leave it for now", waiting)
	}
	data, err := json.Marshal(plan.change)
	if err != nil {
		return p, false, err
	}
	p = store.Proposal{ID: store.NewID("p"), Created: now.UTC().Truncate(time.Millisecond), Expires: now.Add(proposalLasts).UTC().Truncate(time.Millisecond),
		Source: t.current, Text: plan.text, Change: string(data), Status: store.Pending}
	_, err = a.Store.PutProposal(p)
	return p, false, err
}

// notice tells about proposals made while the user was not there.
func (t *turn) notice() string {
	switch t.proposed {
	case 0:
		return ""
	case 1:
		return "\n\n1 proposal waits for your tap."
	}
	return fmt.Sprintf("\n\n%d proposals wait for your tap.", t.proposed)
}

// Proposals returns all of them, newest first.
func (a *Assistant) Proposals() ([]Proposal, error) {
	stored, err := a.Store.Proposals()
	if err != nil {
		return nil, err
	}
	now, out := a.Now(), []Proposal{}
	for _, p := range slices.Backward(stored) {
		one := Proposal{ID: p.ID, Text: p.Text, Status: p.Status, Created: p.Created, Expires: p.Expires, Decided: p.Decided, Source: p.Source}
		if p.Status == store.Pending && !now.Before(p.Expires) {
			one.Status = expired
		}
		one.forModel = p.Text
		if c, err := p.Content(); err == nil && (c.Mail != nil || c.File != nil || c.Move != nil || c.Music != nil) {
			one.forModel, _, _ = strings.Cut(p.Text, "\n")
		}
		out = append(out, one)
	}
	return out, nil
}

// Decide carries out a proposal or closes it, on the user's own tap. No tool may
// ever lead here. It does not wait for a running exchange.
func (a *Assistant) Decide(id string, approve bool) error {
	a.deciding.Lock()
	defer a.deciding.Unlock()
	stored, err := a.Store.Proposals()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(stored, func(p store.Proposal) bool { return p.ID == id })
	if i < 0 {
		return ErrNoProposal
	}
	now, p := a.Now(), stored[i]
	if p.Status != store.Pending || !now.Before(p.Expires) {
		return ErrDecided
	}
	if !approve {
		if ok, err := a.Store.Reject(id, now); err != nil || ok {
			return err
		}
		return ErrDecided
	}
	return a.carryOut(p, now)
}

func (a *Assistant) carryOut(p store.Proposal, now time.Time) error {
	change, err := p.Content()
	if err != nil {
		return err
	}
	if change.Remote != nil {
		return a.approveOutside(p.ID, *change.Remote)
	}
	if change.Mail != nil {
		return a.approveMail(p.ID, *change.Mail)
	}
	if change.File != nil {
		return a.approveFile(p.ID, *change.File)
	}
	if change.Move != nil {
		return a.approveMove(p.ID, *change.Move)
	}
	if change.Music != nil {
		return a.approveMusic(p.ID, *change.Music)
	}
	if change.Data != nil {
		return a.approveData(p, *change.Data)
	}
	if change.Shared != nil {
		return a.approveShared(p.ID, change, now)
	}
	// It takes effect now, which also keeps it out of this day's system prompt.
	created := now.UTC().Truncate(time.Millisecond)
	for i := range change.Add {
		change.Add[i].Created = created
	}
	for i := range change.AddEvents {
		change.AddEvents[i].Created = created
	}
	status, err := a.Store.Approve(p.ID, change, now)
	switch {
	case err != nil:
		return err
	case status == store.Outdated:
		return ErrOutdated
	case status == "":
		return ErrDecided
	}
	return nil
}

// proposalLines tells the model what waits and what was lately decided.
func (a *Assistant) proposalLines(now time.Time) (string, error) {
	all, err := a.Proposals()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, p := range all {
		closed := p.Decided
		if p.Status == expired {
			closed = p.Expires
		}
		if p.Status != store.Pending && now.Sub(closed) >= proposalLasts {
			continue
		}
		status := p.Status
		switch status {
		case store.Pending:
			status = "waits for the user's tap, not done"
		case store.Outdated:
			status = "not done, as it had changed"
		case store.Direct:
			status = "done at once"
		}
		fmt.Fprintf(&b, "- %s: %s\n", status, strings.ReplaceAll(p.forModel, "\n", " "))
	}
	if b.Len() == 0 {
		return "", nil
	}
	return "Your proposals:\n" + b.String(), nil
}
