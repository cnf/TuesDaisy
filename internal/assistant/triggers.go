package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"tuesdaisy/internal/model"
	"tuesdaisy/internal/store"
)

const (
	maxWaiting   = 30
	maxDepth     = 3 // checks that may follow on each other without the user
	maxAttempts  = 3
	attemptPause = 5 * time.Minute
	lateAfter    = 5 * time.Minute
	timerPeriod  = 15 * time.Second
	timerMark    = "⏰ "
)

var scheduleTool = tool("schedule", "Do something later. remind: text is sent to the user at that time. check: you run again then, with text as your instruction to yourself, and tell them the outcome. Give at or in_minutes.",
	`"kind":{"type":"string","enum":["remind","check"]},"text":{"type":"string","description":"self-contained"},`+
		`"at":{"type":"string","description":"local yyyy-mm-dd HH:MM"},"in_minutes":{"type":"integer"}`, `"kind","text"`)

var cancelTool = tool("cancel_timer", "Cancel a pending reminder or check.", `"id":{"type":"string"}`, `"id"`)

func timerLines(waiting []store.Trigger, loc *time.Location) string {
	if len(waiting) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Timers set:\n")
	for _, t := range waiting {
		fmt.Fprintf(&b, "- [%s] %s %s: %s\n", t.ID, t.Kind, t.At.In(loc).Format(stamp), t.Text)
	}
	return b.String()
}

func (a *Assistant) schedule(t *turn, in input) (string, error) {
	now := a.Now()
	text := strings.Join(strings.Fields(in.Text), " ")
	if text == "" || len([]rune(text)) > maxNoteRunes {
		return "", errors.New("text must be a sentence or two")
	}
	if in.Kind != "remind" && in.Kind != "check" {
		return "", errors.New("kind is remind or check")
	}
	var at time.Time
	switch {
	case in.InMinutes > 0 && in.At == "":
		at = now.Add(time.Duration(in.InMinutes) * time.Minute)
	case in.At != "" && in.InMinutes == 0:
		_, parsed, allDay, err := when(in.At, now.Location())
		if err != nil || allDay {
			return "", errors.New("at must be yyyy-mm-dd HH:MM")
		}
		at = parsed
	default:
		return "", errors.New("give either at or in_minutes")
	}
	if !at.After(now) {
		return "", fmt.Errorf("%s has passed; it is now %s", at.Format(stamp), now.Format(stamp))
	}
	depth := 0
	if t.unattended {
		depth = t.depth + 1
	}
	if t.unattended && t.followed && !t.brief {
		return "", errors.New("one follow-up per check")
	}
	if depth > maxDepth {
		return "", errors.New("too many follow-ups in a row; tell the user instead, they can ask for more")
	}
	waiting, err := a.Store.Waiting()
	if err != nil {
		return "", err
	}
	if len(waiting) >= maxWaiting {
		return "", fmt.Errorf("there are already %d timers; cancel some first", maxWaiting)
	}
	// A check that is retried must not set its follow-up twice.
	if t.unattended && slices.ContainsFunc(waiting, func(o store.Trigger) bool {
		return o.ID != t.due && o.Kind == in.Kind && o.Text == text &&
			// The brief may set the same thing for several times of the day.
			(!t.brief || o.At.Equal(at.UTC().Truncate(time.Millisecond)))
	}) {
		return "that is already set", nil
	}
	trigger := store.Trigger{ID: store.NewID("t"), Kind: in.Kind, Text: text, At: at.UTC().Truncate(time.Millisecond),
		Created: now.UTC().Truncate(time.Millisecond), Source: t.current, Depth: depth, Status: store.Pending}
	if _, err := a.Store.PutTrigger(trigger); err != nil {
		return "", err
	}
	t.followed = true
	return fmt.Sprintf("set for %s as %s; the user can see it", at.Format(stamp), trigger.ID), nil
}

// Cancel stops a pending timer. It does not wait for a running exchange.
func (a *Assistant) Cancel(id string) error {
	waiting, err := a.Store.Waiting()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(waiting, func(t store.Trigger) bool { return t.ID == id })
	if i < 0 {
		return ErrNoTimer
	}
	t := waiting[i]
	t.Status, t.Finished = store.Cancelled, a.Now().UTC().Truncate(time.Millisecond)
	_, err = a.Store.UpdateTrigger(t)
	return err
}

// ErrNoTimer is returned when there is no pending timer with that ID.
var ErrNoTimer = errors.New("no such timer is pending")

// Timers runs due timers until ctx ends. Wait returns once it has stopped.
func (a *Assistant) Timers(ctx context.Context) {
	a.bg.Go(func() {
		tick := time.NewTicker(timerPeriod)
		defer tick.Stop()
		for {
			a.RunDue(ctx)
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	})
}

// RunDue runs every timer whose time has come.
func (a *Assistant) RunDue(ctx context.Context) {
	if err := a.remind(ctx); err != nil {
		log.Printf("reminders: %v", err)
	}
	if err := a.runBrief(ctx); err != nil {
		log.Printf("morning brief: %v", err)
	}
	ran := map[string]bool{}
	for ctx.Err() == nil {
		sent, id, err := a.runNext(ctx, ran)
		if err != nil {
			log.Printf("timer: %v", err)
		}
		if id == "" {
			return
		}
		ran[id] = true
		if sent != nil && a.Notify != nil {
			a.Notify(ctx, sent.Content)
		}
	}
}

// runNext runs the first due timer not in ran, and returns the message sent.
func (a *Assistant) runNext(ctx context.Context, ran map[string]bool) (*store.Message, string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.Now()
	waiting, err := a.Store.Waiting()
	if err != nil {
		return nil, "", err
	}
	i := slices.IndexFunc(waiting, func(t store.Trigger) bool { return !t.At.After(now) && !ran[t.ID] })
	if i < 0 {
		return nil, "", nil
	}
	t := waiting[i]
	late := ""
	if now.Sub(t.At) > lateAfter {
		late = " (was due " + t.At.In(now.Location()).Format(stamp) + ")"
	}
	var content, by string
	status := store.Done
	if t.Kind == "remind" {
		content = timerMark + "Reminder" + late + ": " + t.Text
	} else {
		text, m, err := a.check(ctx, t, now)
		switch {
		case ctx.Err() != nil: // shutting down; try again next time
			return nil, "", nil
		case err != nil:
			if t.Attempts++; t.Attempts < maxAttempts {
				t.At = now.Add(time.Duration(t.Attempts) * attemptPause).UTC().Truncate(time.Millisecond)
				_, uerr := a.Store.UpdateTrigger(t)
				return nil, t.ID, errors.Join(err, uerr)
			}
			log.Printf("timer: %v", err)
			status, text = store.Failed, "I could not run this check: the model did not answer."
		}
		content, by = timerMark+"Check"+late+": "+t.Text+"\n\n"+text, m
		// The user may have cancelled it while it ran.
		still, err := a.Store.Waiting()
		if err != nil || !slices.ContainsFunc(still, func(o store.Trigger) bool { return o.ID == t.ID }) {
			return nil, t.ID, err
		}
	}
	sent, err := a.Store.AppendReply(content, by, a.Now())
	if err != nil {
		return nil, "", err
	}
	t.Status, t.Finished, t.Result = status, sent.At, sent.ID
	_, err = a.Store.UpdateTrigger(t)
	return &sent, t.ID, err
}

// check has the model carry out a timer on its own. Nobody is watching, so it
// gets no more rights than a turn that has read the web.
func (a *Assistant) check(ctx context.Context, due store.Trigger, now time.Time) (string, string, error) {
	messages, t, err := a.prompt(now, &due, "")
	if err != nil {
		return "", "", err
	}
	t.current, t.due, t.depth, t.unattended, t.readWeb = due.Source, due.ID, due.Depth, true, true
	ctx, cancel := context.WithTimeout(ctx, replyTimeout)
	defer cancel()
	var forgot Forgotten
	text, by, err := a.converse(ctx, messages, t, &forgot)
	return text + t.notice(), by, err
}

// offeredIn is what the model may call in this turn.
func (a *Assistant) offeredIn(t *turn) []json.RawMessage {
	offered := a.toolset()
	if a.CanShare() {
		offered = append(offered, listShare)
	}
	if a.Data != nil && !t.unattended {
		offered = append(offered, dataTools...)
	}
	if a.Data != nil && (!t.unattended || len(a.records) > 0) {
		offered = append(offered, resultsTool, closeTool)
	}
	return offered
}

// converse lets the model use tools until it answers, and returns the answer
// and the model that wrote it.
func (a *Assistant) converse(ctx context.Context, messages []model.Message, t *turn, forgot *Forgotten) (string, string, error) {
	var said, saidBy string // text that came along with tool calls
	offered := a.offeredIn(t)
	for round := 1; ; round++ {
		m, err := a.Chat.Reply(ctx, model.Request{Messages: messages, Tools: offered, NoTools: round == maxRounds})
		if errors.Is(err, model.ErrEmpty) && said != "" {
			return said, saidBy, nil
		}
		if err != nil {
			return "", "", err
		}
		if round == 1 {
			a.measure(m.Tokens, t.logged)
		}
		if len(m.ToolCalls) == 0 {
			return m.Content, m.Model, nil
		}
		if round == maxRounds {
			return "", "", errors.New("the model kept calling tools without answering")
		}
		messages = append(messages, m)
		if m.Content != "" {
			said, saidBy = m.Content, m.Model
		}
		for _, call := range m.ToolCalls {
			t.ran = append(t.ran, call.Function.Name)
			result, err := a.run(ctx, t, call.Function.Name, call.Function.Arguments, forgot)
			if err != nil {
				result = "error: " + err.Error()
			}
			messages = append(messages, model.Message{Role: "tool", ToolCallID: call.ID, Content: result})
		}
	}
}
