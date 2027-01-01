package server

import (
	"errors"
	"io"
	"net/http"

	"tuesdaisy/internal/assistant"
)

// upload takes a file that the user adds to the chat. Its body is the file.
func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, assistant.MaxUpload))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, errors.New("that file is too big"))
		return
	}
	id, err := s.Assistant.Upload(r.Context(), r.URL.Query().Get("name"), data)
	switch {
	case errors.Is(err, assistant.ErrUpload):
		fail(w, http.StatusBadRequest, err)
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	default:
		reply(w, http.StatusOK, map[string]string{"id": id})
	}
}
