// Package documents reads the names of the files in a folder that the user
// connected, over WebDAV, reads them and puts new ones there. It opens, changes and
// removes none.
package documents

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	maxBody = 8 << 20
	// MaxFile is the size of the largest file that is read or written.
	MaxFile    = 20 << 20
	maxFolders = 200 // looked into by one search
	timeout    = 30 * time.Second
	asked      = `<?xml version="1.0"?><d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/><d:getcontentlength/><d:getlastmodified/></d:prop></d:propfind>`
)

// Entry is a file or folder. Path is below the connected folder.
type Entry struct {
	Path     string
	Folder   bool
	Size     int64
	Modified time.Time
}

// Folder is a connected folder.
type Folder struct {
	Name, For string
	Writable  bool // new files may be put in it
	Own       bool // it is for the assistant's own use
	Manage    bool // files may be moved and deleted
	Read      bool // what is in them may be read
	Full      bool // and that without a tap, and replaced

	root           *url.URL
	user, password string
	http           http.Client
}

// New takes the address of the folder. It has to be https, as a password goes
// along, except on this machine.
func New(name, address, user, password, what string) (*Folder, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" {
		return nil, errors.New("the address of the folder makes no sense")
	}
	ip := net.ParseIP(u.Hostname())
	here := u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())
	if u.Scheme != "https" && (u.Scheme != "http" || !here) {
		return nil, errors.New("the address must start with https://")
	}
	u.Path, u.RawPath = strings.TrimSuffix(u.Path, "/")+"/", ""
	f := &Folder{Name: name, For: what, root: u, user: user, password: password}
	f.http.Timeout = timeout
	// A redirect would take the password somewhere that was not typed in.
	f.http.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return f, nil
}

// Use has another transport carry the requests.
func (f *Folder) Use(t http.RoundTripper) { f.http.Transport = t }

type multistatus struct {
	Responses []struct {
		Href  string `xml:"DAV: href"`
		Props []struct {
			Collection *struct{} `xml:"DAV: resourcetype>collection"`
			Length     int64     `xml:"DAV: getcontentlength"`
			Modified   string    `xml:"DAV: getlastmodified"`
		} `xml:"DAV: propstat>prop"`
	} `xml:"DAV: response"`
}

// List returns what is directly in a folder below the connected one, "" for that
// one itself. Folders come first.
func (f *Folder) List(ctx context.Context, below string) ([]Entry, error) {
	// Cleaned as if it started at the root, so that it cannot lead above.
	below = strings.TrimPrefix(path.Clean("/"+below), "/")
	to := *f.root
	if below != "" {
		to.Path += below + "/"
	}
	data, err := f.propfind(ctx, to.String())
	if err != nil {
		return nil, err
	}
	var got multistatus
	if err := xml.Unmarshal(data, &got); err != nil {
		return nil, errors.New("the server did not answer as a WebDAV server does")
	}
	var out []Entry
	for _, r := range got.Responses {
		u, err := url.Parse(r.Href)
		if err != nil {
			continue
		}
		name, inside := strings.CutPrefix(strings.TrimSuffix(u.Path, "/"), strings.TrimSuffix(to.Path, "/")+"/")
		if !inside || name == "" || name == ".." || strings.Contains(name, "/") {
			continue // the folder itself, or not in it
		}
		e := Entry{Path: path.Join(below, name)}
		for _, p := range r.Props {
			e.Folder = e.Folder || p.Collection != nil
			e.Size = max(e.Size, p.Length)
			if at, err := http.ParseTime(p.Modified); err == nil {
				e.Modified = at
			}
		}
		out = append(out, e)
	}
	slices.SortFunc(out, func(x, y Entry) int {
		if x.Folder != y.Folder {
			if x.Folder {
				return -1
			}
			return 1
		}
		return strings.Compare(x.Path, y.Path)
	})
	return out, nil
}

func (f *Folder) propfind(ctx context.Context, to string) (data []byte, err error) {
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", to, strings.NewReader(asked))
	if err != nil {
		return nil, errors.New("that folder name makes no sense")
	}
	req.SetBasicAuth(f.user, f.password)
	req.Header.Set("Depth", "1")
	req.Header.Set("Content-Type", "application/xml")
	res, err := f.http.Do(req)
	if err != nil {
		var withURL *url.Error
		if errors.As(err, &withURL) {
			err = withURL.Err
		}
		return nil, err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	switch res.StatusCode {
	case http.StatusMultiStatus:
		return io.ReadAll(io.LimitReader(res.Body, maxBody))
	case http.StatusUnauthorized:
		return nil, errors.New("the server refused the name or password")
	case http.StatusNotFound:
		return nil, errors.New("there is no such folder")
	}
	return nil, fmt.Errorf("the server answered %s; is this the WebDAV address?", res.Status)
}

// Find looks through the folder and those in it for paths holding every word,
// newest first. partly says that not all folders were looked into.
func (f *Folder) Find(ctx context.Context, below, query string) (out []Entry, partly bool, err error) {
	words := strings.Fields(strings.ToLower(query))
	todo := []string{below}
	for looked := 0; len(todo) > 0; looked++ {
		if looked == maxFolders {
			partly = true
			break
		}
		all, err := f.List(ctx, todo[0])
		switch {
		case err != nil && looked == 0:
			return nil, false, err
		case err != nil:
			partly = true // a folder that cannot be read does not spoil the rest
		}
		todo = todo[1:]
		for _, e := range all {
			if e.Folder && e.Path != Trash {
				todo = append(todo, e.Path)
			}
			if holds(strings.ToLower(e.Path), words) {
				out = append(out, e)
			}
		}
	}
	slices.SortStableFunc(out, func(x, y Entry) int { return y.Modified.Compare(x.Modified) })
	return out, partly, nil
}

func holds(text string, words []string) bool {
	return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) })
}

// ErrThere is returned when there is a file of that name already.
var ErrThere = errors.New("there is a file of that name already; nothing was overwritten")

// Place is the full path of a file in a folder below the connected one, or an
// error if the names will not do.
func Place(below, name string) (string, error) {
	below = strings.TrimPrefix(path.Clean("/"+below), "/")
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") || strings.ContainsFunc(below+name, unicode.IsControl) {
		return "", errors.New("that is not a file name")
	}
	return path.Join(below, name), nil
}

// Put writes a new file. Its folder has to be there.
func (f *Folder) Put(ctx context.Context, at string, data []byte) (err error) {
	if !f.Writable {
		return errors.New("the user does not let files be saved in that folder")
	}
	dir, name := path.Split(at)
	if at, err = Place(dir, name); err != nil {
		return err
	}
	// Not every server heeds If-None-Match, so look first.
	all, err := f.List(ctx, dir)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(all, func(e Entry) bool { return strings.EqualFold(e.Path, at) }) {
		return ErrThere
	}
	to := *f.root
	to.Path += at
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, to.String(), bytes.NewReader(data))
	if err != nil {
		return errors.New("that file name makes no sense")
	}
	req.SetBasicAuth(f.user, f.password)
	req.Header.Set("If-None-Match", "*")
	res, err := f.http.Do(req)
	if err != nil {
		var withURL *url.Error
		if errors.As(err, &withURL) {
			err = withURL.Err
		}
		return err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	switch res.StatusCode {
	case http.StatusCreated, http.StatusNoContent, http.StatusOK:
		return nil
	case http.StatusPreconditionFailed:
		return ErrThere
	case http.StatusForbidden, http.StatusUnauthorized:
		return errors.New("the server does not allow saving there")
	}
	return fmt.Errorf("the server answered %s", res.Status)
}

// Get reads a file.
func (f *Folder) Get(ctx context.Context, at string) (data []byte, err error) {
	dir, name := path.Split(at)
	if at, err = Place(dir, name); err != nil {
		return nil, err
	}
	to := *f.root
	to.Path += at
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, to.String(), nil)
	if err != nil {
		return nil, errors.New("that file name makes no sense")
	}
	req.SetBasicAuth(f.user, f.password)
	res, err := f.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the server answered %s", res.Status)
	}
	if data, err = io.ReadAll(io.LimitReader(res.Body, MaxFile+1)); err == nil && len(data) > MaxFile {
		err = errors.New("the file is too big")
	}
	return data, err
}
