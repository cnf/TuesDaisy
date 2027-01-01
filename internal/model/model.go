// Package model talks to an OpenAI-compatible chat completions API (Arbiter).
package model

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"tuesdaisy/internal/secrets"
)

// Message is one turn sent to or received from the model.
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	// Files go along with Content, for a model that can take them.
	Files []File `json:"-"`
	// Raw is the reply as received. It is sent back unchanged, because some
	// providers need their own extra fields returned with tool calls.
	Raw json.RawMessage `json:"-"`
	// Model is the model a reply says it came from; a router may pick another
	// one than was asked for.
	Model string `json:"-"`
	// Tokens is about how large the request was that this answers.
	Tokens int `json:"-"`
}

// MarshalJSON sends Raw when there is one.
func (m Message) MarshalJSON() ([]byte, error) {
	if m.Raw != nil {
		return m.Raw, nil
	}
	type plain Message
	if len(m.Files) == 0 {
		return json.Marshal(plain(m))
	}
	parts := []any{map[string]any{"type": "text", "text": m.Content}}
	for _, f := range m.Files {
		parts = append(parts, f.part())
	}
	return json.Marshal(map[string]any{"role": m.Role, "content": parts})
}

// ToolCall is a function the model wants run.
type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// Request is one completion.
type Request struct {
	Messages []Message
	Tools    []json.RawMessage
	NoTools  bool // tools are declared but must not be called
	// Effort is how hard to think if the user has not chosen; medium if empty.
	Effort string
}

// ErrEmpty is a reply with neither text nor tool calls.
var ErrEmpty = errors.New("model returned no text")

// Client calls one model.
type Client struct {
	URL   string // API base, ending in /v1
	Model string
	Key   string
	// Effort is how hard the user wants it to think, NoEffort to leave that to the
	// API, or empty for what suits the request.
	Effort string
	// Secrets are kept out of every request. Nil still knows the usual forms.
	Secrets *secrets.Scanner
	// Session, if set, gives the X-Session-Id of each request.
	Session func() string
	// Transport, if set, carries the requests.
	Transport http.RoundTripper

	plain atomic.Bool // the API does not take an effort
}

// NoEffort keeps the effort out of requests.
const NoEffort = "off"

var efforts = []string{NoEffort, "none", "minimal", "low", "medium", "high", "xhigh", "max"}

// CheckEffort reports an error for an effort that is not known. Empty is fine.
func CheckEffort(effort string) error {
	if effort != "" && !slices.Contains(efforts, effort) {
		return fmt.Errorf("must be one of %s, not %q", strings.Join(efforts, ", "), effort)
	}
	return nil
}

// effort is what to send with a request, or "".
func (c *Client) effort(r Request) string {
	effort := cmp.Or(c.Effort, r.Effort, "medium")
	if effort == NoEffort || c.plain.Load() {
		return ""
	}
	return effort
}

// refusal is an answer other than 200.
type refusal struct {
	code         int
	status, body string
}

func (r refusal) Error() string { return fmt.Sprintf("model returned %s: %.300s", r.status, r.body) }

// ErrWindow is a request that is larger than the model can take.
var ErrWindow = errors.New("the conversation is too large for the model")

// Is recognises ErrWindow by what routers and providers say.
func (r refusal) Is(target error) bool {
	if target != ErrWindow || (r.code != http.StatusBadRequest && r.code != http.StatusRequestEntityTooLarge) {
		return false
	}
	body := strings.ToLower(r.body)
	return slices.ContainsFunc([]string{"context_window", "context_length", "context window", "context length", "prompt is too long"},
		func(words string) bool { return strings.Contains(body, words) })
}

// noEffort reports whether an API turned a request down because of the effort.
func noEffort(err error) bool {
	var r refusal
	if !errors.As(err, &r) || (r.code != http.StatusBadRequest && r.code != http.StatusUnprocessableEntity) {
		return false
	}
	body := strings.ToLower(r.body)
	return strings.Contains(body, "effort") || strings.Contains(body, "reasoning")
}

// Reply returns the model's next turn: text or tool calls.
func (c *Client) Reply(ctx context.Context, r Request) (Message, error) {
	effort := c.effort(r)
	out, err := c.send(ctx, r, effort)
	if effort == "" || !noEffort(err) {
		return out, err
	}
	// Not every API or model knows it. Better an answer without than none.
	log.Printf("model: it does not take a reasoning effort of %s; sending none until the next start", effort)
	c.plain.Store(true)
	return c.send(ctx, r, "")
}

// body is a request as the API takes it.
func (c *Client) body(r Request, effort string) ([]byte, error) {
	// Here, as nothing gets to a model any other way. What a model wrote goes back as
	// it came: it can be signed, and holds no secret that it was not shown.
	messages := slices.Clone(r.Messages)
	for i := range messages {
		messages[i].Content = c.Secrets.Censor(messages[i].Content)
	}
	payload := map[string]any{"model": c.Model, "messages": messages}
	if effort != "" {
		payload["reasoning_effort"] = effort
	}
	if len(r.Tools) > 0 {
		payload["tools"] = r.Tools
		if r.NoTools {
			payload["tool_choice"] = "none"
		}
	}
	return json.Marshal(payload)
}

func (c *Client) send(ctx context.Context, r Request, effort string) (out Message, err error) {
	body, err := c.body(r, effort)
	if err != nil {
		return out, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.URL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Session != nil {
		req.Header.Set("X-Session-Id", c.Session())
	}
	if c.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	res, err := (&http.Client{Transport: c.Transport}).Do(req)
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	data, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return out, err
	}
	if res.StatusCode != http.StatusOK {
		return out, refusal{res.StatusCode, res.Status, string(data)}
	}
	if out, err = parse(data); err != nil {
		return out, err
	}
	// Some leave out what was cached, so a count that is far too low is not used.
	if guess := len(body) / 4; out.Tokens < guess/2 {
		out.Tokens = guess
	}
	return out, nil
}

// Window asks how many tokens the model can take. It is 0 if the API does not say.
func (c *Client) Window(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.URL, "/")+"/models", nil)
	if err != nil {
		return 0, err
	}
	if c.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	// Not counted with the requests, as not every API has this.
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("the list of models: %s", res.Status)
	}
	var list struct {
		Data []struct {
			ID            string `json:"id"`
			ContextLength int    `json:"context_length"`
			ContextWindow int    `json:"context_window"`
			MaxInput      int    `json:"max_input_tokens"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(&list); err != nil {
		return 0, fmt.Errorf("the list of models: %w", err)
	}
	for _, m := range list.Data {
		if m.ID == c.Model {
			return max(0, cmp.Or(m.ContextLength, m.ContextWindow, m.MaxInput)), nil
		}
	}
	return 0, nil
}

// parse reads the model's turn from an answer.
func parse(data []byte) (out Message, err error) {
	var parsed struct {
		Model   string `json:"model"`
		Choices []struct {
			Message json.RawMessage `json:"message"`
		} `json:"choices"`
		Usage struct {
			Prompt int `json:"prompt_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return out, fmt.Errorf("model reply: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return out, errors.New("model returned no choices")
	}
	if err := json.Unmarshal(parsed.Choices[0].Message, &out); err != nil {
		return out, fmt.Errorf("model reply: %w", err)
	}
	out.Raw, out.Model, out.Tokens = parsed.Choices[0].Message, parsed.Model, parsed.Usage.Prompt
	if out.Content == "" && len(out.ToolCalls) == 0 {
		return out, ErrEmpty
	}
	return out, nil
}
