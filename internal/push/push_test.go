package push

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"tuesdaisy/internal/store"
)

func TestSend(t *testing.T) {
	status, got := http.StatusCreated, 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "" && r.Header.Get("Content-Encoding") == "aes128gcm" && len(body) > 0 {
			got++
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	path := filepath.Join(t.TempDir(), "keys.json")
	s, err := New(path, "me@example.com", db)
	if err != nil {
		t.Fatal(err)
	}
	s.Client = srv.Client()
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal(info.Mode(), err)
	}
	if again, err := New(path, "me@example.com", db); err != nil || again.PublicKey() != s.PublicKey() {
		t.Fatal("key changed", err)
	}

	device, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	sub := store.Subscription{Endpoint: srv.URL + "/token", P256dh: enc(device.PublicKey().Bytes()), Auth: enc(make([]byte, 16))}
	if err := s.Subscribe(store.Subscription{Endpoint: "http://plain.test", P256dh: "a", Auth: "b"}); err == nil {
		t.Fatal("plain http accepted")
	}
	for range 2 { // subscribing again must not double up
		if err := s.Subscribe(sub); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Send(context.Background(), "t", "hello"); err != nil || got != 1 {
		t.Fatal(got, err)
	}
	status = http.StatusGone
	if err := s.Send(context.Background(), "t", "hello"); err != nil {
		t.Fatal(err)
	}
	if subs, _ := db.Subscriptions(); len(subs) != 0 {
		t.Fatal("gone device kept", subs)
	}
}
