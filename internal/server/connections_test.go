package server

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"tuesdaisy/internal/connect"
	"tuesdaisy/internal/mail/mailtest"
	"tuesdaisy/internal/secrets"
	"tuesdaisy/internal/vault"
)

func TestConnections(t *testing.T) {
	s, h := setup(t, &fake{}, 1000)
	_, box := mailtest.New(t, "personal")
	dir := t.TempDir()
	s.Connections = &connect.Manager{File: &vault.File{Path: filepath.Join(dir, "a", "c.age"), Key: filepath.Join(dir, "a", "c.key")},
		Assistant: s.Assistant, Secrets: secrets.New(), TLS: box.TLS}
	s.Connections.Open()
	if w := do(h, "GET", "/api/connections", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "outside the data folder") || !strings.Contains(w.Body.String(), `"locked":false`) {
		t.Fatal(w.Code, w.Body)
	}
	s.Connections.File = &vault.File{Path: filepath.Join(dir, "c.age"), Key: filepath.Join(t.TempDir(), "c.key")}
	s.Connections.Open()
	account := func(change map[string]any) string {
		all := map[string]any{"name": "personal", "server": box.Server, "user": box.User, "password": box.Password, "folders": []string{"INBOX"}}
		for k, v := range change {
			all[k] = v
		}
		data, err := json.Marshal(all)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	const hush = "hush-hush-hush"
	for _, one := range []struct {
		method, path, body string
		code               int
		want               string
	}{
		{"POST", "/api/connections/folders", account(nil), 200, `"Receipts"`},
		{"POST", "/api/connections/folders", account(map[string]any{"password": hush}), 502, "refused"},
		{"POST", "/api/connections/mail", account(map[string]any{"name": "A b"}), 400, "small letters"},
		{"POST", "/api/connections/mail", `{"password": "` + hush + `", "folders": 3}`, 400, "not a mail account"},
		{"POST", "/api/connections/mail", account(nil), 200, ""},
		{"POST", "/api/connections/mail", account(nil), 409, "already"},
		{"GET", "/api/connections", "", 200, `"name":"personal"`},
		{"PUT", "/api/connections/mail/personal", account(map[string]any{"password": "", "for": "my own"}), 200, ""},
		{"PUT", "/api/connections/mail/personal", account(map[string]any{"password": "", "server": "127.0.0.1:1"}), 400, "enter the password"},
		{"PUT", "/api/connections/mail/other", account(nil), 404, ""},
		{"POST", "/api/connections/mail/other/move", "", 404, ""},
		{"POST", "/api/connections/reset", "", 400, ""},
		{"DELETE", "/api/connections/mail/personal", "", 200, ""},
		{"DELETE", "/api/connections/mail/personal", "", 404, ""},
	} {
		w := do(h, one.method, one.path, one.body)
		if w.Code != one.code || !strings.Contains(w.Body.String(), one.want) {
			t.Errorf("%s %s: %d %s", one.method, one.path, w.Code, w.Body)
		}
		if strings.Contains(w.Body.String(), `"password"`) || strings.Contains(w.Body.String(), hush) {
			t.Errorf("%s %s shows a password: %s", one.method, one.path, w.Body)
		}
	}
	if w := do(h, "POST", "/api/connections/mail", account(nil), "Origin", "https://evil.test"); w.Code != 403 {
		t.Error("another site can connect accounts:", w.Code)
	}
}
