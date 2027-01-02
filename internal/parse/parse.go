// Package parse turns files into text, page by page. An Extractor does the work
// for the kinds of file it knows; the code picks it, never the model.
package parse

import (
	"bytes"
	"context"
	"errors"
	"path"
	"strings"
	"unicode/utf8"
)

// ErrUnreadable is returned for a file that no extractor can read.
var ErrUnreadable = errors.New("this kind of file cannot be read; PDF and plain text can")

// Document is the text of some pages of a file.
type Document struct {
	Total int            // pages in the file
	Pages map[int]string // by number, from 1; only those asked for
	Note  string         // how it was read, and what may be wrong with that
}

// Extractor reads one or more kinds of file. A service that does this can be
// one too.
type Extractor interface {
	Reads(name string, data []byte) bool
	// Extract returns the pages wanted, or all of them for none.
	Extract(ctx context.Context, data []byte, pages []int) (Document, error)
}

// Extractors are tried in this order.
type Extractors []Extractor

// Local are the extractors that send nothing anywhere.
func Local() Extractors { return Extractors{&PDF{}, Text{}} }

// Extract reads the file with the first extractor that can.
func (all Extractors) Extract(ctx context.Context, name string, data []byte, pages []int) (Document, error) {
	var failed error
	for _, e := range all {
		if !e.Reads(name, data) {
			continue
		}
		var doc Document
		var err error
		// A service tells the kind of a file by its name.
		if service, ok := e.(*LiteParse); ok {
			doc, err = service.extract(ctx, "file"+strings.ToLower(path.Ext(name)), data, pages)
		} else {
			doc, err = e.Extract(ctx, data, pages)
		}
		if err == nil {
			if failed != nil {
				doc.Note += "; the parsing service failed, so this is the built-in reader"
			}
			return doc, nil
		}
		failed = errors.Join(failed, err)
	}
	if failed != nil {
		return Document{}, failed
	}
	return Document{}, ErrUnreadable
}

// pageChars is about what a page of a file without pages holds.
const pageChars = 3000

// Text reads plain text, and cuts it into pages at line ends.
type Text struct{}

// Reads takes what is valid text, whatever it is called, but for mark-up that
// is made for programs.
func (Text) Reads(name string, data []byte) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".rtf", ".eml":
		return false
	}
	// A damaged PDF is not text to show.
	return !bytes.HasPrefix(data, []byte("%PDF-")) && utf8.Valid(data) && !bytes.ContainsRune(data, 0)
}

// Extract cuts the text into pages.
func (Text) Extract(_ context.Context, data []byte, pages []int) (Document, error) {
	var all []string
	var b strings.Builder
	for line := range strings.Lines(string(data)) {
		if b.Len() > 0 && b.Len()+len(line) > pageChars {
			all = append(all, b.String())
			b.Reset()
		}
		b.WriteString(line)
	}
	all = append(all, b.String())
	out := Document{Total: len(all), Pages: map[int]string{}, Note: "plain text, cut into pages by the app"}
	for i, text := range all {
		if wanted(pages, i+1) {
			out.Pages[i+1] = text
		}
	}
	return out, nil
}
