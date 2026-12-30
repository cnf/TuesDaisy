package web

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

func TestPublic(t *testing.T) {
	own := []netip.Prefix{netip.MustParsePrefix("2a02:1234:5678:ab00::/56")}
	for address, want := range map[string]bool{
		"93.184.216.34": true, "2606:4700::1111": true, "::ffff:93.184.216.34": true,
		"127.0.0.1": false, "::1": false, "0.0.0.0": false, "::": false, "::ffff:127.0.0.1": false,
		"10.1.2.3": false, "172.16.0.1": false, "192.168.1.1": false, "169.254.169.254": false,
		"100.100.100.100": false, "fd7a:115c:a1e0::1": false, "fe80::1": false, "224.0.0.1": false, "255.255.255.255": false,
		"64:ff9b::7f00:1": false, "2002:7f00:1::": false, "2a02:1234:5678:ab12::5": false, "2a02:1234:5679::5": true,
	} {
		if got := public(netip.MustParseAddr(address), own); got != want {
			t.Errorf("%s: %t", address, got)
		}
	}
}

func TestReadRefusesThisMachine(t *testing.T) {
	asked := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer srv.Close()
	for _, address := range []string{srv.URL, strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)} {
		if _, err := (&Client{}).Fetch(t.Context(), address); !errors.Is(err, errPrivate) || asked {
			t.Fatal(address, err, asked)
		}
	}
}

func TestReadChecksRedirects(t *testing.T) {
	asked := false
	inside := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer inside.Close()
	outside := httptest.NewServer(http.RedirectHandler(inside.URL, http.StatusFound))
	defer outside.Close()
	// The first connection passes for a public one, the next gets the real check.
	n := 0
	c := &Client{check: func(ip netip.Addr) error {
		if n++; n == 1 {
			return nil
		}
		return onlyPublic(ip)
	}}
	if _, err := c.Fetch(t.Context(), outside.URL); !errors.Is(err, errPrivate) || asked || n != 2 {
		t.Fatal(err, asked, n)
	}
}

func TestRead(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kind, body := "text/html", ""
		switch r.URL.Path {
		case "/page":
			body = "<title>Hi &amp; bye</title><p>caf\u00e9 <a href=/x>more</a>"
		case "/latin":
			kind, body = "text/html; charset=iso-8859-1", "<p>caf\xe9"
		case "/late":
			body = "<p>" + strings.Repeat("a", 2000) + " caf\u00e9"
		case "/plain":
			kind, body = "text/plain", "a <b>\n"
		case "/pdf":
			kind, body = "application/pdf", "%PDF"
		case "/app":
			body = "<div id=root></div><script>run()</script>"
		default:
			w.WriteHeader(http.StatusNotFound)
		}
		w.Header().Set("Content-Type", kind)
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()
	c := &Client{check: func(netip.Addr) error { return nil }}
	for path, want := range map[string]string{
		"/page": "caf\u00e9 [more](" + srv.URL + "/x)", "/latin": "caf\u00e9", "/late": strings.Repeat("a", 2000) + " caf\u00e9", "/plain": "a <b>",
	} {
		page, err := c.Fetch(t.Context(), srv.URL+path)
		if err != nil || page.Text != want || (path == "/page" && page.Title != "Hi & bye") {
			t.Errorf("%s: %+v %v", path, page, err)
		}
	}
	for path, want := range map[string]string{"/pdf": "application/pdf", "/app": "JavaScript", "/none": "404"} {
		if _, err := c.Fetch(t.Context(), srv.URL+path); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func TestMarkdown(t *testing.T) {
	base, err := url.Parse("https://x.test/a/")
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("word ", 50)
	for in, want := range map[string]string{
		"<h2> One </h2><p>a\n <b>b</b>c</p><ul><li><p>x</p></li><li></li><li>y<ul><li>z</li></ul></li></ul>": "## One\n\na bc\n\n- x\n\n- y\n\n- z",
		"<p>a<br>b</p><pre>c\n  d</pre>":                                                "a\nb\n\nc\n  d",
		"<table><tr><th>a</th><th>b</th></tr><tr><td>1</td><td>2</td></tr></table>":     "a | b\n1 | 2",
		`<a href="b">to b</a> <a href="#c">c</a> <a href="javascript:d()">d</a>`:        "[to b](https://x.test/a/b) c d",
		`<nav>menu</nav><p>a</p><p hidden>b</p><p style="display: none">c</p><footer>f`: "a",
		"<p>around</p><main>" + long + "</main>":                                        strings.TrimSpace(long),
		"<p>around</p><main>short</main>":                                               "around\n\nshort",
	} {
		page, err := markdown([]byte(in), base)
		if err != nil || page.Text != want {
			t.Errorf("%s:\n%q\n%q %v", in, page.Text, want, err)
		}
	}
}
