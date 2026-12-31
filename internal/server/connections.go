package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"tuesdaisy/internal/connect"
)

func (s *Server) connectionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/connections", s.connections)
	mux.HandleFunc("POST /api/connections/reset", s.resetConnections)
	mux.HandleFunc("POST /api/connections/folders", s.mailFolders)
	mux.HandleFunc("POST /api/connections/mail", s.addMail)
	mux.HandleFunc("PUT /api/connections/mail/{name}", s.changeMail)
	mux.HandleFunc("DELETE /api/connections/mail/{name}", s.removeMail)
	mux.HandleFunc("POST /api/connections/mail/{name}/move", s.moveMail)
}

// connected answers a change, or says why there is none.
func connected(w http.ResponseWriter, err error, body any) {
	switch {
	case err == nil:
		reply(w, http.StatusOK, body)
	case errors.Is(err, connect.ErrInput):
		fail(w, http.StatusBadRequest, err)
	case errors.Is(err, connect.ErrNone):
		fail(w, http.StatusNotFound, err)
	case errors.Is(err, connect.ErrThere), errors.Is(err, connect.ErrLocked):
		fail(w, http.StatusConflict, err)
	case errors.Is(err, connect.ErrConnect):
		// Not logged, as it is a typing mistake most of the time.
		reply(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
	default:
		fail(w, http.StatusInternalServerError, err)
	}
}

// mailIn reads an account from a request. No error repeats any of it.
func mailIn(w http.ResponseWriter, r *http.Request) (in connect.Mail, ok bool) {
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&in) != nil {
		fail(w, http.StatusBadRequest, errors.New("that is not a mail account"))
		return in, false
	}
	return in, true
}

func (s *Server) connections(w http.ResponseWriter, _ *http.Request) {
	used, _, err := s.Store.Usage(time.Now())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	all, problem := s.Connections.List()
	for i, one := range all {
		if u := used[connect.MailService+one.Name]; one.Problem == "" && u.Bad.After(u.OK) {
			all[i].Problem = u.Problem
		}
	}
	out := map[string]any{"mail": all, "locked": errors.Is(problem, connect.ErrLocked)}
	if problem != nil {
		out["problem"] = problem.Error()
	}
	reply(w, http.StatusOK, out)
}

func (s *Server) resetConnections(w http.ResponseWriter, _ *http.Request) {
	connected(w, s.Connections.StartOver(), map[string]string{})
}

func (s *Server) mailFolders(w http.ResponseWriter, r *http.Request) {
	if in, ok := mailIn(w, r); ok {
		found, err := s.Connections.Folders(r.Context(), in)
		connected(w, err, map[string]any{"folders": found})
	}
}

func (s *Server) addMail(w http.ResponseWriter, r *http.Request) {
	if in, ok := mailIn(w, r); ok {
		connected(w, s.Connections.Add(r.Context(), in), map[string]string{})
	}
}

func (s *Server) changeMail(w http.ResponseWriter, r *http.Request) {
	if in, ok := mailIn(w, r); ok {
		in.Name = r.PathValue("name")
		connected(w, s.Connections.Change(r.Context(), in), map[string]string{})
	}
}

func (s *Server) removeMail(w http.ResponseWriter, r *http.Request) {
	connected(w, s.Connections.Remove(r.PathValue("name")), map[string]string{})
}

func (s *Server) moveMail(w http.ResponseWriter, r *http.Request) {
	left, err := s.Connections.Move(r.Context(), r.PathValue("name"))
	connected(w, err, map[string]string{"left": left})
}
