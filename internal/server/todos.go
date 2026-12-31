package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"tuesdaisy/internal/assistant"
	"tuesdaisy/internal/store"
)

func (s *Server) todos(w http.ResponseWriter, _ *http.Request) {
	all, err := s.Assistant.Todos()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"todos": all})
}

// todo answers with an item, or says why there is none.
func todo(w http.ResponseWriter, t store.Todo, err error) {
	switch {
	case err == nil:
		reply(w, http.StatusOK, map[string]any{"todo": t})
	case errors.Is(err, assistant.ErrTodo):
		fail(w, http.StatusBadRequest, err)
	case errors.Is(err, assistant.ErrNoTodo):
		fail(w, http.StatusNotFound, err)
	case errors.Is(err, store.ErrTodoChanged):
		fail(w, http.StatusConflict, err)
	default:
		fail(w, http.StatusInternalServerError, err)
	}
}

func (s *Server) addTodo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		List string `json:"list"`
		Text string `json:"text"`
		Due  string `json:"due"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	t, err := s.Assistant.AddTodo(in.List, in.Text, in.Due)
	todo(w, t, err)
}

func (s *Server) changeTodo(w http.ResponseWriter, r *http.Request) {
	var in assistant.TodoEdit
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	t, err := s.Assistant.ChangeTodo(r.PathValue("id"), in)
	todo(w, t, err)
}
