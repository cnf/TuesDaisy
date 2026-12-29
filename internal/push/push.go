// Package push sends web push notifications to subscribed devices. Their text is
// encrypted for the device; the browser's push service only carries it.
package push

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"tuesdaisy/internal/store"
)

const (
	keepFor   = 24 * 60 * 60 // seconds a push service holds an undelivered message
	sendLimit = 15 * time.Second
	bodyRunes = 300
)

type keys struct {
	Private string `json:"private"`
	Public  string `json:"public"`
}

// Sender notifies every subscribed device.
type Sender struct {
	Store   *store.Store
	Contact string       // an address or URL push services may use to reach the operator
	Client  *http.Client // nil means the default; set by tests
	keys    keys
}

// New loads the server's key pair from path, creating it on first use. Devices
// subscribe to that key, so losing the file means subscribing again.
func New(path, contact string, db *store.Store) (*Sender, error) {
	s := &Sender{Store: db, Contact: contact}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		if s.keys.Private, s.keys.Public, err = webpush.GenerateVAPIDKeys(); err != nil {
			return nil, err
		}
		if data, err = json.Marshal(s.keys); err != nil {
			return nil, err
		}
		return s, os.WriteFile(path, data, 0o600)
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &s.keys); err != nil || s.keys.Private == "" || s.keys.Public == "" {
		return nil, fmt.Errorf("%s is not a key file", path)
	}
	return s, nil
}

// PublicKey is what a browser subscribes with.
func (s *Sender) PublicKey() string { return s.keys.Public }

// Subscribe adds a device.
func (s *Sender) Subscribe(sub store.Subscription) error {
	u, err := url.Parse(sub.Endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || sub.P256dh == "" || sub.Auth == "" {
		return errors.New("not a push subscription")
	}
	return s.Store.Subscribe(sub)
}

// Send notifies all devices. Ones the push service no longer knows are dropped.
func (s *Sender) Send(ctx context.Context, title, text string) error {
	subs, err := s.Store.Subscriptions()
	if err != nil {
		return err
	}
	return s.SendTo(ctx, title, text, subs...)
}

// SendTo notifies the given devices only.
func (s *Sender) SendTo(ctx context.Context, title, text string, subs ...store.Subscription) error {
	if runes := []rune(text); len(runes) > bodyRunes {
		text = string(runes[:bodyRunes]) + "…"
	}
	body, err := json.Marshal(map[string]string{"title": title, "body": text})
	if err != nil {
		return err
	}
	var failed []error
	for _, sub := range subs {
		if err := s.send(ctx, sub, body); err != nil {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

func (s *Sender) send(ctx context.Context, sub store.Subscription, body []byte) error {
	ctx, cancel := context.WithTimeout(ctx, sendLimit)
	defer cancel()
	options := &webpush.Options{
		Subscriber: s.Contact, VAPIDPublicKey: s.keys.Public, VAPIDPrivateKey: s.keys.Private,
		TTL: keepFor, Urgency: webpush.UrgencyHigh,
	}
	if s.Client != nil {
		options.HTTPClient = s.Client
	}
	res, err := webpush.SendNotificationWithContext(ctx, body,
		&webpush.Subscription{Endpoint: sub.Endpoint, Keys: webpush.Keys{P256dh: sub.P256dh, Auth: sub.Auth}}, options)
	// The endpoint is a secret, so errors name the host only.
	host := "push service"
	if u, perr := url.Parse(sub.Endpoint); perr == nil {
		host = u.Host
	}
	if err != nil {
		var withURL *url.Error
		if errors.As(err, &withURL) {
			err = withURL.Err
		}
		return fmt.Errorf("%s: %w", host, err)
	}
	closed := res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return errors.Join(closed, s.Store.Unsubscribe(sub.Endpoint))
	case res.StatusCode >= http.StatusMultipleChoices:
		return fmt.Errorf("%s answered %s", host, res.Status)
	}
	return closed
}
