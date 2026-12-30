// Package alexandria gets data from the providers in Firecrawl's library. It
// sends nothing else to Firecrawl: no searches and no pages to read.
package alexandria

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	service  = "https://api.firecrawl.dev/v2/scrape"
	timeout  = 90 * time.Second
	maxReply = 8 << 20
	found    = 5 // tools per lookup
	priceAge = time.Hour
	library  = "firecrawl" // the provider that runs the library itself
)

var (
	providerID   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,99}$`)
	capabilityID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*(/[A-Za-z0-9][A-Za-z0-9._-]*)*$`)
)

// Refusal is an answer that says no. Nothing was charged.
type Refusal struct{ Reason string }

func (r Refusal) Error() string { return r.Reason }

// Tool is one thing that a provider can be asked.
type Tool struct {
	Provider, Capability, Description string
	Inputs                            []Input
	Credits                           int // the most a call costs, or a record if PerRecord
	PerRecord                         bool
	Unpriced                          bool // the library does not say what it costs
}

// Input is something a tool takes.
type Input struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	About    string `json:"about"`
	Required bool   `json:"required"`
	OneOf    []any  `json:"oneOf"`
	Default  any    `json:"default"`
}

// Result is what a tool gave.
type Result struct {
	Data    json.RawMessage
	Credits int // charged
}

type price struct {
	tool Tool
	at   time.Time
}

// Client asks the library. A nil Client is not set up.
type Client struct {
	Block                    []string // providers that are never used
	AskAbove, Daily, Monthly int      // limits in credits, for the caller to keep

	key, base string
	http      http.Client
	mu        sync.Mutex
	prices    map[string]price
}

// New returns a client. The address is only given by tests.
func New(key, base string) *Client {
	if base == "" {
		base = service
	}
	return &Client{key: key, base: base, prices: map[string]price{}, http: http.Client{Timeout: timeout,
		// The key goes to the service and nowhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Use has another transport carry the requests.
func (c *Client) Use(t http.RoundTripper) {
	if c != nil {
		c.http.Transport = t
	}
}

// allowed keeps out blocked providers and what runs the library itself, such as
// accepting a provider's terms: only the user can do that.
func (c *Client) allowed(provider, capability string) error {
	switch {
	case !providerID.MatchString(provider) || !capabilityID.MatchString(capability):
		return Refusal{"give provider and capability exactly as data_find shows them"}
	case provider == library || strings.HasPrefix(strings.ToLower(capability), "terms/"):
		return Refusal{"that is not a source of data"}
	case slices.Contains(c.Block, provider):
		return Refusal{"the user has blocked " + provider}
	}
	return nil
}

// Find looks for tools by what they are good for. It is free.
func (c *Client) Find(ctx context.Context, query string) ([]Tool, error) {
	return c.lookUp(ctx, map[string]any{"query": query, "level": "tools", "expand": []string{"options"}, "limit": found})
}

// Tool looks up one tool and its price. It is free.
func (c *Client) Tool(ctx context.Context, provider, capability string) (Tool, error) {
	if err := c.allowed(provider, capability); err != nil {
		return Tool{}, err
	}
	c.mu.Lock()
	known, ok := c.prices[provider+"/"+capability]
	c.mu.Unlock()
	if ok && time.Since(known.at) < priceAge {
		return known.tool, nil
	}
	tools, err := c.lookUp(ctx, map[string]any{"providers": []string{provider}, "capabilities": []string{capability}, "level": "tools", "expand": []string{"options"}, "limit": found})
	if err != nil {
		return Tool{}, err
	}
	for _, t := range tools {
		if t.Provider == provider && t.Capability == capability {
			return t, nil
		}
	}
	return Tool{}, Refusal{"there is no such tool; look for one with data_find"}
}

func (c *Client) lookUp(ctx context.Context, options map[string]any) (out []Tool, err error) {
	got, err := c.call(ctx, "", library, "find-tools", options)
	if err != nil {
		return nil, err
	}
	var page struct {
		Items []struct {
			Provider    string          `json:"provider"`
			Capability  string          `json:"capability"`
			Description string          `json:"description"`
			Options     json.RawMessage `json:"options"`
			CreditsCost *int            `json:"creditsCost"`
			PerRecord   bool            `json:"perRecord"`
			Billing     struct {
				MaxCredits int `json:"maxCredits"`
			} `json:"billing"`
		} `json:"items"`
	}
	if err := json.Unmarshal(got.Data, &page); err != nil {
		return nil, errors.New("the library gave an answer that made no sense")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, one := range page.Items {
		if c.allowed(one.Provider, one.Capability) != nil {
			continue
		}
		t := Tool{Provider: one.Provider, Capability: one.Capability, Description: one.Description, PerRecord: one.PerRecord, Unpriced: one.CreditsCost == nil}
		if one.CreditsCost != nil {
			t.Credits = max(*one.CreditsCost, one.Billing.MaxCredits)
		}
		_ = json.Unmarshal(one.Options, &t.Inputs) // without them the description has to do
		c.prices[t.Provider+"/"+t.Capability] = price{t, time.Now()}
		out = append(out, t)
	}
	return out, nil
}

// Run asks a tool, which costs credits. The same id is not charged twice. After
// an error that is no Refusal, it may have been charged.
func (c *Client) Run(ctx context.Context, id, provider, capability string, options json.RawMessage) (Result, error) {
	if err := c.allowed(provider, capability); err != nil {
		return Result{}, err
	}
	return c.call(ctx, id, provider, capability, options)
}

func (c *Client) call(ctx context.Context, id, provider, capability string, options any) (out Result, err error) {
	body, err := json.Marshal(map[string]any{"alexandria": map[string]any{"provider": provider, "capability": capability, "options": options}})
	if err != nil {
		return out, Refusal{"options must be a JSON object"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base, bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Content-Type", "application/json")
	if id != "" {
		req.Header.Set("X-Request-Id", id)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return out, errors.New("the data library could not be reached, or took too long")
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxReply))
	if err != nil {
		return out, errors.New("the answer of Firecrawl broke off")
	}
	if res.StatusCode != http.StatusOK {
		return out, refusal(res.StatusCode, data)
	}
	var in struct {
		Data struct {
			Alexandria []struct {
				CreditsCost int             `json:"creditsCost"`
				Data        json.RawMessage `json:"data"`
				Error       *struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			} `json:"alexandria"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &in); err != nil || len(in.Data.Alexandria) != 1 {
		return out, errors.New("the data library gave an answer that made no sense")
	}
	one := in.Data.Alexandria[0]
	if one.Error != nil {
		return out, Refusal{explain(one.Error.Code, one.Error.Message)}
	}
	return Result{Data: one.Data, Credits: one.CreditsCost}, nil
}

func refusal(status int, body []byte) error {
	switch status {
	case http.StatusUnauthorized:
		return Refusal{"Firecrawl refused the key"}
	case http.StatusPaymentRequired:
		return Refusal{"the Firecrawl account has too few credits; the user can buy more there"}
	case http.StatusTooManyRequests:
		return Refusal{"too many requests in a minute; go on with what you have, or tell the user to ask again in a minute"}
	}
	var in struct {
		Code  string          `json:"code"`
		Error json.RawMessage `json:"error"`
	}
	_ = json.Unmarshal(body, &in)
	var text string
	if json.Unmarshal(in.Error, &text) != nil {
		var inner struct{ Code, Message string }
		_ = json.Unmarshal(in.Error, &inner)
		in.Code, text = inner.Code, inner.Message
	}
	return Refusal{fmt.Sprintf("answered %d: %s", status, explain(in.Code, text))}
}

func explain(code, message string) string {
	if strings.Contains(code+message, "TERMS_REQUIRED") {
		return "this provider has terms that the user must accept first, at https://www.firecrawl.dev/app/settings?tab=data-sources"
	}
	if runes := []rune(message); len(runes) > 300 {
		message = string(runes[:300])
	}
	return strings.TrimSpace(code + " " + message)
}
