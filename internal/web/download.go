package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

const downloadLimit = 2 * time.Minute

// File is a downloaded file.
type File struct {
	Name string // as the site calls it
	Data []byte
}

// Download gets a file of at most limit bytes, from the public internet only.
// It refuses web pages, which are not what is asked for as a file.
func (c *Client) Download(ctx context.Context, address string, limit int) (file File, err error) {
	ctx, cancel := context.WithTimeout(ctx, downloadLimit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return file, err
	}
	req.Header.Set("User-Agent", agent)
	res, err := (&http.Client{Transport: c.direct()}).Do(req)
	if errors.Is(err, errPrivate) {
		return file, errPrivate
	}
	if err != nil {
		return file, err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if res.StatusCode != http.StatusOK {
		return file, fmt.Errorf("the site answered %d", res.StatusCode)
	}
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if kind == "text/html" || kind == "application/xhtml+xml" {
		return file, errors.New("that address is a web page, not a file")
	}
	if file.Data, err = io.ReadAll(io.LimitReader(res.Body, int64(limit)+1)); err != nil {
		return file, err
	}
	if len(file.Data) > limit {
		return file, fmt.Errorf("the file is over %d MB", limit>>20)
	}
	file.Name = nameOf(res, kind)
	return file, nil
}

// nameOf is what to call a downloaded file.
func nameOf(res *http.Response, kind string) string {
	name := path.Base(res.Request.URL.Path)
	if _, params, err := mime.ParseMediaType(res.Header.Get("Content-Disposition")); err == nil && params["filename"] != "" {
		name = path.Base(strings.ReplaceAll(params["filename"], "\\", "/"))
	}
	if name == "/" || name == "." || name == ".." {
		name = "download"
	}
	if path.Ext(name) == "" && kind == "application/pdf" {
		name += ".pdf"
	}
	return name
}
