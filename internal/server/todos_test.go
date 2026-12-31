package server

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTodos(t *testing.T) {
	_, h := setup(t, &fake{}, 1000)
	w := do(h, "POST", "/api/todos", `{"text":"milk","list":"Groceries","due":"2027-01-05"}`)
	var got struct {
		Todo struct{ ID, List string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 || got.Todo.List != "Groceries" {
		t.Fatal(w.Code, w.Body, err)
	}
	path := "/api/todos/" + got.Todo.ID
	for _, one := range []struct {
		method, path, body string
		code               int
		want               string
	}{
		{"GET", "/api/todos", "", 200, `"text":"milk","due":"2027-01-05"`},
		{"PATCH", path, `{"status":"done"}`, 200, `"done_at"`},
		{"PATCH", path, `{"status":"open","due":"","text":"oat milk"}`, 200, `"text":"oat milk","created_at"`},
		{"PATCH", path, `{"status":"gone"}`, 400, "status"},
		{"PATCH", path, `{"text":""}`, 400, "one line"},
		{"PATCH", "/api/todos/i0", `{"status":"done"}`, 404, ""},
		{"POST", "/api/todos", `{"text":"x","due":"soon"}`, 400, "yyyy-mm-dd"},
		{"POST", "/api/todos", `nonsense`, 400, ""},
	} {
		if w := do(h, one.method, one.path, one.body); w.Code != one.code || !strings.Contains(w.Body.String(), one.want) {
			t.Errorf("%s %s %s: %d %s", one.method, one.path, one.body, w.Code, w.Body)
		}
	}
	if w := do(h, "PATCH", path, `{"status":"done"}`, "Origin", "https://evil.test"); w.Code != 403 {
		t.Error("another site can tick things off:", w.Code)
	}
}
