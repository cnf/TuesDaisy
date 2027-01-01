package web

import (
	"bytes"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// enough is how much text the main part of a page needs to stand for the page.
const enough = 200

// markdown makes simple Markdown of a page: headings, lists, links and text.
func markdown(data []byte, base *url.URL) (Page, error) {
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return Page{}, err
	}
	var page Page
	if titles := all(doc, atom.Title); len(titles) > 0 {
		w := writer{base: base}
		w.children(titles[0])
		page.Title = w.b.String()
	}
	for _, part := range []atom.Atom{atom.Main, atom.Article} {
		// Several articles are a list of them, not the page.
		if found := all(doc, part); len(found) == 1 {
			w := writer{base: base}
			w.children(found[0])
			if w.b.Len() >= enough {
				page.Text = w.b.String()
				return page, nil
			}
		}
	}
	w := writer{base: base}
	for _, body := range all(doc, atom.Body) {
		w.children(body)
	}
	page.Text = w.b.String()
	return page, nil
}

// MailText makes text of a mail. Of a link only the host is kept, as the rest is
// mostly there to track who clicks it.
func MailText(data []byte) (string, error) {
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	w := writer{base: &url.URL{}, hosts: true}
	for _, body := range all(doc, atom.Body) {
		w.children(body)
	}
	return w.b.String(), nil
}

func all(root *html.Node, kind atom.Atom) []*html.Node {
	var out []*html.Node
	for n := range root.Descendants() {
		if n.Type == html.ElementNode && n.DataAtom == kind && n.Namespace == "" {
			out = append(out, n)
		}
	}
	return out
}

// writer collects text. Breaks, spaces and prefixes wait until text follows.
type writer struct {
	b      strings.Builder
	base   *url.URL
	hosts  bool // of links, show only the host
	breaks int
	space  bool
	prefix string
	pre    bool
}

func (w *writer) put(s string) {
	switch {
	case w.b.Len() == 0:
	case w.breaks > 0:
		w.b.WriteString(strings.Repeat("\n", w.breaks))
	case w.space:
		w.b.WriteByte(' ')
	}
	w.b.WriteString(w.prefix + s)
	w.breaks, w.space, w.prefix = 0, false, ""
}

func (w *writer) line(breaks int) { w.breaks = max(w.breaks, breaks) }

func (w *writer) text(s string) {
	if w.pre {
		if s != "" {
			w.put(s)
		}
		return
	}
	words := strings.Join(strings.Fields(s), " ")
	if words == "" {
		w.space = w.space || s != ""
		return
	}
	first, _ := utf8.DecodeRuneInString(s)
	last, _ := utf8.DecodeLastRuneInString(s)
	w.space = w.space || unicode.IsSpace(first)
	w.put(words)
	w.space = unicode.IsSpace(last)
}

func (w *writer) children(n *html.Node) {
	for c := range n.ChildNodes() {
		switch {
		case c.Type == html.TextNode:
			w.text(c.Data)
		case c.Type == html.ElementNode && !hidden(c):
			w.element(c)
		}
	}
}

func (w *writer) element(n *html.Node) {
	switch n.DataAtom {
	case atom.Script, atom.Style, atom.Noscript, atom.Template, atom.Svg, atom.Iframe, atom.Nav, atom.Footer, atom.Button, atom.Select, atom.Dialog:
	case atom.Br:
		w.line(1)
	case atom.A:
		w.link(n)
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		w.block(n, 2, strings.Repeat("#", int(n.Data[1]-'0'))+" ")
	case atom.Li:
		w.block(n, 1, "- ")
	case atom.Pre:
		w.line(2)
		w.pre = true
		w.children(n)
		w.pre = false
		w.line(2)
	case atom.Td, atom.Th:
		if w.breaks == 0 {
			w.text(" | ")
		}
		w.children(n)
	case atom.P, atom.Blockquote, atom.Ul, atom.Ol, atom.Table, atom.Section, atom.Article:
		w.block(n, 2, "")
	case atom.Div, atom.Tr, atom.Dt, atom.Dd, atom.Header, atom.Main, atom.Aside, atom.Figure, atom.Figcaption, atom.Form:
		w.block(n, 1, "")
	default:
		w.children(n)
	}
}

// block writes an element on lines of its own.
func (w *writer) block(n *html.Node, breaks int, prefix string) {
	w.line(breaks)
	if prefix != "" {
		w.prefix = prefix
	}
	w.children(n)
	if prefix != "" {
		w.prefix = "" // left over if it was empty
	}
	w.line(breaks)
}

func (w *writer) link(n *html.Node) {
	inner := writer{base: w.base, hosts: w.hosts}
	inner.children(n)
	text := strings.Join(strings.Fields(inner.b.String()), " ")
	if text == "" {
		return
	}
	href := attr(n, "href")
	to, err := w.base.Parse(strings.TrimSpace(href))
	if href == "" || strings.HasPrefix(href, "#") || err != nil || (to.Scheme != "http" && to.Scheme != "https") {
		w.put(text)
		return
	}
	if w.hosts {
		w.put(text + " (" + to.Host + ")")
		return
	}
	w.put("[" + text + "](" + to.String() + ")")
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// hidden reports whether a reader of the page would not see an element, as far
// as the element itself tells.
func hidden(n *html.Node) bool {
	for _, a := range n.Attr {
		switch a.Key {
		case "hidden":
			return true
		case "aria-hidden":
			if a.Val == "true" {
				return true
			}
		case "style":
			if strings.Contains(strings.ReplaceAll(strings.ToLower(a.Val), " ", ""), "display:none") {
				return true
			}
		}
	}
	return false
}
