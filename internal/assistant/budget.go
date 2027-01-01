package assistant

import (
	"context"
	"errors"
	"log"
	"time"

	"tuesdaisy/internal/model"
	"tuesdaisy/internal/store"
)

const (
	// UsualTidyAt is when to tidy up, in tokens, if the user has not chosen.
	UsualTidyAt = 200_000
	// MaxTidyAt is the largest share of the model's window that is used. The rest
	// is for the answer and for what is looked up on the way.
	MaxTidyAt = 0.8

	usualWindow   = 128_000 // tokens, if nobody says
	charsPerToken = 4       // about
)

// limit is how many tokens a request may have before it is time to tidy up.
func (a *Assistant) limit() int {
	window := float64(a.window.Load())
	if window == 0 {
		window = usualWindow
	}
	want := a.TidyAt
	switch {
	case want <= 0:
		want = UsualTidyAt
	case want <= 1:
		want *= window
	}
	return int(min(want, MaxTidyAt*window))
}

// budget is how many characters of the log fit in that, beside the instructions,
// notes and tools.
func (a *Assistant) budget() int {
	if a.ContextChars > 0 {
		return a.ContextChars
	}
	limit := a.limit()
	return charsPerToken * max(limit/4, limit-int(a.overhead.Load()))
}

// measure learns how large all but the log is, from a request that had this many
// characters of log in it.
func (a *Assistant) measure(tokens, logged int) {
	if tokens > 0 {
		a.overhead.Store(int64(max(0, tokens-logged/charsPerToken)))
	}
}

// readWindow asks how much the model can take, once a day.
func (a *Assistant) readWindow(ctx context.Context) {
	now := a.Now()
	if a.Window == nil || now.Before(a.windowNext) {
		return
	}
	a.windowNext = now.Add(24 * time.Hour)
	tokens, err := a.Window(ctx)
	if err != nil {
		a.windowNext = now.Add(time.Hour)
		log.Printf("model: cannot tell how much it can take: %v", err)
		return
	}
	if old := a.window.Swap(int64(tokens)); old != int64(tokens) {
		log.Printf("model: it can take %d tokens; tidying up at %d", tokens, a.limit())
	}
}

// reply has the model answer the user. If the conversation turns out to be too
// large, as when a router had to take a smaller model, it is tidied up and asked
// once more, unless something has been done already that would then be done twice.
func (a *Assistant) reply(ctx context.Context, now time.Time, dawn dawn, id string, forgot *Forgotten) (text, by string, t *turn, err error) {
	ask := func() error {
		lines, near := "", map[string]string(nil)
		if dawn.brief {
			lines, near = a.tripLines(ctx, now)
		}
		messages, asked, err := a.prompt(now, nil, dawn.text+lines)
		if err != nil {
			return err
		}
		t = asked
		t.current, t.brief, t.near = id, dawn.brief, near
		text, by, err = a.converse(ctx, messages, t, forgot)
		return err
	}
	if err = ask(); !errors.Is(err, model.ErrWindow) || len(t.ran) > 0 {
		return text, by, t, err
	}
	pending, perr := a.pending()
	if perr != nil {
		return text, by, t, errors.Join(err, perr)
	}
	log.Print("model: the conversation is too large for it; tidying up first")
	done, terr := a.tidy(ctx, "size", older(pending, size(pending)/4))
	if terr != nil || len(done) == 0 {
		return text, by, t, errors.Join(err, terr)
	}
	err = ask()
	return text, by, t, err
}

// older is all but the newest messages, of which it leaves about as many
// characters as keep.
func older(messages []store.Message, keep int) []store.Message {
	from, total := len(messages), 0
	for from > 0 && total+len(messages[from-1].Content) <= keep {
		from--
		total += len(messages[from].Content)
	}
	for from < len(messages) && messages[from].Role != "user" {
		from++
	}
	return messages[:from]
}
