package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"tuesdaisy/internal/archive"
	"tuesdaisy/internal/assistant"
)

// react keeps an emoji on a reply. No model is asked.
func (s *Server) react(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Emoji string `json:"emoji"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if _, known := assistant.Reactions[in.Emoji]; !known && in.Emoji != "" {
		fail(w, http.StatusBadRequest, errors.New("not one of the reactions"))
		return
	}
	found, err := s.Store.React(r.PathValue("id"), in.Emoji)
	switch {
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	case !found:
		fail(w, http.StatusNotFound, archive.ErrNotFound)
	default:
		reply(w, http.StatusOK, map[string]string{})
	}
}
