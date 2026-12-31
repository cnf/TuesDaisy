package tailnet

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tailscale.com/net/netns"
	"tailscale.com/tailcfg"
	"tailscale.com/tsnet"
	"tailscale.com/tstest/integration"
	"tailscale.com/tstest/integration/testcontrol"
	"tailscale.com/types/logger"
)

// control is a tailnet on this machine only.
func control(t *testing.T, domain string, sameUser bool) string {
	t.Helper()
	netns.SetEnabled(false)
	t.Cleanup(func() { netns.SetEnabled(true) })
	c := &testcontrol.Server{
		DERPMap:          integration.RunDERPAndSTUN(t, logger.Discard, "127.0.0.1"),
		DNSConfig:        &tailcfg.DNSConfig{Proxied: true},
		MagicDNSDomain:   domain,
		AllNodesSameUser: sameUser,
		Logf:             logger.Discard,
	}
	c.HTTPTestServer = httptest.NewUnstartedServer(c)
	c.HTTPTestServer.Start()
	t.Cleanup(c.HTTPTestServer.Close)
	return c.HTTPTestServer.URL
}

func node(t *testing.T, url string) *Node {
	t.Helper()
	n := New("daisy", filepath.Join(t.TempDir(), "tailscale"))
	n.server.ControlURL, n.server.UserLogf = url, logger.Discard
	return n
}

func TestServe(t *testing.T) {
	t.Run("owner", func(t *testing.T) { serve(t, true, http.StatusOK, "hello user-123@") })
	t.Run("someone else", func(t *testing.T) { serve(t, false, http.StatusForbidden, "This Daisy is not yours") })
}

func serve(t *testing.T, sameUser bool, status int, want string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	url := control(t, "example.ts.net", sameUser)
	n := node(t, url)
	stub := httptest.NewTLSServer(nil)
	defer stub.Close()
	joined := make(chan bool, 1)
	n.Joined = func() { joined <- JoinedBefore(n.server.Dir) }
	if JoinedBefore(n.server.Dir) {
		t.Fatal("joined before it started")
	}
	n.cert = func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return &stub.TLS.Certificates[0], nil }
	srv := &http.Server{ReadHeaderTimeout: time.Second}
	pick := func(c Caller) http.Handler {
		if !c.Owner {
			return nil
		}
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, "hello ", c.Login) })
	}
	served := make(chan error, 1)
	go func() { served <- n.Serve(ctx, srv, pick) }()

	phone := &tsnet.Server{Hostname: "phone", Dir: t.TempDir(), ControlURL: url, UserLogf: logger.Discard}
	if _, err := phone.Up(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = phone.Close() }()
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // the stub's certificate has another name
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return phone.Dial(ctx, network, "daisy:443")
		},
	}}
	var got string
	var code int
	for got == "" && ctx.Err() == nil {
		res, err := client.Get("https://daisy.example.ts.net/")
		if err != nil {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		got, code = string(body), res.StatusCode
	}
	if code != status || !strings.HasPrefix(got, want) {
		t.Fatalf("%d %q", code, got)
	}
	if !<-joined {
		t.Fatal("it is not kept that this has worked")
	}
	client.CloseIdleConnections()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-served; err != nil {
		t.Fatal(err)
	}
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestServeNeedsHTTPS(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	n := node(t, control(t, "", true))
	_, _, err := n.listen(ctx)
	if err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatal(err)
	}
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestStopWhileWaiting(t *testing.T) {
	n := node(t, "http://127.0.0.1:9") // nothing there
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := n.Serve(ctx, &http.Server{ReadHeaderTimeout: time.Second}, nil); err != nil {
		t.Fatal(err)
	}
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestOnce(t *testing.T) {
	var got []string
	logf := once(func(format string, args ...any) { got = append(got, fmt.Sprintf(format, args...)) })
	for range 3 {
		logf("go to: %s", "https://login/a")
	}
	logf("go to: %s", "https://login/b")
	if len(got) != 2 || got[0] != "tailscale: go to: https://login/a" {
		t.Fatal(got)
	}
}
