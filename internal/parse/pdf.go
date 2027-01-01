package parse

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
)

const maxPages = 2000

func wanted(pages []int, n int) bool { return len(pages) == 0 || slices.Contains(pages, n) }

// PDF reads the text layer of a PDF with PDFium, which runs inside the program
// as WebAssembly. It is started when the first PDF is read.
type PDF struct {
	mu   sync.Mutex // PDFium does one thing at a time
	pool pdfium.Pool
}

// Reads takes PDF files.
func (*PDF) Reads(_ string, data []byte) bool { return bytes.HasPrefix(data, []byte("%PDF-")) }

// Extract returns the text of the pages.
func (p *PDF) Extract(ctx context.Context, data []byte, pages []int) (out Document, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pool == nil {
		if p.pool, err = webassembly.Init(webassembly.Config{MinIdle: 0, MaxIdle: 1, MaxTotal: 1}); err != nil {
			return out, fmt.Errorf("start the PDF reader: %w", err)
		}
	}
	in, err := p.pool.GetInstance(time.Minute)
	if err != nil {
		return out, fmt.Errorf("start the PDF reader: %w", err)
	}
	defer func() { err = errors.Join(err, in.Close()) }()
	doc, err := in.OpenDocument(&requests.OpenDocument{File: &data})
	if err != nil {
		return out, errors.New("the PDF cannot be opened; it may be damaged or need a password")
	}
	defer func() {
		_, closed := in.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
		err = errors.Join(err, closed)
	}()
	count, err := in.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return out, err
	}
	out = Document{Total: count.PageCount, Pages: map[int]string{},
		Note: "PDF text layer; columns of tables are only separated by spaces, so empty cells can shift values, and drawings and scans are not read"}
	for n := 1; n <= min(count.PageCount, maxPages); n++ {
		if !wanted(pages, n) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return out, err
		}
		got, err := in.GetPageText(&requests.GetPageText{Page: requests.Page{ByIndex: &requests.PageByIndex{Document: doc.Document, Index: n - 1}}})
		if err != nil {
			return out, fmt.Errorf("page %d: %w", n, err)
		}
		out.Pages[n] = strings.ReplaceAll(got.Text, "\r", "")
	}
	return out, nil
}
