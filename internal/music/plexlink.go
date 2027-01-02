package music

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

// PlexLink is a sign-in with Plex that the user finishes on its own site.
type PlexLink struct {
	Page string // where to do that

	plex *Plex
	id   int64
}

// LinkPlex begins one for the server at an address. The tv is only set by tests.
func LinkPlex(ctx context.Context, address, tv string) (*PlexLink, error) {
	c, err := plexAt(address)
	if err != nil {
		return nil, err
	}
	if tv != "" {
		c.TV = tv
	}
	var got struct {
		ID   int64  `json:"id"`
		Code string `json:"code"`
	}
	if err := c.link(ctx, http.MethodPost, "", url.Values{"strong": {"true"}}, &got); err != nil {
		return nil, err
	}
	if got.ID == 0 || got.Code == "" {
		return nil, errors.New("no sign-in was begun by Plex; try again")
	}
	page := "https://app.plex.tv/auth#?" + url.Values{"clientID": {c.device}, "code": {got.Code}, "context[device][product]": {"Tuesdaisy"}}.Encode()
	return &PlexLink{Page: page, plex: c, id: got.ID}, nil
}

// For reports whether it is for the server at this address.
func (l *PlexLink) For(address string) bool {
	c, err := plexAt(address)
	return err == nil && c.server == l.plex.server
}

// Token returns the token, once the user has signed in.
func (l *PlexLink) Token(ctx context.Context) (string, error) {
	var got struct {
		Token string `json:"authToken"`
	}
	if err := l.plex.link(ctx, http.MethodGet, fmt.Sprintf("/%d", l.id), nil, &got); err != nil {
		return "", err
	}
	if got.Token == "" {
		return "", errors.New("not signed in with Plex yet; finish that on its page first")
	}
	return got.Token, nil
}

func (c *Plex) link(ctx context.Context, method, path string, query url.Values, into any) error {
	status, data, err := c.send(ctx, &c.http, method, c.TV+"/api/v2/pins"+path, query, "", nil)
	switch {
	case err != nil:
		return err
	case status == http.StatusNotFound:
		return errors.New("the sign-in took too long; begin again")
	case status < 200 || status > 299 || json.Unmarshal(data, into) != nil:
		return fmt.Errorf("the answer of Plex was %d", status)
	}
	return nil
}
