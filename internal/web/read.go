package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html/charset"
)

const (
	readLimit = 30 * time.Second
	agent     = "Tuesdaisy (+https://github.com/cnf/TuesDaisy)"
)

var errPrivate = errors.New("the built-in reader opens only addresses on the public internet")

// Ranges that are not the public internet, beside those netip knows. IPv6 is
// public only within 2000::/3.
var (
	publicV6 = netip.MustParsePrefix("2000::/3")
	reserved = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"), // Tailscale, and providers' own networks
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("192.88.99.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("2001::/23"), // tunnels among them
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("2002::/16"), // holds an IPv4 address
	}
)

// public reports whether an address is on the public internet, and not on one
// of the given networks.
func public(ip netip.Addr, own []netip.Prefix) bool {
	ip = ip.Unmap().WithZone("")
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || (ip.Is6() && !publicV6.Contains(ip)) {
		return false
	}
	for _, list := range [][]netip.Prefix{reserved, own} {
		for _, p := range list {
			if p.Contains(ip) {
				return false
			}
		}
	}
	return true
}

// ownNetworks are those this machine is on. With IPv6 the devices at home have
// public addresses too, usually all within one /56.
func ownNetworks() ([]netip.Prefix, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	var out []netip.Prefix
	for _, a := range addrs {
		p, err := netip.ParsePrefix(a.String())
		if err != nil {
			continue
		}
		if p.Addr().Is6() && p.Bits() > 56 {
			p = netip.PrefixFrom(p.Addr(), 56)
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

func onlyPublic(ip netip.Addr) error {
	own, err := ownNetworks()
	if err != nil {
		return err
	}
	if !public(ip, own) {
		return errPrivate
	}
	return nil
}

// Public returns a transport that only connects to the public internet.
func Public() *http.Transport { return (&Client{}).direct() }

// direct makes connections itself, without a proxy. The check is on the address
// really connected to, so that neither a redirect nor a name can get around it.
func (c *Client) direct() *http.Transport {
	check := c.Check
	if check == nil {
		check = onlyPublic
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		at, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		return check(at.Addr())
	}}
	return &http.Transport{DialContext: dialer.DialContext, ForceAttemptHTTP2: true, DisableKeepAlives: true, TLSHandshakeTimeout: 10 * time.Second}
}

// read opens a page without any service. It runs no JavaScript.
func (c *Client) read(ctx context.Context, address string) (page Page, err error) {
	ctx, cancel := context.WithTimeout(ctx, readLimit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return page, err
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Accept", "text/html, text/*;q=0.9, */*;q=0.1")
	res, err := (&http.Client{Transport: c.direct()}).Do(req)
	if errors.Is(err, errPrivate) {
		return page, errPrivate
	}
	if err != nil {
		return page, err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if res.StatusCode >= http.StatusBadRequest {
		return page, fmt.Errorf("the site answered %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxReply))
	if err != nil {
		return page, err
	}
	return pageOf(data, res.Header.Get("Content-Type"), res.Request.URL)
}

// pageOf makes text of what a site sent.
func pageOf(data []byte, contentType string, from *url.URL) (page Page, err error) {
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	kind, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return page, fmt.Errorf("unclear what kind of page this is: %w", err)
	}
	isHTML := kind == "text/html" || kind == "application/xhtml+xml"
	if !isHTML && !strings.HasPrefix(kind, "text/") && !strings.HasSuffix(kind, "json") && !strings.HasSuffix(kind, "xml") {
		return page, fmt.Errorf("cannot read this kind of file: %s", kind)
	}
	// Without a declaration the guess looks only at the start of the page.
	if enc, _, certain := charset.DetermineEncoding(data, contentType); certain || !utf8.Valid(data) {
		if data, err = enc.NewDecoder().Bytes(data); err != nil {
			return page, err
		}
	}
	if isHTML {
		page, err = markdown(data, from)
	} else {
		page.Text = strings.TrimSpace(string(data))
	}
	if err == nil && page.Text == "" {
		err = errors.New("the page has no text; it may need JavaScript")
	}
	return page, err
}
