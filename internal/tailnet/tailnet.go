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
	"os"
	"path/filepath"
	"strings"
	"sync"

	"tailscale.com/client/local"
	"tailscale.com/envknob"
	"tailscale.com/tailcfg"
	"tailscale.com/tsnet"
)

// Caller is the person whose device makes a request.
type Caller struct {
	Login string
	Name  string // as they have it at Tailscale
	Owner bool   // the account this machine was added with
}

// Node is the assistant's place on the tailnet.
type Node struct {
	// Joined is called each time the address on the tailnet is there, if set. It
	// must not block.
	Joined func()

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

// The file that says a login folder has been used with success.
const joinedFile = "joined"

// JoinedBefore reports whether the login in dir has ever got as far as having an
// address on the tailnet.
func JoinedBefore(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, joinedFile))
	return err == nil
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
// srv is shut down or ctx ends before it got that far. It sets srv's handler:
// each request goes to the one that pick gives for its caller, nil meaning that
// they are not let in.
func (n *Node) Serve(ctx context.Context, srv *http.Server, pick func(Caller) http.Handler) error {
	l, owner, err := n.listen(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	client, err := n.server.LocalClient()
	if err != nil {
		return err
	}
	srv.Handler = signIn(client, owner, pick)
	if err := os.WriteFile(filepath.Join(n.server.Dir, joinedFile), nil, 0o600); err != nil {
		log.Printf("tailscale: %v", err)
	}
	if n.Joined != nil {
		n.Joined()
	}
	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func signIn(client *local.Client, owner tailcfg.UserID, pick func(Caller) http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who, err := client.WhoIs(r.Context(), r.RemoteAddr)
		if err != nil || who.Node == nil || who.UserProfile == nil {
			log.Printf("tailscale: cannot tell who %s is: %v", r.RemoteAddr, err)
			http.Error(w, "Cannot tell who you are.", http.StatusForbidden)
			return
		}
		// A tagged device belongs to nobody.
		if who.Node.IsTagged() {
			http.Error(w, "This device is not signed in to Tailscale as a person.", http.StatusForbidden)
			return
		}
		caller := Caller{Login: who.UserProfile.LoginName, Name: who.UserProfile.DisplayName, Owner: who.Node.User == owner}
		h := pick(caller)
		if h == nil {
			http.Error(w, "This Daisy is not yours. You are signed in to Tailscale as "+caller.Login+".", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// listen also returns who owns this machine.
func (n *Node) listen(ctx context.Context) (net.Listener, tailcfg.UserID, error) {
	status, err := n.server.Up(ctx)
	if err != nil {
		return nil, 0, err
	}
	if status.Self == nil || status.Self.UserID.IsZero() || (status.Self.Tags != nil && status.Self.Tags.Len() > 0) {
		return nil, 0, errors.New("this machine has no owner, so nobody could sign in; add it with a personal account, without tags")
	}
	if len(status.CertDomains) == 0 {
		return nil, 0, errors.New("enable MagicDNS and HTTPS certificates for the tailnet (https://tailscale.com/s/https)")
	}
	cert := n.cert
	if cert == nil {
		client, err := n.server.LocalClient()
		if err != nil {
			return nil, 0, err
		}
		cert = client.GetCertificate
	}
	l, err := n.server.Listen("tcp", ":443")
	if err != nil {
		return nil, 0, err
	}
	log.Printf("listening on https://%s/", strings.TrimSuffix(status.CertDomains[0], "."))
	return tls.NewListener(l, &tls.Config{GetCertificate: cert, MinVersion: tls.VersionTLS12}), status.Self.UserID, nil
}

// Close leaves the tailnet. Call it after Serve has returned. The node cannot be
// used again.
func (n *Node) Close() error { return n.server.Close() }
