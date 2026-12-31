package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"tuesdaisy/internal/applemaps"
	"tuesdaisy/internal/assistant"
)

func (s *Server) importRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/places/guide", s.readGuide)
	mux.HandleFunc("POST /api/places/import", s.importPlace)
}

// readGuide shows what is in a link to a guide of Apple Maps. Nothing is kept.
func (s *Server) readGuide(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Link string `json:"link"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	guide, err := s.Assistant.Apple.ReadGuide(r.Context(), in.Link)
	switch {
	case errors.Is(err, applemaps.ErrLink):
		fail(w, http.StatusBadRequest, err)
	case err != nil:
		fail(w, http.StatusBadGateway, err)
	default:
		reply(w, http.StatusOK, guide)
	}
}

// importPlace keeps one place of a guide. The page asks for them one by one.
func (s *Server) importPlace(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Guide string         `json:"guide"`
		Item  applemaps.Item `json:"item"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	p, added, err := s.Assistant.ImportPlace(r.Context(), in.Guide, in.Item)
	switch {
	case errors.Is(err, applemaps.ErrGone):
		fail(w, http.StatusNotFound, err)
	case errors.Is(err, assistant.ErrPlace):
		placeFailed(w, err)
	case err != nil:
		fail(w, http.StatusBadGateway, err)
	default:
		reply(w, http.StatusOK, map[string]any{"place": p, "added": added})
	}
}
