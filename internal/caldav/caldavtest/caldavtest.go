// Package caldavtest is a stand-in for a CalDAV server, for tests only. Like
// iCloud it has the calendars on another server than the one to sign in to.
package caldavtest

import (
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"tuesdaisy/internal/caldav"
)

const shelf = "/12/calendars/"

// Fake is an account with the calendars "Family" and "Holidays", which is
// read-only, and a list of reminders.
type Fake struct {
	URL string

	t      *testing.T
	mu     sync.Mutex
	files  map[string]string // in Family, by name
	etags  map[string]string
	n      int
	fail   int
	lose   bool
	writes int
}

// New starts one, and a client for the calendar Family.
func New(t *testing.T, name string) (*Fake, *caldav.Client) {
	t.Helper()
	f := &Fake{t: t, files: map[string]string{}, etags: map[string]string{}}
	second := httptest.NewServer(f.signedIn(f.calendars))
	t.Cleanup(second.Close)
	first := httptest.NewServer(f.signedIn(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			http.Redirect(w, r, "/dav/", http.StatusMovedPermanently)
		case "/dav/":
			f.list(w, one("/dav/", `<current-user-principal><href>/12/principal/</href></current-user-principal>`))
		case "/12/principal/":
			f.list(w, one("/12/principal/", `<C:calendar-home-set><href>`+second.URL+shelf+`</href></C:calendar-home-set>`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(first.Close)
	f.URL = first.URL
	c, err := f.Client(name, "pw", "Family")
	if err != nil {
		t.Fatal(err)
	}
	return f, c
}

// Client makes another client.
func (f *Fake) Client(name, password, title string) (*caldav.Client, error) {
	return caldav.New(name, f.URL, "me@mail.test", password, title)
}

// Put adds or replaces a file, as its owner would. The lines are those of the
// events in it.
func (f *Fake) Put(name string, lines ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.put(name, "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//x//EN\r\n"+strings.Join(lines, "\r\n")+"\r\nEND:VCALENDAR\r\n")
}

func (f *Fake) put(name, text string) {
	f.n++
	f.files[name], f.etags[name] = text, fmt.Sprintf(`"v%d"`, f.n)
}

// Get returns a file, or "".
func (f *Fake) Get(name string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.ReplaceAll(f.files[name], "\r\n", "\n")
}

// Names lists the files.
func (f *Fake) Names() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Sorted(maps.Keys(f.files))
}

// Fail makes requests about the calendars answer with a status, 0 for none.
func (f *Fake) Fail(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = status
}

// LoseAnswer carries out the next write but answers with an error.
func (f *Fake) LoseAnswer() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lose = true
}

// Writes counts the writes that were carried out.
func (f *Fake) Writes() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.writes
}

func (f *Fake) signedIn(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if user, password, _ := r.BasicAuth(); user != "me@mail.test" || password != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func one(href, found string) string {
	return `<response><href>` + href + `</href><propstat><prop>` + found + `</prop><status>HTTP/1.1 200 OK</status></propstat>` +
		`<propstat><prop><getcontenttype/></prop><status>HTTP/1.1 404 Not Found</status></propstat></response>`
}

func (f *Fake) list(w http.ResponseWriter, responses ...string) {
	w.Header().Set("Content-Type", "text/xml")
	w.WriteHeader(http.StatusMultiStatus)
	_, err := io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><multistatus xmlns="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`+strings.Join(responses, "")+`</multistatus>`)
	if err != nil {
		f.t.Error(err)
	}
}

func calendarOf(path, name, kind, right string) string {
	return one(shelf+path, `<resourcetype><collection/><C:calendar/></resourcetype><displayname>`+name+`</displayname>`+
		`<C:supported-calendar-component-set><C:comp name="`+kind+`"/></C:supported-calendar-component-set>`+
		`<current-user-privilege-set><privilege><read/></privilege><privilege><`+right+`/></privilege></current-user-privilege-set>`)
}

func (f *Fake) calendars(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	name, inside := strings.CutPrefix(r.URL.Path, shelf+"family/")
	switch {
	case f.fail != 0:
		w.WriteHeader(f.fail)
	case r.Method == "PROPFIND" && r.URL.Path == shelf && r.Header.Get("Depth") == "1":
		f.list(w, one(shelf, `<resourcetype><collection/></resourcetype>`), calendarOf("family/", "Family", "VEVENT", "write"),
			calendarOf("holidays/", "Holidays", "VEVENT", "read-acl"), calendarOf("todo/", "Reminders", "VTODO", "write"))
	case r.Method == "REPORT" && r.URL.Path == shelf+"holidays/":
		f.list(w)
	case !inside:
		w.WriteHeader(http.StatusNotFound)
	case r.Method == "REPORT" && name == "":
		f.report(w, r)
	case r.Method == http.MethodGet && f.files[name] != "":
		w.Header().Set("ETag", f.etags[name])
		_, _ = io.WriteString(w, f.files[name])
	case r.Method == http.MethodPut || r.Method == http.MethodDelete:
		f.write(w, r, name)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *Fake) report(w http.ResponseWriter, r *http.Request) {
	query, err := io.ReadAll(r.Body)
	if err != nil || !strings.Contains(string(query), "<c:time-range start=\"") || r.Header.Get("Depth") != "1" {
		f.t.Error(string(query), err)
	}
	var out []string
	for _, name := range slices.Sorted(maps.Keys(f.files)) {
		var text strings.Builder
		if err := xml.EscapeText(&text, []byte(f.files[name])); err != nil {
			f.t.Error(err)
		}
		out = append(out, one(shelf+"family/"+url.PathEscape(name), `<getetag>`+f.etags[name]+`</getetag><C:calendar-data>`+text.String()+`</C:calendar-data>`))
	}
	f.list(w, out...)
}

func (f *Fake) write(w http.ResponseWriter, r *http.Request, name string) {
	match, none := r.Header.Get("If-Match"), r.Header.Get("If-None-Match")
	if (match == "") == (none == "") {
		f.t.Error("a write without a condition")
	}
	there := f.files[name] != ""
	switch {
	case none == "*" && there, there && match != "" && match != f.etags[name]:
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	case match != "" && !there:
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Method == http.MethodDelete {
		delete(f.files, name)
	} else {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			f.t.Error(err)
		}
		f.put(name, string(body))
	}
	f.writes++
	if f.lose {
		f.lose = false
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
