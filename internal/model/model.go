// Package model talks to an OpenAI-compatible chat completions API (Arbiter).
package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Message is one turn sent to or received from the model.
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	// Raw is the reply as received. It is sent back unchanged, because some
	// providers need their own extra fields returned with tool calls.
	Raw json.RawMessage `json:"-"`
	// Model is the model a reply says it came from; a router may pick another
	// one than was asked for.
	Model string `json:"-"`
}

// MarshalJSON sends Raw when there is one.
func (m Message) MarshalJSON() ([]byte, error) {
	if m.Raw != nil {
		return m.Raw, nil
	}
	type plain Message
	return json.Marshal(plain(m))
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
}

// ErrEmpty is a reply with neither text nor tool calls.
var ErrEmpty = errors.New("model returned no text")

// Client calls one model.
type Client struct {
	URL   string // API base, ending in /v1
	Model string
	Key   string
	// Session, if set, gives the X-Session-Id of each request.
	Session func() string
	// Transport, if set, carries the requests.
	Transport http.RoundTripper
}

// Reply returns the model's next turn: text or tool calls.
func (c *Client) Reply(ctx context.Context, r Request) (out Message, err error) {
	payload := map[string]any{"model": c.Model, "messages": r.Messages}
	if len(r.Tools) > 0 {
		payload["tools"] = r.Tools
		if r.NoTools {
			payload["tool_choice"] = "none"
		}
	}
	body, err := json.Marshal(payload)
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
		return out, fmt.Errorf("model returned %s: %.300s", res.Status, data)
	}
	var parsed struct {
		Model   string `json:"model"`
		Choices []struct {
			Message json.RawMessage `json:"message"`
		} `json:"choices"`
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
	out.Raw, out.Model = parsed.Choices[0].Message, parsed.Model
	if out.Content == "" && len(out.ToolCalls) == 0 {
		return out, ErrEmpty
	}
	return out, nil
}
