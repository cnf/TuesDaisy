package music

import (
	"cmp"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	plexTV      = "https://plex.tv"
	plexLibrary = "/com.plexapp.plugins.library"
	reachWait   = 2 * time.Second // for a player on the same network
	tvWait      = 3 * time.Second
	reachFresh  = time.Minute
	passFresh   = time.Hour // the server takes them for up to 48
)

// Errors of Plex that the caller can do something about.
var (
	ErrPlexUnreachable = errors.New("cannot reach Plex")
	ErrPlexToken       = errors.New("the token was refused by Plex")
	errNoReach         = errors.New("that player cannot be reached; it has to be open, on the same network, and allow remote control")
)

var plexKinds = []string{"track", "album", "artist", "playlist"}

var plexActions = map[string]string{"play": "play", "pause": "pause", "stop": "stop", "next": "skipNext", "previous": "skipPrevious"}

var plexItem = regexp.MustCompile(`^plex-server://(track|album|artist|playlist)/([0-9]+)$`)

// Plex plays the music of a Plex server on the players of its owner.
type Plex struct {
	server, token, device string
	TV                    string // plex.tv; only set by tests
	http                  http.Client
	local                 http.Client // for players; one that sleeps is no problem of the server
	commands              atomic.Int64

	shared

	known  sync.Mutex // guards what follows
	id     string     // of the server
	pass   string     // a token that does not last, for the players
	passed time.Time
	routes map[string]route // by the ID of the player

	asking sync.Mutex   // guards what follows
	listed []plexPlayer // by plex.tv
	nearby []plexPlayer // those, and the ones heard
	hear   func() []plexPlayer
	failed error
	fresh  time.Time // until when that will do
}

// route is where a player was last reached, or nowhere.
type route struct {
	address string
	trusted bool // plex.tv says that the player is at this host
	until   time.Time
}

// NewPlex takes the address of the server and a token of its owner.
func NewPlex(address, token string) (*Plex, error) {
	c, err := plexAt(address)
	if err != nil {
		return nil, err
	}
	if c.token = strings.TrimSpace(token); c.token == "" {
		return nil, errors.New("sign in with Plex first, or enter a token")
	}
	return c, nil
}

func plexAt(address string) (*Plex, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("the address looks like http://192.168.1.10:32400")
	}
	if u.Scheme == "http" && !nearby(u.Hostname()) {
		return nil, errors.New("outside your own network the address must start with https://, as the token goes along")
	}
	c := &Plex{server: u.Scheme + "://" + u.Host + strings.TrimSuffix(u.EscapedPath(), "/"), TV: plexTV, routes: map[string]route{}}
	c.device = "tuesdaisy-" + coverKey(c.server) // the same after a restart
	c.found, c.list, c.fetch = map[string]Item{}, c.Players, c.picture
	c.hear = func() []plexPlayer {
		if c.TV != plexTV {
			return nil // a test
		}
		return heardPlayers()
	}
	for _, one := range []*http.Client{&c.http, &c.local} {
		one.Timeout = timeout
		one.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	return c, nil
}

// Use has another transport carry the requests, but for those to players.
func (c *Plex) Use(t http.RoundTripper) { c.http.Transport = t }

// send makes a request. The errors of the client have the address in them, so they
// are not passed on.
func (c *Plex) send(ctx context.Context, by *http.Client, method, address string, query url.Values, token string, more map[string]string) (int, []byte, error) {
	if len(query) > 0 {
		address += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil {
		return 0, nil, ErrPlexUnreachable
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Plex-Product", "Tuesdaisy")
	req.Header.Set("X-Plex-Device-Name", "Daisy")
	req.Header.Set("X-Plex-Client-Identifier", c.device)
	if token != "" {
		req.Header.Set("X-Plex-Token", token)
	}
	for name, value := range more {
		req.Header.Set(name, value)
	}
	res, err := by.Do(req)
	if err != nil {
		return 0, nil, ErrPlexUnreachable
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return 0, nil, ErrPlexUnreachable
	}
	return res.StatusCode, data, nil
}

// ask has the server, or plex.tv, answer in JSON.
func (c *Plex) ask(ctx context.Context, method, address string, query url.Values, into any) error {
	status, data, err := c.send(ctx, &c.http, method, address, query, c.token, nil)
	switch {
	case err != nil:
		return err
	case status == http.StatusUnauthorized:
		return ErrPlexToken
	case status == http.StatusForbidden:
		return errors.New("not allowed by Plex; the token has to be of the owner of the server")
	case status < 200 || status > 299:
		return fmt.Errorf("the answer of Plex was %d", status)
	}
	if json.Unmarshal(data, into) != nil {
		return errors.New("the server did not answer as Plex does")
	}
	return nil
}

func (c *Plex) identity(ctx context.Context) (string, error) {
	c.known.Lock()
	id := c.id
	c.known.Unlock()
	if id != "" {
		return id, nil
	}
	var got struct {
		MediaContainer struct {
			ID string `json:"machineIdentifier"`
		}
	}
	if err := c.ask(ctx, http.MethodGet, c.server+"/identity", nil, &got); err != nil {
		return "", err
	}
	if id = got.MediaContainer.ID; id == "" {
		return "", errors.New("the server did not answer as Plex does")
	}
	c.known.Lock()
	defer c.known.Unlock()
	c.id = id
	return id, nil
}

// temporary returns a token to give to players, which never get the real one.
func (c *Plex) temporary(ctx context.Context) string {
	c.known.Lock()
	pass, at := c.pass, c.passed
	c.known.Unlock()
	if pass != "" && time.Since(at) < passFresh {
		return pass
	}
	var got struct {
		MediaContainer struct {
			Token string `json:"token"`
		}
	}
	if c.ask(ctx, http.MethodPost, c.server+"/security/token", url.Values{"type": {"delegation"}, "scope": {"all"}}, &got) != nil {
		return ""
	}
	c.known.Lock()
	defer c.known.Unlock()
	c.pass, c.passed = got.MediaContainer.Token, time.Now()
	return c.pass
}

// plexPlayer is a player that is signed in to the account, or was heard on the network.
type plexPlayer struct {
	ID          string `json:"clientIdentifier"`
	Name        string `json:"name"`
	Provides    string `json:"provides"`
	Present     bool   `json:"presence"`
	Connections []struct {
		URI   string `json:"uri"`
		Relay bool   `json:"relay"`
	} `json:"connections"`

	heard []string // addresses that plex.tv does not vouch for
}

// registered looks for players at most once a minute, as an open page asks all the
// time. It may return some with an error.
func (c *Plex) registered(ctx context.Context) ([]plexPlayer, error) {
	c.asking.Lock()
	defer c.asking.Unlock()
	if time.Now().Before(c.fresh) {
		return c.nearby, c.failed
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), tvWait)
	defer cancel()
	heard := make(chan []plexPlayer, 1)
	go func() { heard <- c.hear() }()
	c.listed, c.failed = c.account(ctx)
	c.nearby = withHeard(c.listed, slices.DeleteFunc(append(<-heard, c.clients(ctx)...), func(p plexPlayer) bool { return p.ID == c.device }))
	c.fresh = time.Now().Add(reachFresh)
	return c.nearby, c.failed
}

// account asks plex.tv. If that cannot be reached, what there was will do.
func (c *Plex) account(ctx context.Context) ([]plexPlayer, error) {
	var all []plexPlayer
	err := c.ask(ctx, http.MethodGet, c.TV+"/api/v2/resources", nil, &all)
	if err != nil {
		if c.listed != nil && !errors.Is(err, ErrPlexToken) {
			err = nil
		}
		return c.listed, err
	}
	return slices.DeleteFunc(all, func(p plexPlayer) bool {
		does := strings.Split(p.Provides, ",")
		return p.ID == "" || p.ID == c.device || !slices.Contains(does, "player") || slices.Contains(does, "server")
	}), nil
}

// wanted is registered for when the user wants something of a player. If that
// could not be reached before, it may have been opened since.
func (c *Plex) wanted(ctx context.Context, id string) ([]plexPlayer, error) {
	c.known.Lock()
	lost := c.routes[id].address == ""
	if lost {
		delete(c.routes, id)
	}
	c.known.Unlock()
	if lost {
		c.asking.Lock()
		c.fresh = time.Time{}
		c.asking.Unlock()
	}
	return c.registered(ctx)
}

// plexTrack is something that plays, with the player it is on.
type plexTrack struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	By     string `json:"originalTitle"` // if not by the artist of the album
	Artist string `json:"grandparentTitle"`
	Album  string `json:"parentTitle"`
	Thumb  string `json:"thumb"`
	Front  string `json:"parentThumb"`
	Player struct {
		ID    string `json:"machineIdentifier"`
		Name  string `json:"title"`
		State string `json:"state"`
	}
}

// Players lists the players of the account, and any other that plays music from
// the server now.
func (c *Plex) Players(ctx context.Context) ([]Player, error) {
	var on struct {
		MediaContainer struct{ Metadata []plexTrack }
	}
	if err := c.ask(ctx, http.MethodGet, c.server+"/status/sessions", nil, &on); err != nil {
		return nil, err
	}
	// Without plex.tv there is still what plays, and what was heard.
	all, failed := c.registered(ctx)
	var out []Player
	for _, p := range all {
		one := Player{ID: plexPlayerMark + p.ID, Name: plain(p.Name), State: "idle", Volume: -1}
		if !p.Present {
			one.Offline, one.State = true, "offline"
		}
		out = append(out, one)
	}
	for _, t := range on.MediaContainer.Metadata {
		if t.Type != "track" || t.Player.ID == "" {
			continue
		}
		i := slices.IndexFunc(out, func(p Player) bool { return p.ID == plexPlayerMark+t.Player.ID })
		if i < 0 {
			i, out = len(out), append(out, Player{ID: plexPlayerMark + t.Player.ID, Name: plain(t.Player.Name)})
		}
		p := &out[i]
		p.Offline, p.State, p.Volume = false, "playing", -1
		if t.Player.State == "paused" {
			p.State = "paused"
		}
		p.Title, p.Artist, p.Album = plain(t.Title), plain(cmp.Or(t.By, t.Artist)), plain(t.Album)
		p.art = cmp.Or(t.Front, t.Thumb)
		p.Cover = coverKey(p.art)
		if line, err := c.timeline(ctx, t.Player.ID, all); err == nil && line.Volume != nil {
			p.Volume = *line.Volume
		}
	}
	return out, failed
}

// reach finds the address at which a player answers, and by its own name. It is
// asked without a token, as anything can be at that address.
func (c *Plex) reach(ctx context.Context, id string, all []plexPlayer) (route, error) {
	c.known.Lock()
	old, ok := c.routes[id]
	c.known.Unlock()
	if !ok || time.Now().After(old.until) {
		old = c.find(ctx, id, all)
		old.until = time.Now().Add(reachFresh)
		c.known.Lock()
		c.routes[id] = old
		c.known.Unlock()
	}
	if old.address == "" {
		return route{}, errNoReach
	}
	return old, nil
}

func (c *Plex) find(ctx context.Context, id string, all []plexPlayer) route {
	i := slices.IndexFunc(all, func(p plexPlayer) bool { return p.ID == id })
	if i < 0 {
		return route{}
	}
	ctx, cancel := context.WithTimeout(ctx, reachWait)
	defer cancel()
	var tries, hosts []string
	for _, at := range all[i].Connections {
		if u, err := url.Parse(at.URI); err == nil && !at.Relay {
			tries, hosts = append(tries, at.URI), append(hosts, u.Hostname())
		}
	}
	for _, at := range append(tries, all[i].heard...) {
		u, err := url.Parse(at)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !nearby(u.Hostname()) {
			continue
		}
		address := u.Scheme + "://" + u.Host
		status, data, err := c.send(ctx, &c.local, http.MethodGet, address+"/resources", nil, "", map[string]string{"Accept": "application/xml"})
		var got struct {
			Player struct {
				ID string `xml:"machineIdentifier,attr"`
			}
		}
		if err == nil && status == http.StatusOK && xml.Unmarshal(data, &got) == nil && got.Player.ID == id {
			return route{address: address, trusted: slices.Contains(hosts, u.Hostname())}
		}
	}
	return route{}
}

// errDeclined is for a player that answered, but does not do that.
var errDeclined = errors.New("the player did not accept that")

// command has a player do something. It is sent once, as a second time could skip
// two tracks.
func (c *Plex) command(ctx context.Context, id, name string, query url.Values, all []plexPlayer) ([]byte, error) {
	at, err := c.reach(ctx, id, all)
	if err != nil {
		return nil, err
	}
	if query == nil {
		query = url.Values{}
	}
	if !query.Has("type") {
		query.Set("type", "music")
	}
	query.Set("commandID", strconv.FormatInt(c.commands.Add(1), 10))
	// Anything can answer a broadcast, so a token only goes where plex.tv says.
	pass := ""
	if at.trusted {
		pass = c.temporary(ctx)
	}
	status, data, err := c.send(ctx, &c.local, http.MethodGet, at.address+"/player/"+name, query, pass,
		map[string]string{"Accept": "application/xml", "X-Plex-Target-Client-Identifier": id})
	if err != nil {
		c.known.Lock()
		delete(c.routes, id)
		c.known.Unlock()
		return nil, errNoReach
	}
	if status < 200 || status > 299 {
		return nil, errDeclined
	}
	return data, nil
}

// do is command for a player that still has to be looked up.
func (c *Plex) do(ctx context.Context, id, name string, query url.Values) error {
	all, err := c.wanted(ctx, id)
	if err != nil && len(all) == 0 {
		return err
	}
	_, err = c.command(ctx, id, name, query, all)
	return err
}

type plexTimeline struct {
	Type   string `xml:"type,attr"`
	State  string `xml:"state,attr"`
	Queue  string `xml:"playQueueID,attr"`
	Volume *int   `xml:"volume,attr"`
}

// timeline is what a player itself says about its music.
func (c *Plex) timeline(ctx context.Context, id string, all []plexPlayer) (plexTimeline, error) {
	data, err := c.command(ctx, id, "timeline/poll", url.Values{"wait": {"0"}}, all)
	if err != nil {
		return plexTimeline{}, err
	}
	var got struct {
		Timeline []plexTimeline
	}
	if xml.Unmarshal(data, &got) != nil {
		return plexTimeline{}, errDeclined
	}
	for _, one := range got.Timeline {
		if one.Type == "music" {
			return one, nil
		}
	}
	return plexTimeline{}, errDeclined
}

// Search looks through the library. Without kinds it looks for all it has.
func (c *Plex) Search(ctx context.Context, query string, kinds ...string) ([]Item, error) {
	if len(kinds) == 0 {
		kinds = plexKinds
	}
	var got struct {
		MediaContainer struct {
			Hub []struct {
				Metadata []struct {
					Key    string `json:"ratingKey"`
					Type   string `json:"type"`
					Title  string `json:"title"`
					By     string `json:"originalTitle"`
					Parent string `json:"parentTitle"`
					Artist string `json:"grandparentTitle"`
					Holds  string `json:"playlistType"`
				}
			}
		}
	}
	if err := c.ask(ctx, http.MethodGet, c.server+"/hubs/search", url.Values{"query": {query}, "limit": {strconv.Itoa(perKind)}}, &got); err != nil {
		return nil, err
	}
	var out []Item
	for _, hub := range got.MediaContainer.Hub {
		for _, e := range hub.Metadata {
			one := Item{URI: plexItemMark + e.Type + "/" + e.Key, Kind: e.Type, Name: plain(e.Title)}
			if !slices.Contains(kinds, e.Type) || !plexItem.MatchString(one.URI) || (e.Type == "playlist" && e.Holds != "audio") {
				continue
			}
			switch e.Type {
			case "track":
				one.Artist = plain(cmp.Or(e.By, e.Artist))
			case "album":
				one.Artist = plain(e.Parent)
			}
			if !slices.Contains(out, one) {
				out = append(out, one)
			}
		}
	}
	c.remember(out)
	return out, nil
}

// Play plays an item on a player. When is "next" or "add" to put it in the queue,
// or empty for now.
func (c *Plex) Play(ctx context.Context, player, uri, when string) error {
	if !slices.Contains([]string{"", "next", "add"}, when) {
		return errors.New("when is next or add, or left out for now")
	}
	player = strings.TrimPrefix(player, plexPlayerMark)
	parts := plexItem.FindStringSubmatch(uri)
	if parts == nil {
		return ErrNotFound
	}
	id, err := c.identity(ctx)
	if err != nil {
		return err
	}
	all, err := c.wanted(ctx, player)
	if err != nil && len(all) == 0 {
		return err
	}
	what := url.Values{}
	if parts[1] == "playlist" {
		what.Set("playlistID", parts[2])
	} else {
		what.Set("uri", "server://"+id+plexLibrary+"/library/metadata/"+parts[2])
	}
	if when != "" {
		return c.queue(ctx, player, when, what, all)
	}
	return c.start(ctx, player, id, what, all)
}

// queue adds to what the player has already.
func (c *Plex) queue(ctx context.Context, player, when string, what url.Values, all []plexPlayer) error {
	line, err := c.timeline(ctx, player, all)
	if err != nil {
		return err
	}
	if _, err := strconv.ParseUint(line.Queue, 10, 64); err != nil || line.State == "stopped" {
		return errors.New("nothing is playing there to add it to; play it now instead")
	}
	if when == "next" {
		what.Set("next", "1")
	}
	if err := c.ask(ctx, http.MethodPut, c.server+"/playQueues/"+line.Queue, what, &struct{}{}); err != nil {
		return err
	}
	_, err = c.command(ctx, player, "playback/refreshPlayQueue", url.Values{"playQueueID": {line.Queue}}, all)
	return err
}

// start makes a queue on the server and hands it to the player.
func (c *Plex) start(ctx context.Context, player, id string, what url.Values, all []plexPlayer) error {
	// Not for nothing, if the player is not there.
	at, err := c.reach(ctx, player, all)
	if err != nil {
		return err
	}
	what.Set("type", "audio")
	var made struct {
		MediaContainer struct {
			ID       int64 `json:"playQueueID"`
			Metadata []struct {
				Key string `json:"key"`
			}
		}
	}
	if err := c.ask(ctx, http.MethodPost, c.server+"/playQueues", what, &made); err != nil {
		return err
	}
	queue := made.MediaContainer
	if queue.ID == 0 || len(queue.Metadata) == 0 {
		return errors.New("there is nothing in it to play")
	}
	u, err := url.Parse(c.server)
	if err != nil {
		return err
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	query := url.Values{"machineIdentifier": {id}, "protocol": {u.Scheme}, "address": {u.Hostname()}, "port": {port}, "offset": {"0"},
		"key": {queue.Metadata[0].Key}, "containerKey": {fmt.Sprintf("/playQueues/%d?window=100&own=1", queue.ID)}}
	if at.trusted {
		if pass := c.temporary(ctx); pass != "" {
			query.Set("token", pass)
		}
	}
	_, err = c.command(ctx, player, "playback/playMedia", query, all)
	return err
}

// Do runs one of Actions on a player.
func (c *Plex) Do(ctx context.Context, player, action string) error {
	name, ok := plexActions[action]
	if !ok {
		return fmt.Errorf("no action %q", action)
	}
	return c.do(ctx, strings.TrimPrefix(player, plexPlayerMark), "playback/"+name, nil)
}

// SetVolume sets how loud a player is.
func (c *Plex) SetVolume(ctx context.Context, p Player, volume int) error {
	if volume < 0 || volume > 100 {
		return errors.New("the volume is 0 to 100")
	}
	return c.do(ctx, strings.TrimPrefix(p.ID, plexPlayerMark), "playback/setParameters", url.Values{"volume": {strconv.Itoa(volume)}})
}

// picture gets a cover, which is always on the server itself.
func (c *Plex) picture(ctx context.Context, path string) (Cover, error) {
	if !strings.HasPrefix(path, "/library/") || strings.ContainsAny(path, "?#\\") || strings.Contains(path, "..") {
		return Cover{}, ErrNoCover
	}
	ctx, cancel := context.WithTimeout(ctx, coverWait)
	defer cancel()
	status, data, err := c.send(ctx, &c.http, http.MethodGet, c.server+path, nil, c.token, map[string]string{"Accept": "image/*"})
	kind := http.DetectContentType(data)
	if err != nil || status != http.StatusOK || len(data) > maxCover || !slices.Contains(pictures, kind) {
		return Cover{}, ErrNoCover
	}
	return Cover{Type: kind, Data: data}, nil
}
