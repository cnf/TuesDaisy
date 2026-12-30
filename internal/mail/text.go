package mail

import (
	"bytes"
	"io"
	"strings"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset" // decodes text that is not UTF-8

	"tuesdaisy/internal/web"
)

const (
	maxPart  = 256 << 10 // of each part, as sent
	maxParts = 5
	maxDepth = 10
)

type part struct {
	path []int
	is   *imap.BodyStructureSinglePart
}

// fill reads the text of a message, and names what else is in it.
func fill(c *imapclient.Client, uid imap.UID, body imap.BodyStructure, out *Message) error {
	parts := pick(body, nil, 0)
	if len(parts) > maxParts {
		parts, out.Cut = parts[:maxParts], true
	}
	var texts []string
	for _, p := range parts {
		text, err := read(c, uid, p)
		if err != nil {
			return err
		}
		if text = strings.TrimSpace(text); text != "" {
			texts = append(texts, text)
		}
		out.Cut = out.Cut || p.is.Size > maxPart
	}
	out.Text = strings.Join(texts, "\n\n")
	body.Walk(func(_ []int, b imap.BodyStructure) bool {
		if one, ok := b.(*imap.BodyStructureSinglePart); ok && (one.Filename() != "" || attached(one)) {
			name := one.Filename()
			if name == "" {
				name = one.MediaType()
			}
			out.Attachments = append(out.Attachments, name)
		}
		return true
	})
	return nil
}

func attached(b imap.BodyStructure) bool {
	d := b.Disposition()
	return d != nil && strings.EqualFold(d.Value, "attachment")
}

// pick finds the parts to show. Of alternatives, plain text goes first.
func pick(b imap.BodyStructure, path []int, depth int) []part {
	switch b := b.(type) {
	case *imap.BodyStructureSinglePart:
		if kind := b.MediaType(); attached(b) || (kind != "text/plain" && kind != "text/html") {
			return nil
		}
		if len(path) == 0 {
			path = []int{1}
		}
		return []part{{path, b}}
	case *imap.BodyStructureMultiPart:
		if depth >= maxDepth {
			return nil
		}
		var all, other []part
		for i, child := range b.Children {
			found := pick(child, append(path[:len(path):len(path)], i+1), depth+1)
			if !strings.EqualFold(b.Subtype, "alternative") {
				all = append(all, found...)
				continue
			}
			if len(found) > 0 && found[0].is.MediaType() == "text/plain" {
				return found
			}
			if len(found) > 0 {
				other = found // the last is the richest
			}
		}
		return append(all, other...)
	}
	return nil
}

func read(c *imapclient.Client, uid imap.UID, p part) (string, error) {
	// Peek leaves it unread.
	section := &imap.FetchItemBodySection{Part: p.path, Peek: true, Partial: &imap.SectionPartial{Size: maxPart}}
	got, err := c.Fetch(imap.UIDSetNum(uid), &imap.FetchOptions{UID: true, BodySection: []*imap.FetchItemBodySection{section}}).Collect()
	if err != nil {
		return "", err
	}
	if len(got) != 1 || len(got[0].BodySection) != 1 {
		return "", ErrGone
	}
	return decode(got[0].BodySection[0].Bytes, p.is)
}

// decode makes text of a part, as far as that goes.
func decode(data []byte, is *imap.BodyStructureSinglePart) (string, error) {
	var h message.Header
	params := map[string]string{}
	for name, value := range is.Params {
		if strings.EqualFold(name, "charset") {
			params["charset"] = value
		}
	}
	h.SetContentType(is.MediaType(), params)
	h.Set("Content-Transfer-Encoding", is.Encoding)
	e, err := message.New(h, bytes.NewReader(data))
	if e == nil {
		return "", err
	}
	// It ends in the middle of something if it was cut off.
	text, _ := io.ReadAll(e.Body)
	text = bytes.ToValidUTF8(text, []byte("?"))
	if is.MediaType() == "text/html" {
		return web.MailText(text)
	}
	return string(text), nil
}
