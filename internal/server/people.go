package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"tuesdaisy/internal/people"
)

// Member is someone with a Daisy of their own here, as the owner sees them.
type Member struct {
	people.Person
	Problem string `json:"problem,omitempty"`
}

// Household is what the owner can do about who is let in.
type Household interface {
	People() []Member
	Add(login, name string) error
	Remove(id string) error
	Erase(id string) error
}

func (s *Server) peopleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/me", s.me)
	mux.HandleFunc("GET /api/people", s.ownerOnly(s.people))
	mux.HandleFunc("POST /api/people", s.ownerOnly(s.addPerson))
	mux.HandleFunc("DELETE /api/people/{id}", s.ownerOnly(s.removePerson))
	mux.HandleFunc("DELETE /api/people/{id}/data", s.ownerOnly(s.erasePerson))
}

func (s *Server) me(w http.ResponseWriter, _ *http.Request) {
	reply(w, http.StatusOK, map[string]bool{"owner": s.Household != nil})
}

// ownerOnly refuses everyone else: only the owner's server has a Household.
func (s *Server) ownerOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Household == nil {
			fail(w, http.StatusForbidden, errors.New("only the owner of this Daisy can do that"))
			return
		}
		next(w, r)
	}
}

func (s *Server) people(w http.ResponseWriter, _ *http.Request) {
	reply(w, http.StatusOK, map[string]any{"people": s.Household.People()})
}

func (s *Server) addPerson(w http.ResponseWriter, r *http.Request) {
	var in struct{ Login, Name string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	changedPeople(w, s.Household.Add(in.Login, in.Name))
}

func (s *Server) removePerson(w http.ResponseWriter, r *http.Request) {
	changedPeople(w, s.Household.Remove(r.PathValue("id")))
}

func (s *Server) erasePerson(w http.ResponseWriter, r *http.Request) {
	changedPeople(w, s.Household.Erase(r.PathValue("id")))
}

func changedPeople(w http.ResponseWriter, err error) {
	switch {
	case err == nil:
		reply(w, http.StatusOK, map[string]string{})
	case errors.Is(err, people.ErrInput):
		fail(w, http.StatusBadRequest, err)
	case errors.Is(err, people.ErrNone):
		fail(w, http.StatusNotFound, err)
	default:
		fail(w, http.StatusInternalServerError, err)
	}
}
