package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"tuesdaisy/internal/store"
)

const (
	sentState = "sent" // state: what became of the user's last message
	keptKeys  = 20
)

// ErrNoRetry is returned for a message that is not waiting for a reply.
var ErrNoRetry = errors.New("that message is not waiting for a reply")

// lastSent is the user's last message, by its ID. It holds nothing they wrote.
type lastSent struct {
	ID     string
	Open   bool     // it has no reply yet
	Unsure bool     // an attempt was cut off, so what it did is not known
	Ran    []string // tools that failed attempts had run
	Keys   []sentKey
}

// sentKey is what a page called a message, to know it again if it is sent twice.
type sentKey struct{ Key, ID string }

func (a *Assistant) lastSent() (s lastSent, err error) {
	text, err := a.Store.State(sentState)
	if err != nil || text == "" {
		return s, err
	}
	return s, json.Unmarshal([]byte(text), &s)
}

func (a *Assistant) keepSent(s lastSent) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return a.Store.SetState(sentState, string(data))
}

// Waiting is how things stand with what the user sent.
type Waiting struct {
	Answering  bool     `json:"answering"`            // she is busy with a message
	Unanswered string   `json:"unanswered,omitempty"` // the message that got no reply, to retry
	Started    bool     `json:"started,omitempty"`    // she may have done part of it
	Received   []string `json:"received"`             // keys of messages that have arrived
}

// Waiting does not wait for a running exchange.
func (a *Assistant) Waiting() (Waiting, error) {
	out := Waiting{Answering: a.answering.Load(), Received: []string{}}
	s, err := a.lastSent()
	if err != nil {
		return out, err
	}
	for _, k := range s.Keys {
		out.Received = append(out.Received, k.Key)
	}
	if s.Open && !out.Answering {
		out.Unanswered, out.Started = s.ID, s.Unsure || len(s.Ran) > 0
	}
	return out, nil
}

// Send logs the user's message and gets the reply.
func (a *Assistant) Send(ctx context.Context, content string) (Exchange, error) {
	return a.SendOnce(ctx, "", content)
}

// SendOnce is Send for a message that may have arrived before, under the same
// key. It is then not logged again, and only answered if it was not yet.
func (a *Assistant) SendOnce(ctx context.Context, key, content string) (out Exchange, err error) {
	defer a.begin()()
	s, err := a.lastSent()
	if err != nil {
		return out, err
	}
	if i := slices.IndexFunc(s.Keys, func(k sentKey) bool { return key != "" && k.Key == key }); i >= 0 {
		if s.Open && s.Keys[i].ID == s.ID {
			return a.again(ctx, s)
		}
		out.User, err = a.sentBefore(s.Keys[i].ID)
		return out, err
	}
	now := a.Now()
	dawn, err := a.morning(now)
	if err != nil {
		return out, err
	}
	user, err := a.Store.Append("user", a.Secrets.Censor(content), now)
	if err != nil {
		return out, err
	}
	s = lastSent{ID: user.ID, Open: true, Keys: s.Keys}
	if key != "" {
		s.Keys = append(s.Keys, sentKey{key, user.ID})
		s.Keys = s.Keys[max(0, len(s.Keys)-keptKeys):]
	}
	return a.exchange(ctx, now, dawn, user, s)
}

// Retry answers the user's last message if that failed.
func (a *Assistant) Retry(ctx context.Context, id string) (out Exchange, err error) {
	defer a.begin()()
	s, err := a.lastSent()
	if err != nil {
		return out, err
	}
	if !s.Open || s.ID != id {
		return out, ErrNoRetry
	}
	return a.again(ctx, s)
}

// begin waits for its turn and returns what ends it.
func (a *Assistant) begin() (end func()) {
	a.mu.Lock()
	a.answering.Store(true)
	return func() {
		a.dropRecords()
		a.answering.Store(false)
		a.mu.Unlock()
	}
}

func (a *Assistant) again(ctx context.Context, s lastSent) (out Exchange, err error) {
	seen, err := a.inView()
	if err != nil {
		return out, err
	}
	i := lastUser(seen)
	if i < 0 || seen[i].ID != s.ID { // it was forgotten
		return out, ErrNoRetry
	}
	now := a.Now()
	dawn, err := a.morning(now)
	if err != nil {
		return out, err
	}
	dawn.text += s.note(now)
	return a.exchange(ctx, now, dawn, seen[i], s)
}

// note tells the model about the attempts before, so that it does nothing twice.
func (s lastSent) note(now time.Time) string {
	text := "An earlier attempt to answer this message failed. It is now " + now.Format(stamp) + ". "
	switch {
	case len(s.Ran) > 0:
		text += "Before it failed you had already used: " + strings.Join(s.Ran, ", ") + ". "
	case s.Unsure:
		text += "You may have done part of what it asks already. "
	default:
		return text + "\n"
	}
	return text + "Look at what is there before you change or add anything, so that nothing is done twice.\n"
}

// exchange answers a message, and keeps whether that went well.
func (a *Assistant) exchange(ctx context.Context, now time.Time, dawn dawn, user store.Message, s lastSent) (out Exchange, err error) {
	out.User = &user
	// If the program stops halfway, nobody can tell how far it got.
	during := s
	during.Unsure = true
	if err := a.keepSent(during); err != nil {
		return out, err
	}
	// A phone that locks its screen drops the connection; finish the reply anyway.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), replyTimeout)
	defer cancel()
	text, by, turn, err := a.reply(ctx, now, dawn, user.ID, &out.Forgot)
	var answer store.Message
	if err == nil {
		answer, err = a.answer(text, by)
	}
	if err != nil {
		if turn != nil {
			s.Ran = slices.Compact(slices.Sorted(slices.Values(slices.Concat(s.Ran, turn.ran))))
		}
		return out, errors.Join(err, a.keepSent(s))
	}
	out.Reply = &answer
	if err := errors.Join(a.keepSent(lastSent{ID: s.ID, Keys: s.Keys}), a.settle(dawn, turn)); err != nil {
		return out, err
	}
	return out, a.tidyIfFull()
}

// sentBefore finds a message that is not long ago, or nil.
func (a *Assistant) sentBefore(id string) (*store.Message, error) {
	all, err := a.Store.Recent("", 200)
	if err != nil {
		return nil, err
	}
	for _, m := range all {
		if m.ID == id {
			return &m, nil
		}
	}
	return nil, nil
}
