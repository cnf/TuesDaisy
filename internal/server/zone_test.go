package server

import "testing"

func TestSetZone(t *testing.T) {
	s, h := setup(t, &fake{}, 1000)
	for body, code := range map[string]int{`{"zone":"Europe/London"}`: 200, `{"zone":"Mars/Base"}`: 400, `{}`: 400, `x`: 400} {
		if w := do(h, "POST", "/api/zone", body); w.Code != code {
			t.Error(body, w.Code, w.Body)
		}
	}
	do(h, "POST", "/api/messages", `{"content":"hi","zone":"Asia/Tokyo"}`)
	if got := s.Assistant.Zone().String(); got != "Asia/Tokyo" {
		t.Error(got)
	}
	do(h, "POST", "/api/messages", `{"content":"hi","zone":"Mars/Base"}`)
	if got := s.Assistant.Zone().String(); got != "Asia/Tokyo" {
		t.Error(got)
	}
}
