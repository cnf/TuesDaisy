package google

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	timeout = 20 * time.Second
	maxBody = 20 << 20
	scope   = "https://www.googleapis.com/auth/calendar.events"
)

// auth gets access tokens for a service account.
type auth struct {
	email, keyID, tokenURL string
	scope                  string
	key                    *rsa.PrivateKey

	mu      *sync.Mutex
	token   string
	expires time.Time
}

func parseKey(text string) (out auth, err error) {
	var file struct {
		Type     string `json:"type"`
		Email    string `json:"client_email"`
		KeyID    string `json:"private_key_id"`
		Key      string `json:"private_key"`
		TokenURL string `json:"token_uri"`
	}
	// These errors could quote the key, so they are not passed on.
	if json.Unmarshal([]byte(text), &file) != nil {
		return out, errors.New("the key is not the JSON file that Google gave")
	}
	if file.Type != "service_account" || file.Email == "" || file.TokenURL == "" {
		return out, errors.New("the key is not that of a service account")
	}
	block, _ := pem.Decode([]byte(file.Key))
	if block == nil {
		return out, errors.New("the key file has no usable private key")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, ok := parsed.(*rsa.PrivateKey)
	if err != nil || !ok {
		return out, errors.New("the key file has no usable private key")
	}
	return auth{email: file.Email, keyID: file.KeyID, tokenURL: file.TokenURL, scope: scope, key: key, mu: &sync.Mutex{}}, nil
}

// assertion is a signed statement of who asks for what.
func (a *auth) assertion(now time.Time) (string, error) {
	header, err := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": a.keyID})
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{"iss": a.email, "scope": a.scope, "aud": a.tokenURL, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()})
	if err != nil {
		return "", err
	}
	text := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims)
	sum := sha256.Sum256([]byte(text))
	signature, err := rsa.SignPKCS1v15(rand.Reader, a.key, crypto.SHA256, sum[:])
	return text + "." + base64.RawURLEncoding.EncodeToString(signature), err
}

func (c *Client) accessToken(ctx context.Context) (string, error) {
	a := &c.auth
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	if now.Before(a.expires) {
		return a.token, nil
	}
	signed, err := a.assertion(now)
	if err != nil {
		return "", err
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {signed}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", errors.New("the key file has no usable token address")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var out struct {
		Token   string `json:"access_token"`
		Seconds int    `json:"expires_in"`
	}
	if err := c.do(req, &out); err != nil {
		return "", fmt.Errorf("signing in as the service account: %w", err)
	}
	if out.Token == "" {
		return "", errors.New("signing in as the service account: no token came back")
	}
	a.token, a.expires = out.Token, now.Add(time.Duration(out.Seconds)*time.Second-time.Minute)
	return a.token, nil
}

// refused is an answer other than success.
type refused struct {
	status int
	text   string
}

func (r *refused) Error() string { return r.text }

// status is the HTTP status behind an error, or 0.
func status(err error) int {
	var r *refused
	if errors.As(err, &r) {
		return r.status
	}
	return 0
}

// call does one request on the calendar's events, or on one of them.
func (c *Client) call(ctx context.Context, method, event string, q url.Values, etag string, body, into any) error {
	token, err := c.accessToken(ctx)
	if err != nil {
		return err
	}
	address := c.API + "/calendars/" + url.PathEscape(c.id) + "/events"
	if event != "" {
		address += "/" + url.PathEscape(event)
	}
	var data []byte
	if body != nil {
		if data, err = json.Marshal(body); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, address+"?"+q.Encode(), bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if etag != "" {
		req.Header.Set("If-Match", etag)
	}
	err = c.do(req, into)
	switch status(err) {
	case http.StatusUnauthorized:
		c.auth.mu.Lock()
		c.auth.expires = time.Time{}
		c.auth.mu.Unlock()
	case http.StatusForbidden:
		right := "to make changes"
		if c.auth.scope != scope {
			right = "to see all event details"
		}
		return fmt.Errorf("%w; is the calendar shared with %s, with the right %s, and the Calendar API enabled?", err, c.auth.email, right)
	case http.StatusNotFound:
		return fmt.Errorf("%w; not there, or the calendar is not shared with %s", err, c.auth.email)
	}
	return err
}

func (c *Client) do(req *http.Request, into any) (err error) {
	res, err := c.http.Do(req)
	if err != nil {
		// A url.Error repeats the address, which names the calendar.
		var withURL *url.Error
		if errors.As(err, &withURL) {
			err = withURL.Err
		}
		return err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return &refused{res.StatusCode, "Google answered " + res.Status}
	}
	if into == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(into)
}
