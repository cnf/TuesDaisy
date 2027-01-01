package documents

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

const answer = `<?xml version="1.0"?><D:multistatus xmlns:D="DAV:">
<D:response><D:href>/docs/</D:href><D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop></D:propstat></D:response>
<D:response><D:href>/docs/Tax%202026.pdf</D:href><D:propstat><D:prop><D:resourcetype/><D:getcontentlength>12</D:getcontentlength><D:getlastmodified>Fri, 01 Jan 2027 10:00:00 GMT</D:getlastmodified></D:prop></D:propstat></D:response>
<D:response><D:href>/elsewhere/secret</D:href></D:response>
</D:multistatus>`

func TestFind(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, _ := r.BasicAuth()
		switch {
		case user != "daisy" || password != "right":
			w.WriteHeader(http.StatusUnauthorized)
		case r.Method != "PROPFIND" || r.URL.Path != "/docs/":
			http.Redirect(w, r, "/docs/", http.StatusFound)
		default:
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte(answer))
		}
	}))
	defer server.Close()
	f, err := New("nas", server.URL+"/docs", "daisy", "right", "")
	if err != nil {
		t.Fatal(err)
	}
	found, partly, err := f.Find(context.Background(), "", "tax 2026")
	if err != nil || partly || len(found) != 1 || found[0].Path != "Tax 2026.pdf" || found[0].Size != 12 {
		t.Fatal(found, partly, err)
	}
	all, err := f.List(context.Background(), "../..")
	if err != nil || len(all) != 1 {
		t.Fatal("left the folder, or listed what is outside it", all, err)
	}
	if _, err := f.List(context.Background(), "sub"); err == nil {
		t.Fatal("followed a redirect")
	}
	f.password = "wrong"
	if _, err := f.List(context.Background(), ""); err == nil {
		t.Fatal("no error for a wrong password")
	}
	if _, err := New("nas", "http://nas.example/docs", "a", "b", ""); err == nil {
		t.Fatal("took an address without https")
	}
}
