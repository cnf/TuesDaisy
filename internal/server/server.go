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
	"time"

	"tuesdaisy/internal/archive"
	"tuesdaisy/internal/assistant"
	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/connect"
	"tuesdaisy/internal/push"
	"tuesdaisy/internal/store"
)

//go:embed static
var static embed.FS

const (
	pageSize       = 50
	searchLimit    = 100
	fetchLimit     = 200
	signalLimit    = 50
	proposalLimit  = 100
	maxRequestBody = 1 << 20

	// Repeating events are written out over this many days in the feed.
	feedBack, feedAhead = 90, 400
)

// Server handles requests. All fields but Push are required.
type Server struct {
	Store     *store.Store
	Archive   *archive.Archive
	Assistant *assistant.Assistant
	Push      *push.Sender
	Services  func() []Service // shown to the user, as they are now

	Connections *connect.Manager
	Household   Household // only for the owner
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
	mux.HandleFunc("POST /api/files", s.upload)
	mux.HandleFunc("DELETE /api/messages/{id}", s.forget)
	mux.HandleFunc("POST /api/messages/{id}/retry", s.retry)
	mux.HandleFunc("PUT /api/messages/{id}/reaction", s.react)
	mux.HandleFunc("POST /api/seen", s.see)
	mux.HandleFunc("GET /api/search", s.search)
	mux.HandleFunc("POST /api/backup", s.backup)
	mux.HandleFunc("GET /api/notes", s.notes)
	mux.HandleFunc("GET /api/memory", s.memory)
	mux.HandleFunc("GET /api/timers", s.timers)
	mux.HandleFunc("DELETE /api/timers/{id}", s.cancelTimer)
	mux.HandleFunc("GET /api/todos", s.todos)
	mux.HandleFunc("POST /api/todos", s.addTodo)
	mux.HandleFunc("PATCH /api/todos/{id}", s.changeTodo)
	mux.HandleFunc("POST /api/lists", s.shareList)
	mux.HandleFunc("DELETE /api/lists/{name}", s.dropList)
	mux.HandleFunc("GET /api/cards", s.cards)
	mux.HandleFunc("GET /api/signals", s.signals)
	mux.HandleFunc("GET /api/proposals", s.proposals)
	mux.HandleFunc("POST /api/proposals/{id}/approve", s.decide(true))
	mux.HandleFunc("POST /api/proposals/{id}/reject", s.decide(false))
	mux.HandleFunc("DELETE /api/cards/{id}", s.hideCard)
	mux.HandleFunc("GET /api/choice", s.choice)
	mux.HandleFunc("DELETE /api/choice/{id}", s.dismiss)
	mux.HandleFunc("POST /api/choice/pick/{id}", s.pick)
	mux.HandleFunc("POST /api/choice/earlier/{id}", s.moreChoice(false))
	mux.HandleFunc("POST /api/choice/later/{id}", s.moreChoice(true))
	mux.HandleFunc("GET /api/push", s.pushKey)
	mux.HandleFunc("POST /api/push", s.subscribe)
	mux.HandleFunc("GET /api/fetches", s.fetches)
	mux.HandleFunc("GET /api/services", s.services)
	s.connectionRoutes(mux)
	s.peopleRoutes(mux)
	s.placeRoutes(mux)
	s.importRoutes(mux)
	s.hereRoutes(mux)
	s.musicRoutes(mux)
	mux.HandleFunc("POST /api/zone", s.setZone)
	mux.HandleFunc("GET /api/events", s.events)
	mux.HandleFunc("GET /calendar.ics", s.calendar)
	mux.HandleFunc("GET /api/cleanups", s.cleanups)
	mux.HandleFunc("POST /api/cleanup", s.cleanup)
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

// LocalOnly refuses requests that a proxy on this machine passes on from
// another one, such as "tailscale serve". They would get around the sign-in.
func LocalOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		remote := strings.HasSuffix(strings.ToLower(strings.TrimSuffix(host, ".")), ".ts.net")
		for _, line := range r.Header.Values("X-Forwarded-For") {
			for from := range strings.SplitSeq(line, ",") {
				ip := net.ParseIP(strings.TrimSpace(from))
				remote = remote || ip == nil || !ip.IsLoopback()
			}
		}
		if remote {
			http.Error(w, "This address has no sign-in. Use Daisy's own Tailscale address.", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// noted is a fact as the page announces it.
type noted struct {
	ID   string    `json:"id"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	messages, err := s.Store.Recent(r.URL.Query().Get("before"), pageSize)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	notes, err := s.Store.Active(assistant.Today(s.Assistant.Now()))
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	facts := []noted{}
	for _, n := range notes {
		if n.Kind == "fact" {
			facts = append(facts, noted{n.ID, n.Text, n.Created})
		}
	}
	timers, err := s.Store.Triggers()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	proposals, err := s.Assistant.Proposals()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	// Fill reads the store only, so it does not wait for a running exchange.
	fill, err := s.Assistant.Fill()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	seen, err := s.seen()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	waiting, err := s.Assistant.Waiting()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"messages": showAll(messages), "waiting": waiting, "seen": seen, "more": len(messages) == pageSize, "noted": facts, "fill": fill, "timers": timers,
		"proposals": proposals[:min(len(proposals), proposalLimit)]})
}

func (s *Server) notes(w http.ResponseWriter, _ *http.Request) {
	notes, err := s.Store.Notes()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"notes": notes})
}

func (s *Server) events(w http.ResponseWriter, _ *http.Request) {
	events, err := s.Store.Events()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"events": events})
}

// calendar is the feed the user subscribes to: the shared calendar only.
func (s *Server) calendar(w http.ResponseWriter, _ *http.Request) {
	stored, err := s.Store.LiveEvents()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	events := []calendar.Event{}
	for _, one := range stored {
		if one.Calendar != "shared" {
			continue
		}
		var found []calendar.Event
		if one.Repeat != "" {
			now := time.Now()
			found, err = calendar.Occurrences(one, now.AddDate(0, 0, -feedBack), now.AddDate(0, 0, feedAhead))
		} else {
			found = make([]calendar.Event, 1)
			found[0], err = calendar.FromStored(one, time.Local)
		}
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		events = append(events, found...)
	}
	data, err := calendar.Encode(events, time.Now())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	if _, err := w.Write(data); err != nil {
		log.Printf("write calendar: %v", err)
	}
}

func (s *Server) memory(w http.ResponseWriter, _ *http.Request) {
	memory, err := s.Assistant.Memory()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, memory)
}

func (s *Server) timers(w http.ResponseWriter, _ *http.Request) {
	timers, err := s.Store.Triggers()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reminders, err := s.Assistant.Reminders()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	brief, err := s.Assistant.NextBrief()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"timers": timers, "reminders": reminders, "brief_at": brief})
}

func (s *Server) cancelTimer(w http.ResponseWriter, r *http.Request) {
	switch err := s.Assistant.Cancel(r.PathValue("id")); {
	case errors.Is(err, assistant.ErrNoTimer):
		fail(w, http.StatusNotFound, err)
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	default:
		reply(w, http.StatusOK, map[string]string{})
	}
}

func (s *Server) proposals(w http.ResponseWriter, _ *http.Request) {
	proposals, err := s.Assistant.Proposals()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"proposals": proposals[:min(len(proposals), proposalLimit)]})
}

// decide takes the user's tap on a proposal.
func (s *Server) decide(approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch err := s.Assistant.Decide(r.PathValue("id"), approve); {
		case errors.Is(err, assistant.ErrNoProposal):
			fail(w, http.StatusNotFound, err)
		case errors.Is(err, assistant.ErrDecided), errors.Is(err, assistant.ErrOutdated):
			fail(w, http.StatusConflict, err)
		case errors.Is(err, assistant.ErrNotReached):
			fail(w, http.StatusBadGateway, err)
		case err != nil:
			fail(w, http.StatusInternalServerError, err)
		default:
			reply(w, http.StatusOK, map[string]string{})
		}
	}
}

func (s *Server) signals(w http.ResponseWriter, _ *http.Request) {
	signals, err := s.Store.RecentSignals(signalLimit)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"signals": signals})
}

func (s *Server) cards(w http.ResponseWriter, _ *http.Request) {
	cards, err := s.Assistant.Cards()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"cards": cards})
}

func (s *Server) hideCard(w http.ResponseWriter, r *http.Request) {
	switch err := s.Assistant.HideCard(r.PathValue("id")); {
	case errors.Is(err, assistant.ErrNoCard):
		fail(w, http.StatusNotFound, err)
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	default:
		reply(w, http.StatusOK, map[string]string{})
	}
}

func (s *Server) pushKey(w http.ResponseWriter, _ *http.Request) {
	if s.Push == nil {
		fail(w, http.StatusNotFound, errors.New("notifications are not set up"))
		return
	}
	reply(w, http.StatusOK, map[string]string{"key": s.Push.PublicKey()})
}

// subscribe takes a browser's PushSubscription.
func (s *Server) subscribe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}
	if s.Push == nil {
		fail(w, http.StatusNotFound, errors.New("notifications are not set up"))
		return
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	device := store.Subscription{Endpoint: in.Endpoint, P256dh: in.Keys.P256dh, Auth: in.Keys.Auth}
	if err := s.Push.Subscribe(device); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.Push.SendTo(r.Context(), "Daisy", "Notifications are on for this device.", device); err != nil {
		log.Print(err)
		fail(w, http.StatusBadGateway, err)
		return
	}
	reply(w, http.StatusOK, map[string]string{})
}

func (s *Server) fetches(w http.ResponseWriter, _ *http.Request) {
	fetches, err := s.Store.FetchLog(fetchLimit)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"fetches": fetches})
}

func (s *Server) cleanups(w http.ResponseWriter, _ *http.Request) {
	cleanups, err := s.Store.Cleanups()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"cleanups": cleanups})
}

func (s *Server) cleanup(w http.ResponseWriter, r *http.Request) {
	done, err := s.Assistant.Cleanup(context.WithoutCancel(r.Context()), "asked")
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"cleanups": done})
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	messages, err := s.Store.Search(r.URL.Query().Get("q"), searchLimit)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"messages": showAll(messages)})
}

func (s *Server) send(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Content string `json:"content"`
		Key     string `json:"key"` // the sender's own, the same if it sends this again
		Zone    string `json:"zone"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(in.Content) == "" {
		fail(w, http.StatusBadRequest, errors.New("content is empty"))
		return
	}
	if len(in.Key) > 64 {
		fail(w, http.StatusBadRequest, errors.New("key is too long"))
		return
	}
	if in.Zone != "" {
		if err := s.Assistant.SetZone(in.Zone); err != nil {
			log.Printf("time zone: %v", err) // no reason not to answer
		}
	}
	out, err := s.Assistant.SendOnce(r.Context(), in.Key, in.Content)
	exchanged(w, out, err)
}

// retry answers a message that got no reply.
func (s *Server) retry(w http.ResponseWriter, r *http.Request) {
	out, err := s.Assistant.Retry(r.Context(), r.PathValue("id"))
	if errors.Is(err, assistant.ErrNoRetry) {
		fail(w, http.StatusConflict, err)
		return
	}
	exchanged(w, out, err)
}

func exchanged(w http.ResponseWriter, out assistant.Exchange, err error) {
	body := map[string]any{"user": out.User, "reply": nil, "forgot": out.Forgot}
	if out.Reply != nil {
		body["reply"] = show(*out.Reply)
	}
	status := http.StatusOK
	if err != nil {
		log.Printf("reply: %v", err)
		status, body["error"] = http.StatusBadGateway, err.Error()
	}
	reply(w, status, body)
}

func (s *Server) forget(w http.ResponseWriter, r *http.Request) {
	warn, err := s.Assistant.Forget(r.PathValue("id"))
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
