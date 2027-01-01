package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"tuesdaisy/internal/alexandria"
	"tuesdaisy/internal/store"
)

const (
	maxDataFinds = 6 // per exchange
	maxDataRuns  = 8
	dataChars    = 20000 // of an answer shown to the model
	maxOptions   = 4000
	aboutChars   = 200    // of the description of an input
	dataKind     = "data" // of the turn that follows a tap
	dataSpent    = "data_spent"
)

var dataTools = []json.RawMessage{
	tool("data_find", "Find sources of data for a question: company registers and public records, events, shops and reviews, prices, places to stay, research papers, filings and much more. Free. Shows what each source takes and what it costs in credits.",
		`"query":{"type":"string","description":"the kind of data needed, and the country if that matters"}`, `"query"`),
	tool("data_run", "Get data from a source that data_find showed. Costs credits. Keep the user's private details out of it.",
		`"provider":{"type":"string"},"capability":{"type":"string"},"options":{"type":"object","description":"the inputs, as data_find showed them"}`, `"provider","capability","options"`),
}

// spending is how many credits have gone, for the limits.
type spending struct {
	Day, Month   string
	Today, Total int // on that day, and in that month
}

// dataRights tells the model when to use the library.
func (a *Assistant) dataRights() string {
	if a.Data == nil {
		return ""
	}
	return "\nFor what the web answers badly, there are sources of structured data: see data_find and data_run. Search the web first, unless the question clearly asks for such data (records, listings, places such as restaurants and shops, events, prices, papers). " +
		"Your own tools for calendars, mail, flights and trains go first. Take a source that has what the answer needs, and the cheapest of those: for places to go to, one with address, opening hours, phone and website, not just ratings. Name the provider and the credits it cost in your answer. Offer several results with show_results rather than in a table, and with compare when they ask which of a few is best; look up on the web what the data lacks."
}

// mayUseData keeps the library to questions that the user asks.
func (a *Assistant) mayUseData(t *turn) error {
	if a.Data == nil {
		return errors.New("the data library is not set up")
	}
	if t.unattended {
		return errors.New("the data library is only for what the user asks in the chat")
	}
	return nil
}

func (a *Assistant) findData(ctx context.Context, t *turn, query string) (string, error) {
	if err := a.mayUseData(t); err != nil {
		return "", err
	}
	if t.dataFinds++; t.dataFinds > maxDataFinds {
		return "", fmt.Errorf("at most %d lookups per message", maxDataFinds)
	}
	if query = strings.Join(strings.Fields(query), " "); query == "" {
		return "", errors.New("say in query what data is needed")
	}
	// Providers write these texts themselves.
	t.readWeb, t.foreign = true, true
	found, err := a.Data.Find(ctx, query)
	if err != nil {
		return "", err
	}
	if len(found) == 0 {
		return "nothing found", nil
	}
	var b strings.Builder
	for _, one := range found {
		fmt.Fprintf(&b, "- provider %s, capability %s (%s): %s\n", one.Provider, one.Capability, cost(one), shorten(one.Description))
		for _, in := range one.Inputs {
			b.WriteString("  - " + inputLine(in) + "\n")
		}
	}
	return fromWeb(b.String()), nil
}

func inputLine(in alexandria.Input) string {
	text := in.Name + " (" + in.Type
	if in.Required {
		text += ", required"
	}
	if in.Default != nil {
		text += fmt.Sprintf(", default %v", in.Default)
	}
	text += ")"
	if len(in.OneOf) > 0 {
		text += fmt.Sprintf(" one of %v", in.OneOf)
	}
	return text + ": " + shorten(in.About)
}

func shorten(text string) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) > aboutChars {
		return string(runes[:aboutChars]) + "\u2026"
	}
	return string(runes)
}

func cost(t alexandria.Tool) string {
	switch {
	case t.Unpriced:
		return "price unknown"
	case t.PerRecord:
		return fmt.Sprintf("%d credits for each result", t.Credits)
	case t.Credits == 0:
		return "free"
	}
	return fmt.Sprintf("%d credits", t.Credits)
}

// cleanOptions takes the inputs as an object, or as one written out in a string.
func cleanOptions(raw json.RawMessage) (json.RawMessage, error) {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		raw = json.RawMessage(text)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return json.RawMessage("{}"), nil
	}
	var fields map[string]any
	var b bytes.Buffer
	if json.Unmarshal(raw, &fields) != nil || fields == nil || json.Compact(&b, raw) != nil || b.Len() > maxOptions {
		return nil, errors.New("options must be a JSON object with the inputs that data_find showed")
	}
	return b.Bytes(), nil
}

func (a *Assistant) runData(ctx context.Context, t *turn, in input) (string, error) {
	if err := a.mayUseData(t); err != nil {
		return "", err
	}
	if t.dataRuns++; t.dataRuns > maxDataRuns {
		return "", fmt.Errorf("at most %d requests for data per message", maxDataRuns)
	}
	options, err := cleanOptions(in.Options)
	if err != nil {
		return "", err
	}
	t.readWeb, t.foreign = true, true // an error can hold text from outside as well
	source, err := a.Data.Tool(ctx, in.Provider, in.Capability)
	if err != nil {
		return "", err
	}
	call := store.DataCall{Provider: source.Provider, Capability: source.Capability, Options: options, Credits: source.Credits, PerRecord: source.PerRecord, Unpriced: source.Unpriced}
	why, err := a.dataNeedsTap(source)
	if err != nil {
		return "", err
	}
	if why != "" {
		return a.proposeData(t, call, source, why)
	}
	got, err := a.callData(ctx, store.NewID("d"), t.current, call)
	if err != nil {
		return "", err
	}
	return a.showData(t, call, got)
}

// dataNeedsTap says why a call needs the user's approval, or "".
func (a *Assistant) dataNeedsTap(source alexandria.Tool) (string, error) {
	spent, err := a.dataSpending()
	if err != nil {
		return "", err
	}
	switch {
	case source.Unpriced:
		return "the price is not known", nil
	case source.PerRecord && source.Credits > 0:
		return "the price depends on the number of results", nil
	case source.Credits == 0:
		return "", nil
	case source.Credits > a.Data.AskAbove:
		return fmt.Sprintf("it costs more than %d credits", a.Data.AskAbove), nil
	case spent.Today+source.Credits > a.Data.Daily:
		return fmt.Sprintf("it goes over the limit for today, %d of %d credits used", spent.Today, a.Data.Daily), nil
	case spent.Total+source.Credits > a.Data.Monthly:
		return fmt.Sprintf("it goes over the limit for this month, %d of %d credits used", spent.Total, a.Data.Monthly), nil
	}
	return "", nil
}

func (a *Assistant) proposeData(t *turn, call store.DataCall, source alexandria.Tool, why string) (string, error) {
	plan := alteration{change: store.Change{Data: &call}, text: fmt.Sprintf("Get data: %s from %s, %s\nYour tap is needed because %s.\nAsked for: %s", call.Capability, call.Provider, cost(source), why, call.Options)}
	// The user is there and has asked, so having rejected it before does not count.
	p, again, err := a.record(&turn{current: t.current}, plan)
	if err != nil {
		return "", err
	}
	if again {
		return alreadyProposed(p.ID), nil
	}
	t.proposed++
	return "not run yet, as " + why + ". " + waits(p.ID) + " Once they do, you get the data and answer by yourself.", nil
}

func (a *Assistant) dataSpending() (s spending, err error) {
	p := a.purse()
	text, err := p.Store.State(dataSpent)
	if err != nil {
		return s, err
	}
	if text != "" {
		if err := json.Unmarshal([]byte(text), &s); err != nil {
			return s, err
		}
	}
	now := p.Now()
	if day := now.Format(time.DateOnly); s.Day != day {
		s.Day, s.Today = day, 0
	}
	if month := now.Format("2006-01"); s.Month != month {
		s.Month, s.Total = month, 0
	}
	return s, nil
}

func (a *Assistant) countCredits(credits int) error {
	p := a.purse()
	p.mu.Lock()
	defer p.mu.Unlock()
	s, err := a.dataSpending()
	if err != nil {
		return err
	}
	s.Today, s.Total = s.Today+credits, s.Total+credits
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return p.Store.SetState(dataSpent, string(data))
}

// callData gets the data, counts what it cost and lists it under Links.
func (a *Assistant) callData(ctx context.Context, id, source string, call store.DataCall) (alexandria.Result, error) {
	got, failed := a.Data.Run(ctx, id, call.Provider, call.Capability, call.Options)
	charged := got.Credits
	if failed != nil && !errors.As(failed, new(alexandria.Refusal)) {
		charged = call.Credits // it may have been
	}
	record := store.Fetch{ID: store.NewID("u"), MessageID: source, URL: "alexandria://" + call.Provider + "/" + call.Capability,
		Title: fmt.Sprintf("Data from %s (%d credits)", call.Provider, charged), At: a.Now().UTC().Truncate(time.Millisecond)}
	if failed != nil {
		record.Error = failed.Error()
	}
	_, err := a.Store.PutFetch(record)
	if err = errors.Join(a.countCredits(charged), err); failed == nil && err != nil {
		log.Printf("data: %v", err) // it is paid for, so it is shown
	}
	return got, failed
}

// showData is what the model gets to see. Links in it can be opened, but not
// one that was in the request: that could carry something out.
func (a *Assistant) showData(t *turn, call store.DataCall, got alexandria.Result) (string, error) {
	answer := alexandria.Decode(got.Data)
	a.keepRecords(answer, call.Provider)
	text := alexandria.Fit(answer, dataChars)
	if a.found == nil {
		a.found = map[string]bool{}
	}
	sent := map[string]bool{}
	for _, one := range addresses(string(call.Options)) {
		sent[one] = true
	}
	for _, one := range addresses(text) {
		if !sent[one] {
			a.found[one] = true
			t.web = append(t.web, one)
		}
	}
	spent, err := a.dataSpending()
	if err != nil {
		return "", err
	}
	if text == "" {
		text = "(no data)"
	}
	return fmt.Sprintf("%s\nFrom %s, for %d credits. Used today: %d of %d, this month: %d of %d.", fromWeb(text), call.Provider, got.Credits, spent.Today, a.Data.Daily, spent.Total, a.Data.Monthly), nil
}

// approveData runs a call that the user has approved, and then has the model
// answer. The id keeps a second tap from being charged again.
func (a *Assistant) approveData(p store.Proposal, call store.DataCall) error {
	if a.Data == nil {
		return fmt.Errorf("%w: the data library is not set up", ErrNotReached)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	now, err := a.Data.Tool(ctx, call.Provider, call.Capability)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNotReached, err)
	}
	if now.Credits > call.Credits || now.PerRecord != call.PerRecord || now.Unpriced != call.Unpriced {
		return errors.Join(ErrOutdated, a.Store.Outdate(p.ID, a.Now()))
	}
	got, err := a.callData(ctx, p.ID, p.Source, call)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNotReached, err)
	}
	if _, err := a.Store.Approve(p.ID, store.Change{}, a.Now()); err != nil {
		return err
	}
	a.bg.Go(func() { a.answerWith(p, call, got) })
	return nil
}

// answerWith has the model go on with data that came after a tap. Like a check
// it gets no more rights than after reading the web.
func (a *Assistant) answerWith(p store.Proposal, call store.DataCall, got alexandria.Result) {
	a.mu.Lock()
	defer a.mu.Unlock()
	defer a.dropRecords()
	ctx := context.Background()
	shown, err := a.showData(&turn{}, call, got)
	if err != nil {
		log.Printf("data: %v", err)
		return
	}
	due := store.Trigger{Kind: dataKind, Source: p.Source, Depth: maxDepth,
		Text: "The user has approved your request for data (" + call.Provider + "/" + call.Capability + "). Answer what they asked with it:\n" + shown}
	var text, by string
	for range 2 {
		a.list = nil
		if text, by, err = a.check(ctx, due, a.Now()); err == nil {
			break
		}
		log.Printf("data: %v", err)
	}
	if err != nil {
		a.list = nil
		text = "I got the data from " + call.Provider + ", but the model did not answer. Ask me again."
	}
	sent, err := a.answer(text, by)
	if err != nil {
		log.Printf("data: %v", err)
		return
	}
	if a.Notify != nil {
		a.Notify(ctx, sent.Content)
	}
}
