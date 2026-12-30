package server

import (
	"errors"
	"net/http"

	"tuesdaisy/internal/assistant"
)

func (s *Server) choice(w http.ResponseWriter, _ *http.Request) {
	c, err := s.Assistant.Choice()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"choice": c})
}

// chosen answers what was done with a choice.
func chosen(w http.ResponseWriter, err error, otherwise int) {
	switch {
	case errors.Is(err, assistant.ErrNoChoice):
		fail(w, http.StatusNotFound, err)
	case err != nil:
		fail(w, otherwise, err)
	default:
		reply(w, http.StatusOK, map[string]string{})
	}
}

func (s *Server) pick(w http.ResponseWriter, r *http.Request) {
	chosen(w, s.Assistant.Pick(r.PathValue("id")), http.StatusInternalServerError)
}

func (s *Server) dismiss(w http.ResponseWriter, r *http.Request) {
	chosen(w, s.Assistant.Dismiss(r.PathValue("id")), http.StatusInternalServerError)
}

// moreChoice asks the service behind the choice, so it is only for a tap.
func (s *Server) moreChoice(later bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		chosen(w, s.Assistant.More(r.Context(), r.PathValue("id"), later), http.StatusBadGateway)
	}
}
