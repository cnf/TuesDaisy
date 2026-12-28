// Package server is the HTTP API and the web page that uses it.
package server

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"funes/internal/archive"
	"funes/internal/model"
	"funes/internal/store"
)

//go:embed static
var static embed.FS

// The model sees only a window of the log until cleanup and memory exist.
const system = "You are the user's personal assistant, in one continuous conversation that spans days. " +
	"Each user message starts with the time it was sent, in brackets; never put such stamps in your replies. " +
	"Use those times to judge what is still current. You only see the most recent part of the conversation: " +
	"if the user refers to something you cannot see, say so instead of guessing; they can search the full log. " +
	"Be brief."

const (
	pageSize       = 50
	searchLimit    = 100
	maxContext     = 500
	replyTimeout   = 5 * time.Minute
	maxRequestBody = 1 << 20
)

// Replier produces the assistant's answer.
type Replier interface {
	Reply(context.Context, []model.Message) (string, error)
}

// Server handles requests. All fields are required.
type Server struct {
	Store        *store.Store
	Archive      *archive.Archive
	Model        Replier
	ContextChars int        // how much recent log the model is given
	mu           sync.Mutex // one exchange at a time keeps the log coherent
}

// Handler returns the routes.
func (s *Server) Handler() (http.Handler, error) {
	files, err := fs.Sub(static, "static")
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(files))
	mux.HandleFunc("GET /api/messages", s.list)
	mux.HandleFunc("POST /api/messages", s.send)
	mux.HandleFunc("DELETE /api/messages/{id}", s.forget)
	mux.HandleFunc("GET /api/search", s.search)
	mux.HandleFunc("POST /api/backup", s.backup)
	return guard(http.NewCrossOriginProtection().Handler(mux)), nil
}

// guard refuses unfamiliar Host names. There is no login, so without this a web
// page could reach the API through DNS rebinding.
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		host = strings.TrimSuffix(strings.Trim(host, "[]"), ".")
		if net.ParseIP(host) == nil && strings.Contains(host, ".") && !strings.HasSuffix(host, ".ts.net") {
			http.Error(w, "unknown host", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	messages, err := s.Store.Recent(r.URL.Query().Get("before"), pageSize)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"messages": messages, "more": len(messages) == pageSize})
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	messages, err := s.Store.Search(r.URL.Query().Get("q"), searchLimit)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"messages": messages})
}

func (s *Server) send(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(in.Content) == "" {
		fail(w, http.StatusBadRequest, errors.New("content is empty"))
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	user, err := s.Store.Append("user", in.Content, time.Now())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	messages, err := s.window()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	// A phone that locks its screen drops the connection; finish the reply anyway.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), replyTimeout)
	defer cancel()
	text, err := s.Model.Reply(ctx, messages)
	if err != nil {
		log.Printf("reply: %v", err)
		reply(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "user": user})
		return
	}
	answer, err := s.Store.Append("assistant", text, time.Now())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"user": user, "reply": answer})
}

// window builds the model's view: the newest messages that fit, always at least
// the latest one, starting with a user turn.
func (s *Server) window() ([]model.Message, error) {
	recent, err := s.Store.Recent("", maxContext)
	if err != nil {
		return nil, err
	}
	start, size := len(recent), 0
	for start > 0 {
		size += len(recent[start-1].Content)
		if size > s.ContextChars && start < len(recent) {
			break
		}
		start--
	}
	for start < len(recent) && recent[start].Role != "user" {
		start++
	}
	out := []model.Message{{Role: "system", Content: system}}
	for _, m := range recent[start:] {
		content := m.Content
		if m.Role == "user" {
			content = "[" + m.At.Local().Format("Mon 2006-01-02 15:04") + "] " + content
		}
		out = append(out, model.Message{Role: m.Role, Content: content})
	}
	return out, nil
}

func (s *Server) forget(w http.ResponseWriter, r *http.Request) {
	warn, err := s.Archive.Forget(r.PathValue("id"), time.Now())
	switch {
	case errors.Is(err, archive.ErrNotFound):
		fail(w, http.StatusNotFound, err)
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	case warn != nil:
		log.Print(warn)
		reply(w, http.StatusOK, map[string]string{"warning": warn.Error()})
	default:
		reply(w, http.StatusOK, map[string]string{})
	}
}

func (s *Server) backup(w http.ResponseWriter, _ *http.Request) {
	path, err := s.Archive.Backup(time.Now())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]string{"path": path})
}

func fail(w http.ResponseWriter, status int, err error) {
	if status >= http.StatusInternalServerError {
		log.Print(err)
	}
	reply(w, status, map[string]string{"error": err.Error()})
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("write response: %v", err)
	}
}
