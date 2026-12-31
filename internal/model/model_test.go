package model

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tuesdaisy/internal/secrets"
)

func TestToolCallIsSentBackUnchanged(t *testing.T) {
	const call = `{"role":"assistant","content":null,"provider_extra":{"sig":"abc"},"tool_calls":[{"id":"1","type":"function","function":{"name":"f","arguments":"{}"}}]}`
	var sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = string(body)
		_, _ = io.WriteString(w, `{"choices":[{"message":`+call+`}]}`)
	}))
	defer srv.Close()
	c := &Client{URL: srv.URL + "/v1", Model: "m"}
	m, err := c.Reply(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}})
	if err != nil || len(m.ToolCalls) != 1 || m.ToolCalls[0].Function.Name != "f" {
		t.Fatal(m, err)
	}
	if strings.Contains(sent, `"tools"`) || strings.Contains(sent, "tool_c") {
		t.Fatal("plain turn carries tool fields:", sent)
	}
	if _, err := c.Reply(context.Background(), Request{Messages: []Message{m, {Role: "tool", ToolCallID: "1", Content: "ok"}}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sent, `"provider_extra":{"sig":"abc"}`) || !strings.Contains(sent, `"tool_call_id":"1"`) {
		t.Fatal(sent)
	}
}

func TestSessionHeaderAndReportedModel(t *testing.T) {
	var session string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session = r.Header.Get("X-Session-Id")
		_, _ = io.WriteString(w, `{"model":"served","choices":[{"message":{"role":"assistant","content":"hi"}}]}`)
	}))
	defer srv.Close()
	c := &Client{URL: srv.URL, Model: "asked", Session: func() string { return "s-1" }}
	m, err := c.Reply(context.Background(), Request{})
	if err != nil || m.Model != "served" || session != "s-1" {
		t.Fatal(m.Model, session, err)
	}
}

func TestEmptyReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":""}}]}`)
	}))
	defer srv.Close()
	if _, err := (&Client{URL: srv.URL}).Reply(context.Background(), Request{}); !errors.Is(err, ErrEmpty) {
		t.Fatal(err)
	}
}

func TestEffort(t *testing.T) {
	var sent []string
	refuse := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_, effort, _ := strings.Cut(string(body), `"reasoning_effort":"`)
		effort, _, _ = strings.Cut(effort, `"`)
		sent = append(sent, effort)
		if refuse != "" && (effort != "" || !strings.Contains(refuse, "effort")) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, refuse)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"hi"}}]}`)
	}))
	defer srv.Close()
	for _, one := range [][3]string{{"", "", "medium"}, {"", "low", "low"}, {"high", "low", "high"}, {NoEffort, "low", ""}} {
		sent = nil
		if _, err := (&Client{URL: srv.URL, Effort: one[0]}).Reply(t.Context(), Request{Effort: one[1]}); err != nil || len(sent) != 1 || sent[0] != one[2] {
			t.Error(one, sent, err)
		}
	}
	// An API that does not know it is asked once more, and not again.
	c := &Client{URL: srv.URL}
	sent, refuse = nil, `{"error":"Unsupported parameter: 'reasoning_effort'"}`
	for range 2 {
		if _, err := c.Reply(t.Context(), Request{}); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(sent, ",") != "medium,," {
		t.Fatalf("%q", sent)
	}
	// Another complaint is not about that.
	c = &Client{URL: srv.URL}
	sent, refuse = nil, `{"error":"prompt is too long"}`
	if _, err := c.Reply(t.Context(), Request{}); err == nil || !strings.Contains(err.Error(), "400") || len(sent) != 1 {
		t.Fatal(sent, err)
	}
	if CheckEffort("") != nil || CheckEffort("off") != nil || CheckEffort("hihg") == nil {
		t.Fatal("names")
	}
}

func TestSecretsStayHere(t *testing.T) {
	var sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = string(body)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"hi"}}]}`)
	}))
	defer srv.Close()
	messages := []Message{{Role: "system", Content: "note: correct horse"}, {Role: "user", Content: "password: hunter22"}, {Role: "tool", Content: "https://me:hunter22@x.test"}}
	if _, err := (&Client{URL: srv.URL, Secrets: secrets.New("correct horse")}).Reply(t.Context(), Request{Messages: messages}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sent, "hunter22") || strings.Contains(sent, "horse") || strings.Count(sent, "censored") != 3 {
		t.Fatal(sent)
	}
	if messages[1].Content != "password: hunter22" {
		t.Fatal("the caller's copy was changed")
	}
}
