package model

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
