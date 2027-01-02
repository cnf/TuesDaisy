package connect

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMusic(t *testing.T) {
	m, _ := setup(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+appWord {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	in := Music{MusicSettings{URL: srv.URL}, "wrong"}
	if err := m.SaveMusic(t.Context(), in); !errors.Is(err, ErrConnect) || m.Music() != nil {
		t.Fatal(err)
	}
	in.Token = appWord
	if err := m.SaveMusic(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	in.Token = ""
	if err := m.SaveMusic(t.Context(), in); err != nil {
		t.Fatal("the kept token was not used:", err)
	}
	if n := again(m); n.Music() == nil || n.Assistant.Connected().Music == nil {
		t.Fatal("not there after a restart")
	}
	in.URL += "/other"
	if err := m.SaveMusic(t.Context(), in); !errors.Is(err, ErrInput) {
		t.Fatal("the token went to another address:", err)
	}
	if err := m.RemoveMusic(); err != nil || m.Music() != nil || m.Assistant.Connected().Music != nil {
		t.Fatal(err)
	}
	if err := m.RemoveMusic(); !errors.Is(err, ErrNone) {
		t.Fatal(err)
	}
}
