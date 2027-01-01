package assistant

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tuesdaisy/internal/documents"
	"tuesdaisy/internal/documents/davtest"
	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/mail/mailtest"
)

func TestSaveAttachment(t *testing.T) {
	saved := map[string]string{}
	dav := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			data, _ := io.ReadAll(r.Body)
			saved[r.URL.Path] = string(data)
			w.WriteHeader(http.StatusCreated)
			return
		}
		w.WriteHeader(http.StatusMultiStatus)
		out := `<d:multistatus xmlns:d="DAV:">`
		for at := range saved {
			out += "<d:response><d:href>" + at + "</d:href></d:response>"
		}
		_, _ = io.WriteString(w, out+"</d:multistatus>")
	}))
	defer dav.Close()
	folder, err := documents.New("papers", dav.URL+"/docs", "daisy", "x", "")
	if err != nil {
		t.Fatal(err)
	}
	folder.Writable = true
	f := setup(t)
	fake, box := mailtest.New(t, "personal")
	f.change(func(c *Connections) { c.Mail, c.Documents = []*mail.Account{box}, []*documents.Folder{folder} })
	fake.Put("INBOX", f.now, "From: Lena <lena@x.test>\nSubject: Bill\nContent-Type: application/pdf; name=bill.pdf\nContent-Transfer-Encoding: base64\n\nUERG\n")
	list, _, err := box.List(t.Context(), mail.Query{})
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	args := `{"folder":"papers","file":"` + mail.FileID(list[0].ID, 0) + `","title":"January.pdf"}`
	for range 2 {
		if got := f.do(t, "file_save", args); !strings.Contains(got, "not done yet") {
			t.Fatal(got)
		}
		if len(saved) > 1 {
			t.Fatal("saved without a tap")
		}
		p := f.proposals(t)[0]
		if !strings.Contains(p.Text, "As: January.pdf") {
			t.Fatal(p.Text)
		}
		err = f.Decide(p.ID, true)
		if len(saved) != 1 || saved["/docs/January.pdf"] != "PDF" {
			t.Fatal(saved, err)
		}
	}
	if err == nil || !strings.Contains(err.Error(), "nothing was overwritten") {
		t.Fatal("no word about the file being there:", err)
	}
	if got := f.do(t, "file_save", `{"folder":"papers","file":"`+mail.FileID(list[0].ID, 0)+`","title":"../x"}`); !strings.Contains(got, "not a file name") {
		t.Fatal(got)
	}
}

func TestSaveUpload(t *testing.T) {
	saved := map[string]string{}
	dav := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			data, _ := io.ReadAll(r.Body)
			saved[r.URL.Path] = string(data)
			w.WriteHeader(http.StatusCreated)
			return
		}
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = io.WriteString(w, `<d:multistatus xmlns:d="DAV:"/>`)
	}))
	defer dav.Close()
	folder, err := documents.New("papers", dav.URL+"/docs", "daisy", "x", "")
	if err != nil {
		t.Fatal(err)
	}
	folder.Writable = true
	f := setup(t)
	f.Uploads = t.TempDir()
	f.change(func(c *Connections) { c.Documents = []*documents.Folder{folder} })
	id, err := f.Upload(t.Context(), "../scan.pdf", []byte("PDF"))
	if err != nil {
		t.Fatal(err)
	}
	if got := f.do(t, "file_save", `{"folder":"papers","file":"`+id+`"}`); !strings.Contains(got, "not done yet") || len(saved) != 0 {
		t.Fatal(got, saved)
	}
	if err := f.Decide(f.proposals(t)[0].ID, true); err != nil || saved["/docs/scan.pdf"] != "PDF" {
		t.Fatal(saved, err)
	}
	f.now = f.now.Add(1000 * uploadsLast)
	f.sweepUploads()
	if _, err := f.upload(t.Context(), id); err == nil {
		t.Fatal("still held")
	}
}

func TestFullAccess(t *testing.T) {
	server, files := davtest.New(t)
	files["a.txt"] = "A"
	folder, err := documents.New("papers", server.URL+"/docs", "u", "p", "")
	if err != nil {
		t.Fatal(err)
	}
	folder.Writable, folder.Manage = true, true
	f := setup(t)
	f.change(func(c *Connections) { c.Documents = []*documents.Folder{folder} })
	rename := `{"folder":"papers","path":"a.txt","action":"move","title":"b.txt"}`
	if got := f.do(t, "file_change", rename); !strings.Contains(got, "not done yet") || files["a.txt"] != "A" {
		t.Fatal("changed without a tap", got, files)
	}
	if err := f.Decide(f.proposals(t)[0].ID, true); err != nil || files["b.txt"] != "A" {
		t.Fatal(err, files)
	}
	folder.Full = true
	afterMail := &turn{}
	afterMail.sawMail()
	if afterMail.freely(folder) {
		t.Fatal("no tap after mail")
	}
	if got := f.do(t, "file_change", `{"folder":"papers","path":"b.txt","action":"delete"}`); !strings.Contains(got, "done in") || len(files) != 1 {
		t.Fatal(got, files)
	}
	if _, there := files["b.txt"]; there {
		t.Fatal(files)
	}
	for _, seen := range []turn{{foreign: true}, {unattended: true}} {
		if seen.freely(folder) {
			t.Fatalf("no tap after %+v", seen)
		}
	}
}

func TestDraftWithStoredFile(t *testing.T) {
	server, files := davtest.New(t)
	files["lease.pdf"] = "PDF"
	folder, err := documents.New("papers", server.URL+"/docs", "u", "p", "")
	if err != nil {
		t.Fatal(err)
	}
	f := setup(t)
	f.Uploads = t.TempDir()
	fake, box := mailtest.New(t, "personal")
	box.Sorts = true
	f.change(func(c *Connections) { c.Mail, c.Documents = []*mail.Account{box}, []*documents.Folder{folder} })
	id, err := f.Upload(t.Context(), "photo.png", []byte("PNG"))
	if err != nil {
		t.Fatal(err)
	}
	args := `{"account":"personal","to":"tom@x.test","subject":"Lease","text":"Here.","files":["file:papers/lease.pdf","` + id + `"]}`
	if got := f.do(t, "mail_draft", args); !strings.Contains(got, "not done yet") {
		t.Fatal(got)
	}
	p := f.proposals(t)[0]
	if !strings.Contains(p.Text, "from your folder 'papers': lease.pdf") || !strings.Contains(p.Text, "added to the chat") {
		t.Fatal(p.Text)
	}
	if err := f.Decide(p.ID, true); err != nil {
		t.Fatal(err)
	}
	// Both, as base64.
	if draft := fake.Raw("Drafts"); !strings.Contains(draft, "UERG") || !strings.Contains(draft, "UE5H") {
		t.Fatal(draft)
	}
}
