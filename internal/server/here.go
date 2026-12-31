package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"tuesdaisy/internal/assistant"
	"tuesdaisy/internal/places"
)

func (s *Server) hereRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/here", s.setHere)
	mux.HandleFunc("DELETE /api/here", s.forgetHere)
	mux.HandleFunc("GET /api/here/spots", s.spots)
}

// setHere takes where the user is and answers with their places around it.
func (s *Server) setHere(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Lat *float64 `json:"lat"`
		Lon *float64 `json:"lon"`
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&in)
	if err != nil || in.Lat == nil || in.Lon == nil {
		fail(w, http.StatusBadRequest, errors.New("give lat and lon"))
		return
	}
	if err := s.Assistant.SetHere(*in.Lat, *in.Lon); err != nil {
		placeFailed(w, err)
		return
	}
	near, err := s.Assistant.NearHere()
	if err != nil {
		placeFailed(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"near": near})
}

func (s *Server) forgetHere(w http.ResponseWriter, _ *http.Request) {
	s.Assistant.ForgetHere()
	reply(w, http.StatusOK, map[string]string{})
}

// spots asks the map what is right there, which takes the exact position.
func (s *Server) spots(w http.ResponseWriter, r *http.Request) {
	found, err := s.Assistant.Spots(r.Context())
	switch {
	case errors.Is(err, assistant.ErrNoHere):
		fail(w, http.StatusConflict, err)
	case err != nil:
		fail(w, http.StatusBadGateway, err)
	default:
		reply(w, http.StatusOK, map[string]any{"matches": append([]places.Match{}, found...)})
	}
}
