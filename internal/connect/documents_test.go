package connect

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"tuesdaisy/internal/assistant"
)

func TestFolder(t *testing.T) {
	m, _ := setup(t)
	dav := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, given, _ := r.BasicAuth(); given != appWord {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<d:multistatus xmlns:d="DAV:"/>`))
	}))
	defer dav.Close()
	in := Folder{FolderSettings{Name: "papers", URL: dav.URL + "/docs", User: "daisy"}, "wrong"}
	if err := m.SaveFolder(t.Context(), in, false); !errors.Is(err, ErrConnect) {
		t.Fatal(err)
	}
	in.Password = appWord
	if err := m.SaveFolder(t.Context(), in, false); err != nil {
		t.Fatal(err)
	}
	in.Password, in.For = "", "tax"
	if err := m.SaveFolder(t.Context(), in, true); err != nil {
		t.Fatal("the kept password was not used:", err)
	}
	m.Assistant.Connect(assistant.Connections{})
	m.Open()
	if links := m.Assistant.Connected(); len(links.Documents) != 1 || links.Documents[0].For != "tax" {
		t.Fatal("not there after a restart", m.Documents())
	}
	in.URL = dav.URL + "/other"
	if err := m.SaveFolder(t.Context(), in, true); !errors.Is(err, ErrInput) {
		t.Fatal("the password went to another address:", err)
	}
	if err := m.RemoveFolder("papers"); err != nil || len(m.Assistant.Connected().Documents) != 0 || len(m.Documents()) != 0 {
		t.Fatal(err)
	}
}
