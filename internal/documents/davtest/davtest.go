// Package davtest is a small WebDAV server for tests, with one folder, /docs.
package davtest

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"
)

// New returns the server and its files, by their path in the folder. Those in
// "Trash/" make that folder.
func New(t *testing.T) (*httptest.Server, map[string]string) {
	t.Helper()
	files, folders := map[string]string{}, map[string]bool{"": true}
	below := func(at string) string { return strings.Trim(strings.TrimPrefix(at, "/docs"), "/") }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		at := below(r.URL.Path)
		switch r.Method {
		case "PROPFIND":
			list(w, at, files, folders)
		case http.MethodGet:
			_, _ = io.WriteString(w, files[at])
		case "MKCOL":
			folders[at] = true
			w.WriteHeader(http.StatusCreated)
		case http.MethodPut:
			data, _ := io.ReadAll(r.Body)
			files[at] = string(data)
			w.WriteHeader(http.StatusCreated)
		case "MOVE":
			to := r.Header.Get("Destination")
			to = below(to[strings.Index(to, "/docs"):])
			to = strings.ReplaceAll(to, "%20", " ")
			files[to] = files[at]
			delete(files, at)
			w.WriteHeader(http.StatusCreated)
		}
	}))
	t.Cleanup(server.Close)
	return server, files
}

func list(w http.ResponseWriter, dir string, files map[string]string, folders map[string]bool) {
	w.WriteHeader(http.StatusMultiStatus)
	out := `<d:multistatus xmlns:d="DAV:">`
	in := func(at string) bool { return at != "" && strings.TrimPrefix(path.Dir(at), ".") == dir }
	for at := range folders {
		if in(at) {
			out += fmt.Sprintf("<d:response><d:href>/docs/%s/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop></d:propstat></d:response>", at)
		}
	}
	for at, data := range files {
		if in(at) {
			out += fmt.Sprintf("<d:response><d:href>/docs/%s</d:href><d:propstat><d:prop><d:getcontentlength>%d</d:getcontentlength></d:prop></d:propstat></d:response>", strings.ReplaceAll(at, " ", "%20"), len(data))
		}
	}
	_, _ = io.WriteString(w, out+"</d:multistatus>")
}
