package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"tuesdaisy/internal/assistant"
	"tuesdaisy/internal/places"
	"tuesdaisy/internal/store"
)

func (s *Server) placeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/places", s.places)
	mux.HandleFunc("GET /api/places/find", s.findPlaces)
	mux.HandleFunc("POST /api/places", s.addPlace)
	mux.HandleFunc("PUT /api/places/{id}", s.changePlace)
	mux.HandleFunc("DELETE /api/places/{id}", s.removePlace)
}

func (s *Server) places(w http.ResponseWriter, _ *http.Request) {
	all, err := s.Store.Places()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"places": append([]store.Place{}, all...)})
}

// findPlaces looks on the map, which sends the words to a service outside.
func (s *Server) findPlaces(w http.ResponseWriter, r *http.Request) {
	text := strings.TrimSpace(r.URL.Query().Get("q"))
	if text == "" || len(text) > 300 {
		fail(w, http.StatusBadRequest, errors.New("give the name of a place"))
		return
	}
	found, err := s.Assistant.Places.Find(r.Context(), text)
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"matches": append([]places.Match{}, found...)})
}

func placeFailed(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, assistant.ErrPlace):
		fail(w, http.StatusBadRequest, err)
	case errors.Is(err, assistant.ErrNoPlace):
		fail(w, http.StatusNotFound, err)
	default:
		fail(w, http.StatusInternalServerError, err)
	}
}

// keepPlace reads a place and has it kept.
func keepPlace(w http.ResponseWriter, r *http.Request, keep func(store.Place) (store.Place, error)) {
	var in store.Place
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	p, err := keep(in)
	if err != nil {
		placeFailed(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"place": p})
}

func (s *Server) addPlace(w http.ResponseWriter, r *http.Request) {
	keepPlace(w, r, s.Assistant.AddPlace)
}

func (s *Server) changePlace(w http.ResponseWriter, r *http.Request) {
	keepPlace(w, r, func(p store.Place) (store.Place, error) { return s.Assistant.ChangePlace(r.PathValue("id"), p) })
}

func (s *Server) removePlace(w http.ResponseWriter, r *http.Request) {
	warn, err := s.Assistant.RemovePlace(r.PathValue("id"))
	if err != nil {
		placeFailed(w, err)
		return
	}
	if warn != nil {
		log.Print(warn)
	}
	reply(w, http.StatusOK, map[string]string{})
}
