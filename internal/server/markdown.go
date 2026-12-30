package server

import (
	"bytes"
	"encoding/json"
	"log"
	"net/url"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"tuesdaisy/internal/results"
	"tuesdaisy/internal/store"
)

// shown is a message as the page displays it: replies also as HTML.
type shown struct {
	store.Message
	HTML string          `json:"html,omitempty"`
	List json.RawMessage `json:"list,omitempty"` // in place of the text in Message
}

func show(m store.Message) shown {
	out := shown{Message: m}
	if m.Role != "assistant" {
		return out
	}
	text := m.Content
	var list results.List
	if m.List != "" && json.Unmarshal([]byte(m.List), &list) == nil && list.From >= 0 && list.From <= len(text) {
		text, out.List = text[:list.From], json.RawMessage(m.List)
	}
	out.HTML = render(text)
	return out
}

func showAll(messages []store.Message) []shown {
	out := make([]shown, len(messages))
	for i, m := range messages {
		out[i] = show(m)
	}
	return out
}

// Replies can repeat what a web page said, so the HTML they turn into is
// restricted: no HTML parsers (markup stays text), nothing that loads by
// itself, and links that say where they go.
var markdown = goldmark.New(
	goldmark.WithParser(parser.NewParser(
		parser.WithBlockParsers(
			util.Prioritized(parser.NewSetextHeadingParser(), 100),
			util.Prioritized(parser.NewThematicBreakParser(), 200),
			util.Prioritized(parser.NewListParser(), 300),
			util.Prioritized(parser.NewListItemParser(), 400),
			util.Prioritized(parser.NewCodeBlockParser(), 500),
			util.Prioritized(parser.NewATXHeadingParser(), 600),
			util.Prioritized(parser.NewFencedCodeBlockParser(), 700),
			util.Prioritized(parser.NewBlockquoteParser(), 800),
			util.Prioritized(parser.NewParagraphParser(), 1000),
		),
		parser.WithInlineParsers(
			util.Prioritized(parser.NewCodeSpanParser(), 100),
			util.Prioritized(parser.NewLinkParser(), 200),
			util.Prioritized(parser.NewAutoLinkParser(), 300),
			util.Prioritized(parser.NewEmphasisParser(), 500),
		),
		parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...),
		parser.WithASTTransformers(util.Prioritized(links{}, 1000)),
	)),
	goldmark.WithExtensions(
		// Alignment as an attribute: the page's policy forbids inline styles.
		extension.NewTable(extension.WithTableCellAlignMethod(extension.TableCellAlignAttribute)),
		extension.Strikethrough, extension.TaskList, extension.Linkify,
	),
	goldmark.WithRendererOptions(html.WithHardWraps()),
)

// render returns "" if the text cannot be rendered; the page then shows it as is.
func render(content string) string {
	var buf bytes.Buffer
	if err := markdown.Convert([]byte(content), &buf); err != nil {
		log.Printf("markdown: %v", err)
		return ""
	}
	return buf.String()
}

// links opens links in a new tab, names the host where the text does not, and
// turns images into links.
type links struct{}

func (links) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	var found []ast.Node
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if k := n.Kind(); entering && (k == ast.KindLink || k == ast.KindImage || k == ast.KindAutoLink) {
			found = append(found, n)
		}
		return ast.WalkContinue, nil // the walk function never fails
	})
	for _, n := range found {
		if image, ok := n.(*ast.Image); ok {
			parent := image.Parent()
			// A linked picture keeps only its description, as links cannot nest.
			into := parent
			if parent.Kind() != ast.KindLink {
				link := ast.NewLink()
				link.Destination = image.Destination
				parent.ReplaceChild(parent, image, link)
				into = link
				n = link
			}
			if image.FirstChild() == nil {
				image.AppendChild(image, ast.NewString([]byte("image")))
			}
			for child := image.FirstChild(); child != nil; child = image.FirstChild() {
				if into == parent {
					parent.InsertBefore(parent, image, child)
				} else {
					into.AppendChild(into, child)
				}
			}
			if into == parent {
				parent.RemoveChild(parent, image)
				continue
			}
		}
		n.SetAttributeString("target", []byte("_blank"))
		n.SetAttributeString("rel", []byte("noopener noreferrer"))
		if link, ok := n.(*ast.Link); ok {
			u, err := url.Parse(string(link.Destination))
			if err == nil && u.Host != "" && !strings.Contains(label(link, reader.Source()), u.Host) {
				link.Parent().InsertAfter(link.Parent(), link, ast.NewString([]byte(" ("+u.Host+")")))
			}
		}
	}
}

// label is the visible text of a node.
func label(n ast.Node, source []byte) string {
	var b strings.Builder
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		switch c := child.(type) {
		case *ast.Text:
			b.Write(c.Segment.Value(source))
		case *ast.String:
			b.Write(c.Value)
		default:
			b.WriteString(label(c, source))
		}
	}
	return b.String()
}
