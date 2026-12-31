package assistant

import (
	"context"
	"errors"
	"fmt"
	"time"

	"tuesdaisy/internal/store"
)

const (
	briefKind = "brief"
	briefMark = "☀️ "
	briefedOn = "briefed"  // state: date of the last brief that is dealt with
	askedOn   = "asked_up" // state: date of the brief before which it was asked

	briefLate  = 6 * time.Hour // later than this it is left out
	oddHours   = 6 * time.Hour // before the brief, in which the user may be up late
	writeFirst = 4 * time.Hour // before the brief, in which writing can bring it on
	someSleep  = 3 * time.Hour // quiet for this long counts as having slept

	stillUp, alreadyUp = "still_up", "already_up"
)

const briefTask = "Do the morning brief. Look at today's calendar, what is overdue or due today on the user's lists, open matters and timers, and at the weather if you can look it up and know where they are: elsewhere by the calendar or what they said, else in home_town. " +
	"Of the places they want to see, bring up only those listed for this brief, if any; do not look for more. " +
	"For a calendar entry that asks for several moments today, such as every 3 hours, set a reminder for each that is still to come and not already set. " +
	"Leave out things on a list that have no day. " +
	"Events that have a reminder need none. Put up a card for the weather if you looked it up. " +
	"Then say in a few lines what matters today, and leave out what does not."

const askTask = "It is an odd hour. After answering, ask in your own words whether they are still up or already up. Vary how you put it, and ask only once."

const wroteFirst = "They wrote before the morning brief, so it goes with this reply. Answer first. "

// nextBrief is the first brief not dealt with, which may be due already. It is
// zero if the brief is off.
func (a *Assistant) nextBrief(now time.Time) (time.Time, error) {
	current, _, err := a.settings(now)
	if err != nil || current[briefTime] == "off" {
		return time.Time{}, err
	}
	clock, err := time.Parse("15:04", current[briefTime])
	if err != nil {
		return time.Time{}, err
	}
	done, err := a.Store.State(briefedOn)
	if err != nil {
		return time.Time{}, err
	}
	y, m, d := now.Date()
	for i := -1; ; i++ {
		at := time.Date(y, m, d+i, clock.Hour(), clock.Minute(), 0, 0, now.Location())
		passed := at.Add(briefLate).Before(now)
		if done == "" {
			passed = at.Before(now)
		}
		if !passed && at.Format(time.DateOnly) > done {
			return at, nil
		}
	}
}

// NextBrief is when the next brief comes, or nil if it is off.
func (a *Assistant) NextBrief() (*time.Time, error) {
	now := a.Now()
	at, err := a.nextBrief(now)
	if err != nil || at.IsZero() {
		return nil, err
	}
	at, err = a.comes(at, now)
	return &at, err
}

// skipPastBrief marks a brief whose time has passed as dealt with.
func (a *Assistant) skipPastBrief(now time.Time) error {
	at, err := a.nextBrief(now)
	if err != nil || at.IsZero() {
		return err
	}
	last := at
	if at.After(now) {
		last = at.AddDate(0, 0, -1)
	}
	return a.Store.SetState(briefedOn, last.Format(time.DateOnly))
}

// dawn is what the hour means for the reply to a message.
type dawn struct {
	at         time.Time // the brief it is about
	brief, ask bool
	text       string // for the model
}

// dawn judges a message that comes in now, before it is logged.
func (a *Assistant) dawn(now time.Time) (out dawn, err error) {
	out.at, err = a.nextBrief(now)
	if err != nil || out.at.IsZero() || now.Before(out.at.Add(-oddHours)) {
		return out, err
	}
	recent, err := a.Store.Since(now.Add(-someSleep))
	if err != nil {
		return out, err
	}
	slept := lastUser(recent) < 0
	wakings, err := a.Store.Wakings()
	if err != nil {
		return out, err
	}
	if n := len(wakings); n > 0 && wakings[n-1].Status == stillUp && !wakings[n-1].At.Before(out.at.Add(-oddHours)) && !slept && now.Before(out.at) {
		return out, nil
	}
	asked, err := a.Store.State(askedOn)
	if err != nil {
		return out, err
	}
	pending := asked == out.at.Format(time.DateOnly)
	const question = "You asked whether they are still up or already up. If this message tells, call sleep_status first and do as it says. "
	switch {
	case !now.Before(out.at) || (slept && !now.Before(out.at.Add(-writeFirst))):
		out.brief, out.text = true, wroteFirst+briefTask+"\n"
	case pending && !now.Before(out.at.Add(-writeFirst)):
		out.brief, out.text = true, question+"Otherwise take them to be up, and after answering: "+briefTask+"\n"
	case pending:
		out.text = question + "\n"
	default:
		out.ask, out.text = true, askTask+"\n"
	}
	return out, nil
}

// settle keeps what a reply has dealt with.
func (a *Assistant) settle(d dawn, t *turn) error {
	date := d.at.Format(time.DateOnly)
	if t.brief {
		return errors.Join(a.mailTold(t), a.tripsTold(t), a.Store.SetState(briefedOn, date))
	}
	if d.ask {
		return a.Store.SetState(askedOn, date)
	}
	return nil
}

func (a *Assistant) sleepStatus(ctx context.Context, t *turn, status string) (string, error) {
	if status != stillUp && status != alreadyUp {
		return "", fmt.Errorf("status is %s or %s", stillUp, alreadyUp)
	}
	now := a.Now()
	if _, err := a.Store.PutWaking(store.Waking{ID: store.NewID("w"), At: now.UTC().Truncate(time.Millisecond), Status: status, Source: t.current}); err != nil {
		return "", err
	}
	at, err := a.nextBrief(now)
	if err != nil || at.IsZero() || now.Before(at.Add(-oddHours)) {
		return "noted", err
	}
	if status == stillUp {
		t.brief = false
		return "noted; leave the morning brief for " + at.Format("15:04"), nil
	}
	t.brief = true
	lines := ""
	if t.near == nil {
		lines, t.near = a.tripLines(ctx, now)
	}
	return "noted. " + briefTask + "\n" + lines, nil
}

// runBrief sends the morning brief when it is due.
func (a *Assistant) runBrief(ctx context.Context) error {
	sent, err := a.dueBrief(ctx)
	if sent != nil && a.Notify != nil {
		a.Notify(ctx, sent.Content)
	}
	return err
}

func (a *Assistant) dueBrief(ctx context.Context) (*store.Message, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.Now()
	// The first time, one that has already passed is not made up for.
	if done, err := a.Store.State(briefedOn); err != nil {
		return nil, err
	} else if done == "" {
		return nil, a.skipPastBrief(now)
	}
	at, err := a.nextBrief(now)
	if err != nil || at.IsZero() || now.Before(a.briefRetry) {
		return nil, err
	}
	due, err := a.comes(at, now)
	if err != nil || now.Before(due) {
		return nil, err
	}
	// The ID is the source of the timers and cards it sets up, also in a retry.
	record := store.Trigger{ID: "tbrief" + at.Format("20060102"), Kind: "check", Text: "Morning brief", At: due.UTC(), Created: due.UTC(), Status: store.Done, Event: briefKind}
	lines, near := a.tripLines(ctx, now)
	messages, t, err := a.prompt(now, &store.Trigger{ID: record.ID, Kind: briefKind, Text: briefTask + "\n" + lines}, "")
	if err != nil {
		return nil, err
	}
	t.current, t.due, t.unattended, t.readWeb, t.brief, t.near = record.ID, record.ID, true, true, true, near
	limited, cancel := context.WithTimeout(ctx, replyTimeout)
	defer cancel()
	var forgot Forgotten
	text, by, failed := a.converse(limited, messages, t, &forgot)
	if ctx.Err() != nil { // shutting down; try again next time
		return nil, nil
	}
	if failed != nil {
		if a.briefTries++; a.briefTries < maxAttempts {
			a.briefRetry = now.Add(time.Duration(a.briefTries) * attemptPause)
			return nil, failed
		}
		record.Status, text = store.Failed, "I could not do the morning brief: the model did not answer."
	}
	a.briefTries, a.briefRetry = 0, time.Time{}
	if failed == nil {
		failed = errors.Join(a.mailTold(t), a.tripsTold(t))
	}
	sent, err := a.Store.AppendReply(briefMark+text+t.notice(), by, a.Now())
	if err != nil {
		return nil, errors.Join(failed, err)
	}
	record.Finished, record.Result = sent.At, sent.ID
	_, err = a.Store.PutTrigger(record)
	return &sent, errors.Join(failed, err, a.Store.SetState(briefedOn, at.Format(time.DateOnly)))
}
