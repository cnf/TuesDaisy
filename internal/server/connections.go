package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"tuesdaisy/internal/connect"
	"tuesdaisy/internal/store"
)

func (s *Server) connectionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/connections", s.connections)
	mux.HandleFunc("POST /api/connections/reset", s.resetConnections)
	mux.HandleFunc("POST /api/connections/documents", s.saveFolder(false))
	mux.HandleFunc("PUT /api/connections/documents/{name}", s.saveFolder(true))
	mux.HandleFunc("DELETE /api/connections/documents/{name}", s.removeFolder)
	mux.HandleFunc("PUT /api/connections/music", s.saveMusic(connect.MusicService))
	mux.HandleFunc("DELETE /api/connections/music", s.removeMusic(connect.MusicService))
	mux.HandleFunc("PUT /api/connections/plex", s.saveMusic(connect.PlexService))
	mux.HandleFunc("DELETE /api/connections/plex", s.removeMusic(connect.PlexService))
	mux.HandleFunc("POST /api/connections/plex/signin", s.signInPlex)
	mux.HandleFunc("POST /api/connections/folders", s.mailFolders)
	mux.HandleFunc("POST /api/connections/mail", s.addMail)
	mux.HandleFunc("PUT /api/connections/mail/{name}", s.changeMail)
	mux.HandleFunc("DELETE /api/connections/mail/{name}", s.removeMail)
	mux.HandleFunc("POST /api/connections/calendars", s.addCalendar)
	mux.HandleFunc("POST /api/connections/calendars/find", s.findCalendars)
	mux.HandleFunc("PUT /api/connections/calendars/{name}", s.changeCalendar)
	mux.HandleFunc("DELETE /api/connections/calendars/{name}", s.removeCalendar)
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

// accountIn reads an account from a request. No error repeats any of it.
func accountIn[T connect.Mail | connect.Calendar | connect.Folder | connect.Music](w http.ResponseWriter, r *http.Request) (in T, ok bool) {
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&in) != nil {
		fail(w, http.StatusBadRequest, errors.New("that is not an account"))
		return in, false
	}
	return in, true
}

// trouble is what went wrong last, if nothing went well since.
func trouble(u store.Usage) string {
	if u.Bad.After(u.OK) {
		return u.Problem
	}
	return ""
}

func (s *Server) connections(w http.ResponseWriter, _ *http.Request) {
	used, _, err := s.Store.Usage(time.Now())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	all, problem := s.Connections.List()
	for i, one := range all {
		all[i].Problem = cmp.Or(one.Problem, trouble(used[connect.MailService+one.Name]))
	}
	calendars := s.Connections.Calendars()
	for i, one := range calendars {
		calendars[i].Problem = cmp.Or(one.Problem, trouble(used[one.Service()]))
	}
	folders := s.Connections.Documents()
	for i, one := range folders {
		folders[i].Problem = cmp.Or(one.Problem, trouble(used[connect.DocumentService+one.Name]))
	}
	servers := map[string]*connect.ShownMusic{}
	for _, service := range []string{connect.MusicService, connect.PlexService} {
		one := s.Connections.Music(service)
		if one != nil {
			one.Problem = cmp.Or(one.Problem, trouble(used[service]))
		}
		servers[service] = one
	}
	out := map[string]any{"mail": all, "calendars": calendars, "documents": folders, "music": servers[connect.MusicService], "plex": servers[connect.PlexService], "locked": errors.Is(problem, connect.ErrLocked)}
	if problem != nil {
		out["problem"] = problem.Error()
	}
	reply(w, http.StatusOK, out)
}

func (s *Server) resetConnections(w http.ResponseWriter, _ *http.Request) {
	connected(w, s.Connections.StartOver(), map[string]string{})
}

func (s *Server) saveFolder(change bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if in, ok := accountIn[connect.Folder](w, r); ok {
			if change {
				in.Name = r.PathValue("name")
			}
			connected(w, s.Connections.SaveFolder(r.Context(), in, change), map[string]string{})
		}
	}
}

func (s *Server) removeFolder(w http.ResponseWriter, r *http.Request) {
	connected(w, s.Connections.RemoveFolder(r.PathValue("name")), map[string]string{})
}

func (s *Server) saveMusic(service string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if in, ok := accountIn[connect.Music](w, r); ok {
			connected(w, s.Connections.SaveMusic(r.Context(), service, in), map[string]string{})
		}
	}
}

func (s *Server) removeMusic(service string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		connected(w, s.Connections.RemoveMusic(service), map[string]string{})
	}
}

func (s *Server) signInPlex(w http.ResponseWriter, r *http.Request) {
	if in, ok := accountIn[connect.Music](w, r); ok {
		page, err := s.Connections.SignInPlex(r.Context(), in)
		connected(w, err, map[string]string{"page": page})
	}
}

func (s *Server) mailFolders(w http.ResponseWriter, r *http.Request) {
	if in, ok := accountIn[connect.Mail](w, r); ok {
		found, err := s.Connections.Folders(r.Context(), in)
		connected(w, err, map[string]any{"folders": found})
	}
}

func (s *Server) addMail(w http.ResponseWriter, r *http.Request) {
	if in, ok := accountIn[connect.Mail](w, r); ok {
		connected(w, s.Connections.Add(r.Context(), in), map[string]string{})
	}
}

func (s *Server) changeMail(w http.ResponseWriter, r *http.Request) {
	if in, ok := accountIn[connect.Mail](w, r); ok {
		in.Name = r.PathValue("name")
		connected(w, s.Connections.Change(r.Context(), in), map[string]string{})
	}
}

func (s *Server) removeMail(w http.ResponseWriter, r *http.Request) {
	connected(w, s.Connections.Remove(r.PathValue("name")), map[string]string{})
}

func (s *Server) findCalendars(w http.ResponseWriter, r *http.Request) {
	if in, ok := accountIn[connect.Calendar](w, r); ok {
		found, err := s.Connections.Find(r.Context(), in)
		connected(w, err, map[string]any{"calendars": found})
	}
}

func (s *Server) addCalendar(w http.ResponseWriter, r *http.Request) {
	if in, ok := accountIn[connect.Calendar](w, r); ok {
		connected(w, s.Connections.AddCalendar(r.Context(), in), map[string]string{})
	}
}

func (s *Server) changeCalendar(w http.ResponseWriter, r *http.Request) {
	if in, ok := accountIn[connect.Calendar](w, r); ok {
		in.Name = r.PathValue("name")
		connected(w, s.Connections.ChangeCalendar(r.Context(), in), map[string]string{})
	}
}

func (s *Server) removeCalendar(w http.ResponseWriter, r *http.Request) {
	connected(w, s.Connections.RemoveCalendar(r.PathValue("name")), map[string]string{})
}
