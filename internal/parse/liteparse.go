package parse

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
)

// The answer lists every word with its place too, so it is far larger than the text.
const maxAnswer = 128 << 20

// LiteParse reads files through a LiteParse server that the user runs. The
// whole file goes to it.
type LiteParse struct {
	URL       string
	Transport http.RoundTripper // carries the requests, if set
}

// NewLiteParse returns nil for no address.
func NewLiteParse(address string) (*LiteParse, error) {
	if address = strings.TrimSpace(address); address == "" {
		return nil, nil
	}
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("must be an address starting with http:// or https://")
	}
	return &LiteParse{URL: strings.TrimRight(address, "/")}, nil
}

// Reads takes documents and pictures. Which of them the server can do depends
// on what is installed there.
func (*LiteParse) Reads(name string, data []byte) bool {
	return bytes.HasPrefix(data, []byte("%PDF-")) || slices.Contains([]string{
		".doc", ".docx", ".odt", ".rtf", ".ppt", ".pptx", ".odp", ".xls", ".xlsx", ".ods",
		".png", ".jpg", ".jpeg", ".gif", ".bmp", ".tif", ".tiff", ".webp",
	}, strings.ToLower(path.Ext(name)))
}

// Extract sends the file as "file", without its name beyond the extension.
func (l *LiteParse) Extract(ctx context.Context, data []byte, pages []int) (Document, error) {
	return l.extract(ctx, "file", data, pages)
}

func (l *LiteParse) extract(ctx context.Context, name string, data []byte, pages []int) (out Document, err error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", name)
	if err != nil {
		return out, err
	}
	_, err = part.Write(data)
	if err = errors.Join(err, form.Close()); err != nil {
		return out, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.URL+"/parse", &body)
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	res, err := (&http.Client{Transport: l.Transport}).Do(req)
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if res.StatusCode != http.StatusOK {
		return out, fmt.Errorf("the parsing service answered %s", res.Status)
	}
	answer, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	if err != nil {
		return out, err
	}
	return pagesOf(answer, pages)
}

// pagesOf reads the answer. The number of a page goes by several names between
// versions; without one the order counts.
func pagesOf(answer []byte, pages []int) (Document, error) {
	var got struct {
		Pages []struct {
			Page       int    `json:"page"`
			PageNum    int    `json:"pageNum"`
			PageNumber int    `json:"pageNumber"`
			Text       string `json:"text"`
		} `json:"pages"`
	}
	if err := json.Unmarshal(answer, &got); err != nil || len(got.Pages) == 0 {
		return Document{}, errors.New("the parsing service sent no pages")
	}
	out := Document{Total: len(got.Pages), Pages: map[int]string{}, Note: "by the LiteParse service; tables and scans can still contain mistakes"}
	for i, p := range got.Pages {
		if n := max(p.Page, p.PageNum, p.PageNumber, 0); wanted(pages, orElse(n, i+1)) {
			out.Pages[orElse(n, i+1)] = p.Text
		}
	}
	return out, nil
}

func orElse(n, other int) int {
	if n > 0 {
		return n
	}
	return other
}
