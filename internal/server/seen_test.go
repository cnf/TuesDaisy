package server

import (
	"strings"
	"testing"
)

func TestSeen(t *testing.T) {
	_, h := setup(t, &fake{}, 1000)
	if w := do(h, "GET", "/api/messages", ""); !strings.Contains(w.Body.String(), `"seen":null`) {
		t.Fatal(w.Body)
	}
	for _, at := range []string{"2026-01-02T10:00:00Z", "2026-01-01T10:00:00Z"} {
		if w := do(h, "POST", "/api/seen", `{"at":"`+at+`"}`); w.Code != 200 || !strings.Contains(w.Body.String(), "2026-01-02T10:00:00Z") {
			t.Fatal(w.Code, w.Body)
		}
	}
	if w := do(h, "GET", "/api/messages", ""); !strings.Contains(w.Body.String(), "2026-01-02T10:00:00Z") {
		t.Fatal(w.Body)
	}
	if w := do(h, "POST", "/api/seen", `{"at":"9999-01-01T00:00:00Z"}`); w.Code != 200 || strings.Contains(w.Body.String(), "9999") {
		t.Fatal(w.Code, w.Body)
	}
	if w := do(h, "POST", "/api/seen", `{"at":"soon"}`); w.Code != 400 {
		t.Fatal(w.Code)
	}
}
