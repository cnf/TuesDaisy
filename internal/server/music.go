package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"tuesdaisy/internal/assistant"
)

func (s *Server) musicRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/music", s.nowPlaying)
	mux.HandleFunc("POST /api/music", s.pressMusic)
	mux.HandleFunc("GET /api/music/cover/{key}", s.musicCover)
}

// nowPlaying is apart from the cards, which must not wait for another server.
func (s *Server) nowPlaying(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusOK, map[string]any{"playing": s.Assistant.NowPlaying(r.Context())})
}

// musicCover passes on a picture, as the page may load nothing from elsewhere.
func (s *Server) musicCover(w http.ResponseWriter, r *http.Request) {
	c, err := s.Assistant.MusicCover(r.Context(), r.PathValue("key"))
	if err != nil {
		// Not logged: the page shows a plain tile instead.
		reply(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", c.Type)
	w.Header().Set("Cache-Control", "private, max-age=86400") // the key changes with the picture
	_, _ = w.Write(c.Data)
}

// pressMusic takes the user's tap on a button of the card.
func (s *Server) pressMusic(w http.ResponseWriter, r *http.Request) {
	in := struct {
		ID     string `json:"id"`
		Action string `json:"action"`
		Volume int    `json:"volume"`
	}{Volume: -1}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	switch err := s.Assistant.PressMusic(r.Context(), in.ID, in.Action, in.Volume); {
	case errors.Is(err, assistant.ErrNoCard):
		fail(w, http.StatusNotFound, err)
	case errors.Is(err, assistant.ErrMusicButton):
		fail(w, http.StatusBadRequest, err)
	case err != nil:
		fail(w, http.StatusBadGateway, err)
	default:
		reply(w, http.StatusOK, map[string]string{})
	}
}
