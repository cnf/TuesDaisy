// Package tailnet makes the assistant a machine of its own on a Tailscale
// network, with an HTTPS address. It is optional.
package tailnet

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"

	"tailscale.com/envknob"
	"tailscale.com/tsnet"
)

// Node is the assistant's place on the tailnet.
type Node struct {
	server *tsnet.Server
	cert   func(*tls.ClientHelloInfo) (*tls.Certificate, error) // nil means Tailscale's; set by tests
}

// New prepares a machine with the given name. Its login is kept in dir and is a
// secret.
func New(name, dir string) *Node {
	// Tailscale's library sends its logs to the company unless told not to.
	envknob.SetNoLogsNoSupport()
	return &Node{server: &tsnet.Server{Hostname: name, Dir: dir, UserLogf: once(log.Printf)}}
}

// once drops repeats: the login link comes by every few seconds.
func once(logf func(string, ...any)) func(string, ...any) {
	var mu sync.Mutex
	seen := map[string]bool{}
	return func(format string, args ...any) {
		line := fmt.Sprintf(format, args...)
		mu.Lock()
		defer mu.Unlock()
		if !seen[line] {
			seen[line] = true
			logf("tailscale: %s", line)
		}
	}
}

// Serve joins the tailnet, waiting for the login if need be, and serves until
// srv is shut down or ctx ends before it got that far.
func (n *Node) Serve(ctx context.Context, srv *http.Server) error {
	l, err := n.listen(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (n *Node) listen(ctx context.Context) (net.Listener, error) {
	status, err := n.server.Up(ctx)
	if err != nil {
		return nil, err
	}
	if len(status.CertDomains) == 0 {
		return nil, errors.New("enable MagicDNS and HTTPS certificates for the tailnet (https://tailscale.com/s/https), then restart")
	}
	cert := n.cert
	if cert == nil {
		client, err := n.server.LocalClient()
		if err != nil {
			return nil, err
		}
		cert = client.GetCertificate
	}
	l, err := n.server.Listen("tcp", ":443")
	if err != nil {
		return nil, err
	}
	log.Printf("listening on https://%s/", strings.TrimSuffix(status.CertDomains[0], "."))
	return tls.NewListener(l, &tls.Config{GetCertificate: cert, MinVersion: tls.VersionTLS12}), nil
}

// Close leaves the tailnet. Call it after Serve has returned.
func (n *Node) Close() error { return n.server.Close() }
