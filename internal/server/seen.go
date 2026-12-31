package server

import (
	"encoding/json"
	"net/http"
	"time"
)

const seenState = "seen" // state: a seen

// seen is the time of the newest message the user has seen, and when that was.
// It is kept here so that what was read on one device is old on the others too.
type seen struct {
	At time.Time `json:"at"`
	On time.Time `json:"on"`
}

func (s *Server) seen() (*seen, error) {
	text, err := s.Store.State(seenState)
	if err != nil || text == "" {
		return nil, err
	}
	var out seen
	return &out, json.Unmarshal([]byte(text), &out)
}

func (s *Server) see(w http.ResponseWriter, r *http.Request) {
	var in seen
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	old, err := s.seen()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	now := time.Now().UTC()
	// Nothing after now can have been seen, and it never goes back.
	if in.At.After(now) {
		in.At = now
	}
	if old == nil || in.At.After(old.At) {
		old = &seen{At: in.At, On: now}
		data, err := json.Marshal(old)
		if err == nil {
			err = s.Store.SetState(seenState, string(data))
		}
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}
	reply(w, http.StatusOK, map[string]any{"seen": old})
}
