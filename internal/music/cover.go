package music

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"tuesdaisy/internal/web"
)

const (
	maxCover  = 5 << 20
	maxCovers = 20 // remembered
	coverWait = 15 * time.Second
	agent     = "Tuesdaisy (+https://github.com/cnf/TuesDaisy)"
)

// ErrNoCover is returned if there is no picture, or none that can be shown.
var ErrNoCover = errors.New("there is no cover")

// pictures are the types that are passed on. SVG is not, as it can hold scripts.
var pictures = []string{"image/jpeg", "image/png", "image/webp", "image/gif"}

// Cover is the picture with what is playing.
type Cover struct {
	Type string
	Data []byte
}

type covers struct {
	mu   sync.Mutex
	kept map[string]Cover // by key
}

// coverKey stands for the address of a picture, which the page does not get.
func coverKey(address string) string {
	if address == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(address))
	return hex.EncodeToString(sum[:16])
}

// Cover returns the picture of something that was last seen to play, by the key
// that Playing gave with it.
func (c *Client) Cover(ctx context.Context, key string) (Cover, error) {
	c.art.mu.Lock()
	old, ok := c.art.kept[key]
	c.art.mu.Unlock()
	if ok {
		return old, nil
	}
	address := c.artOf(key)
	if address == "" {
		return Cover{}, ErrNoCover
	}
	got, err := c.picture(ctx, address)
	if err != nil {
		return Cover{}, err
	}
	c.art.mu.Lock()
	defer c.art.mu.Unlock()
	if c.art.kept == nil || len(c.art.kept) >= maxCovers {
		c.art.kept = map[string]Cover{}
	}
	c.art.kept[key] = got
	return got, nil
}

func (c *Client) artOf(key string) string {
	c.seen.mu.Lock()
	defer c.seen.mu.Unlock()
	i := slices.IndexFunc(c.seen.players, func(p Player) bool { return p.Cover != "" && p.Cover == key })
	if i < 0 {
		return ""
	}
	return c.seen.players[i].art
}

var proxied = regexp.MustCompile(`/imageproxy(/[0-9a-fA-F]{64}/?)?$`)

// picture gets a cover. The server names its own pictures by an address that may
// only work at its home, so those are asked of the address that was typed in. All
// others have to be on the public internet. The token goes along with neither.
func (c *Client) picture(ctx context.Context, address string) (Cover, error) {
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return Cover{}, ErrNoCover
	}
	from := &http.Client{Transport: web.Public()}
	if at := proxied.FindString(u.Path); at != "" {
		address = strings.TrimSuffix(c.api, "/api") + at + "?" + u.RawQuery
		from = &c.http
	}
	ctx, cancel := context.WithTimeout(ctx, coverWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return Cover{}, ErrNoCover
	}
	req.Header.Set("User-Agent", agent)
	res, err := from.Do(req)
	if err != nil {
		return Cover{}, ErrNoCover
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxCover+1))
	// By what is in it, not by what the server calls it.
	kind := http.DetectContentType(data)
	if err != nil || res.StatusCode != http.StatusOK || len(data) > maxCover || !slices.Contains(pictures, kind) {
		return Cover{}, ErrNoCover
	}
	return Cover{Type: kind, Data: data}, nil
}
