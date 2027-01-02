// Package music finds music and plays it on the user's speakers, through their
// Music Assistant server. That has the music services behind it.
package music

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	timeout  = 30 * time.Second // a search asks every music service
	maxBody  = 8 << 20
	maxText  = 120
	perKind  = 5   // results of a search
	maxFound = 500 // items remembered
)

// Errors that the caller can do something about.
var (
	ErrUnreachable = errors.New("cannot reach Music Assistant")
	ErrToken       = errors.New("the token was refused by Music Assistant")
	ErrNotFound    = errors.New("that did not come from a search; search for it first")
)

// Kinds are the kinds of music that can be searched for.
var Kinds = []string{"track", "album", "artist", "playlist", "radio", "podcast", "audiobook"}

// Actions are what can be done to a speaker, besides playing something else.
var Actions = []string{"play", "pause", "stop", "next", "previous"}

// silent are the types of player that make no sound.
var silent = []string{"display", "visualizer", "light", "source", "controller"}

// Player is a speaker, or a group of them.
type Player struct {
	ID, Name             string
	Group                bool
	App                  bool   // a browser or app that plays, while it is open
	Offline              bool   // known, but it cannot be used now
	State                string // playing, paused or idle
	Leader               string // ID of the group or speaker it plays along with, if any
	Volume               int    // 0 to 100, or -1 if it has none
	Title, Artist, Album string // what is on
	Cover                string // the key of its picture, if it has one
	Hidden               bool   // by the user, on the page

	art string // the address of that
}

// Item is something that can be played.
type Item struct {
	URI, Kind, Name, Artist string
}

// Client talks to one server.
type Client struct {
	api, token string
	http       http.Client

	mu    sync.Mutex
	found map[string]Item // by URI; only these can be played

	seen watch
	art  covers
}

// New takes the address of the server, as it is opened in a browser.
func New(address, token string) (*Client, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("the address looks like http://192.168.1.10:8095")
	}
	if u.Scheme == "http" && !nearby(u.Hostname()) {
		return nil, errors.New("outside your own network the address must start with https://, as the token goes along")
	}
	if token = strings.TrimSpace(token); token == "" {
		return nil, errors.New("enter the token")
	}
	c := &Client{api: u.Scheme + "://" + u.Host + strings.TrimSuffix(u.EscapedPath(), "/") + "/api", token: token, found: map[string]Item{}}
	c.http.Timeout = timeout
	// A redirect would take the token somewhere that was not typed in.
	c.http.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return c, nil
}

// Use has another transport carry the requests.
func (c *Client) Use(t http.RoundTripper) { c.http.Transport = t }

var tailscale = netip.MustParsePrefix("100.64.0.0/10")

// nearby reports whether a host is on the user's own network, going by its name.
func nearby(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || tailscale.Contains(ip)
	}
	host = strings.ToLower(host)
	return !strings.Contains(host, ".") || slices.ContainsFunc([]string{".local", ".lan", ".internal", ".home.arpa", ".ts.net"},
		func(end string) bool { return strings.HasSuffix(host, end) })
}

// call runs a command. Without into, its answer is not looked at.
func (c *Client) call(ctx context.Context, command string, args map[string]any, into any) error {
	body, err := json.Marshal(map[string]any{"message_id": "1", "command": command, "args": args})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.api, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	res, err := c.http.Do(req)
	if err != nil {
		return ErrUnreachable // the error itself has the address in it
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return ErrUnreachable
	}
	if res.StatusCode != http.StatusOK {
		return refusal(res.StatusCode, data)
	}
	if into != nil && json.Unmarshal(data, into) != nil {
		return errors.New("the server did not answer as Music Assistant does")
	}
	return nil
}

func refusal(status int, data []byte) error {
	switch status {
	case http.StatusUnauthorized:
		return ErrToken
	case http.StatusForbidden:
		return errors.New("the user of the token may not do that in Music Assistant")
	}
	var why struct {
		Details string `json:"details"`
	}
	if json.Unmarshal(data, &why) == nil && why.Details != "" {
		return fmt.Errorf("not done, says Music Assistant: %s", plain(why.Details))
	}
	return fmt.Errorf("the answer of Music Assistant was %d", status)
}

// plain makes one short line of a text from outside.
func plain(text string) string {
	text = strings.Join(strings.Fields(strings.NewReplacer("<", "(", ">", ")").Replace(text)), " ")
	if runes := []rune(text); len(runes) > maxText {
		text = string(runes[:maxText])
	}
	return text
}

// Players lists the speakers, those that are offline too. Left out are those that
// the user disabled or hid, and what makes no sound.
func (c *Client) Players(ctx context.Context) ([]Player, error) {
	var got []struct {
		ID        string `json:"player_id"`
		Name      string `json:"name"`
		Type      string `json:"type"`
		Available bool   `json:"available"`
		Enabled   *bool  `json:"enabled"`
		Hidden    bool   `json:"hide_in_ui"`
		Private   bool   `json:"private"`
		State     string `json:"playback_state"`
		Volume    *int   `json:"volume_level"`
		Loudest   *int   `json:"group_volume"`
		InGroup   string `json:"active_group"`
		SyncedTo  string `json:"synced_to"`
		Media     *struct {
			Title  string `json:"title"`
			Artist string `json:"artist"`
			Album  string `json:"album"`
			Image  string `json:"image_url"`
		} `json:"current_media"`
	}
	if err := c.call(ctx, "players/all", nil, &got); err != nil {
		return nil, err
	}
	var out []Player
	for _, p := range got {
		// The server hides the player of a browser or app by itself, and calls it private.
		if p.ID == "" || (p.Hidden && !p.Private) || (p.Enabled != nil && !*p.Enabled) || slices.Contains(silent, p.Type) {
			continue
		}
		one := Player{ID: p.ID, Name: plain(p.Name), Group: p.Type == "group", App: p.Private, Offline: !p.Available, State: plain(p.State), Leader: cmp.Or(p.InGroup, p.SyncedTo), Volume: -1}
		if one.Offline {
			one.State = "offline"
			out = append(out, one)
			continue
		}
		volume := p.Volume
		if one.Group {
			volume = p.Loudest
		}
		if volume != nil {
			one.Volume = *volume
		}
		if p.Media != nil && one.State != "idle" {
			one.Title, one.Artist, one.Album = plain(p.Media.Title), plain(p.Media.Artist), plain(p.Media.Album)
			one.art, one.Cover = p.Media.Image, coverKey(p.Media.Image)
		}
		out = append(out, one)
	}
	return out, nil
}

// Search looks in all music services. Without kinds it looks for all.
func (c *Client) Search(ctx context.Context, query string, kinds ...string) ([]Item, error) {
	if len(kinds) == 0 {
		kinds = Kinds
	}
	type entry struct {
		URI      string `json:"uri"`
		Name     string `json:"name"`
		Version  string `json:"version"`
		Playable *bool  `json:"is_playable"`
		Artists  []struct {
			Name string `json:"name"`
		} `json:"artists"`
	}
	var got struct {
		Tracks     []entry `json:"tracks"`
		Albums     []entry `json:"albums"`
		Artists    []entry `json:"artists"`
		Playlists  []entry `json:"playlists"`
		Radio      []entry `json:"radio"`
		Podcasts   []entry `json:"podcasts"`
		Audiobooks []entry `json:"audiobooks"`
	}
	if err := c.call(ctx, "music/search", map[string]any{"search_query": query, "media_types": kinds, "limit": perKind}, &got); err != nil {
		return nil, err
	}
	var out []Item
	for i, list := range [][]entry{got.Tracks, got.Albums, got.Artists, got.Playlists, got.Radio, got.Podcasts, got.Audiobooks} {
		for _, e := range list[:min(len(list), perKind)] {
			if e.URI == "" || strings.ContainsAny(e.URI, " \n<>") || (e.Playable != nil && !*e.Playable) {
				continue
			}
			one := Item{URI: e.URI, Kind: Kinds[i], Name: plain(e.Name)}
			if e.Version != "" {
				one.Name = plain(e.Name + " (" + e.Version + ")")
			}
			var by []string
			for _, a := range e.Artists {
				by = append(by, a.Name)
			}
			one.Artist = plain(strings.Join(by, ", "))
			out = append(out, one)
		}
	}
	c.remember(out)
	return out, nil
}

func (c *Client) remember(items []Item) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.found)+len(items) > maxFound {
		clear(c.found)
	}
	for _, one := range items {
		c.found[one.URI] = one
	}
}

// Found returns an item that a search gave. The server would also play any
// address on the web, which a page could talk the model into.
func (c *Client) Found(uri string) (Item, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	one, ok := c.found[uri]
	if !ok {
		return Item{}, ErrNotFound
	}
	return one, nil
}

// Play plays an item on a speaker. When is "next" or "add" to put it in the
// queue, or empty for now.
func (c *Client) Play(ctx context.Context, player, uri, when string) error {
	if !slices.Contains([]string{"", "next", "add"}, when) {
		return errors.New("when is next or add, or left out for now")
	}
	// A speaker that plays along with others has the queue of the first one.
	var queue *struct {
		ID string `json:"queue_id"`
	}
	if err := c.call(ctx, "player_queues/get_active_queue", map[string]any{"player_id": player}, &queue); err != nil {
		return err
	}
	args := map[string]any{"queue_id": player, "media": uri}
	if queue != nil && queue.ID != "" {
		args["queue_id"] = queue.ID
	}
	if when != "" {
		args["option"] = when
	}
	return c.call(ctx, "player_queues/play_media", args, nil)
}

// Do runs one of Actions on a speaker.
func (c *Client) Do(ctx context.Context, player, action string) error {
	if !slices.Contains(Actions, action) {
		return fmt.Errorf("no action %q", action)
	}
	return c.call(ctx, "players/cmd/"+action, map[string]any{"player_id": player}, nil)
}

// SetVolume sets how loud a speaker is, or all in a group.
func (c *Client) SetVolume(ctx context.Context, p Player, volume int) error {
	if volume < 0 || volume > 100 {
		return errors.New("the volume is 0 to 100")
	}
	command := "players/cmd/volume_set"
	if p.Group {
		command = "players/cmd/group_volume"
	}
	return c.call(ctx, command, map[string]any{"player_id": p.ID, "volume_level": volume}, nil)
}
