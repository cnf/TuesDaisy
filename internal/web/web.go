// Package web looks things up: search through Brave, pages through Firecrawl or
// by itself.
package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

const (
	braveURL  = "https://api.search.brave.com/res/v1/web/search"
	results   = 8
	maxReply  = 8 << 20
	timeLimit = time.Minute
)

// Client searches if Brave is configured, and reads pages itself if Firecrawl is
// not. A nil Client does neither.
type Client struct {
	BraveKey     string
	BraveURL     string // only set by tests
	FirecrawlURL string // base address of the Firecrawl service

	// These carry the requests to each, if set.
	BraveTransport, FirecrawlTransport http.RoundTripper

	check func(netip.Addr) error // what the built-in reader may connect to; only set by tests
}

// Result is one search hit.
type Result struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Description string `json:"description"`
}

// Page is a fetched page as markdown.
type Page struct {
	Title, Text string
}

// CanSearch reports whether search is configured.
func (c *Client) CanSearch() bool { return c != nil && c.BraveKey != "" }

// CanFetch reports whether pages can be read.
func (c *Client) CanFetch() bool { return c != nil }

// Search asks Brave.
func (c *Client) Search(ctx context.Context, query string) ([]Result, error) {
	base := c.BraveURL
	if base == "" {
		base = braveURL
	}
	req, err := http.NewRequest(http.MethodGet, base+"?"+url.Values{"q": {query}, "count": {fmt.Sprint(results)}}.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Subscription-Token", c.BraveKey)
	var out struct {
		Web struct {
			Results []Result `json:"results"`
		} `json:"web"`
	}
	if err := do(ctx, c.BraveTransport, req, &out); err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	strip := strings.NewReplacer("<strong>", "", "</strong>", "")
	for i := range out.Web.Results {
		out.Web.Results[i].Title = strip.Replace(out.Web.Results[i].Title)
		out.Web.Results[i].Description = strip.Replace(out.Web.Results[i].Description)
	}
	return out.Web.Results, nil
}

// Fetch reads one page, through Firecrawl if it is configured.
func (c *Client) Fetch(ctx context.Context, address string) (Page, error) {
	if c.FirecrawlURL == "" {
		page, err := c.read(ctx, address)
		if err != nil {
			return page, fmt.Errorf("fetch: %w", err)
		}
		return page, nil
	}
	body, err := json.Marshal(map[string]any{"url": address, "formats": []string{"markdown"}, "onlyMainContent": true})
	if err != nil {
		return Page{}, err
	}
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(c.FirecrawlURL, "/")+"/v2/scrape", bytes.NewReader(body))
	if err != nil {
		return Page{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	var out struct {
		Success bool   `json:"success"`
		Error   string `json:"error"`
		Data    struct {
			Markdown string `json:"markdown"`
			Metadata struct {
				Title      any `json:"title"`
				StatusCode int `json:"statusCode"`
			} `json:"metadata"`
		} `json:"data"`
	}
	if err := do(ctx, c.FirecrawlTransport, req, &out); err != nil {
		return Page{}, fmt.Errorf("fetch: %w", err)
	}
	title, _ := out.Data.Metadata.Title.(string)
	page := Page{Title: title, Text: out.Data.Markdown}
	switch {
	case !out.Success:
		return page, fmt.Errorf("fetch: %s", out.Error)
	case out.Data.Metadata.StatusCode >= http.StatusBadRequest:
		return page, fmt.Errorf("fetch: the site answered %d", out.Data.Metadata.StatusCode)
	case page.Text == "":
		return page, errors.New("fetch: the page has no text")
	}
	return page, nil
}

func do(ctx context.Context, via http.RoundTripper, req *http.Request, into any) (err error) {
	ctx, cancel := context.WithTimeout(ctx, timeLimit)
	defer cancel()
	res, err := (&http.Client{Transport: via}).Do(req.WithContext(ctx))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxReply))
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %.200s", res.Status, data)
	}
	return json.Unmarshal(data, into)
}
