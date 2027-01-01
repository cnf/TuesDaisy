package alexandria

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClient(t *testing.T) {
	var bodies []string
	status, answer := http.StatusOK, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		bodies = append(bodies, r.Header.Get("X-Request-Id")+" "+string(data))
		if r.Header.Get("Authorization") != "Bearer k" {
			t.Error("no key")
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()
	c := New("k", srv.URL)
	c.Block = []string{"bad"}
	answer = `{"data":{"alexandria":[{"creditsCost":0,"data":{"items":[
		{"provider":"good","capability":"a/b","creditsCost":1,"billing":{"maxCredits":7},"options":[{"name":"q","type":"string","required":true}]},
		{"provider":"free","capability":"x"},{"provider":"bad","capability":"a"},{"provider":"firecrawl","capability":"terms/accept","creditsCost":0}]}}]}}`
	tools, err := c.Find(t.Context(), "things")
	if err != nil || len(tools) != 2 || tools[0].Credits != 7 || !tools[0].Inputs[0].Required || !tools[1].Unpriced {
		t.Fatal(tools, err)
	}
	if one, err := c.Tool(t.Context(), "good", "a/b"); err != nil || one.Credits != 7 || len(bodies) != 1 {
		t.Fatal(one, err, len(bodies))
	}
	for _, bad := range [][2]string{{"bad", "a"}, {"firecrawl", "find-tools"}, {"firecrawl", "terms/accept"}, {"good", "terms/accept"}, {"good", "Terms/accept"}, {"Firecrawl", "x"}, {"good", "../x"}, {"", ""}} {
		if _, err := c.Run(t.Context(), "", bad[0], bad[1], nil); !errors.As(err, new(Refusal)) {
			t.Error(bad, err)
		}
	}
	if len(bodies) != 1 {
		t.Fatal(bodies)
	}
	answer = `{"data":{"alexandria":[{"creditsCost":5,"data":{"x":1}}]}}`
	got, err := c.Run(t.Context(), "p1", "good", "a/b", json.RawMessage(`{"q":"x"}`))
	if err != nil || got.Credits != 5 || string(got.Data) != `{"x":1}` || bodies[1] != `p1 {"alexandria":{"capability":"a/b","options":{"q":"x"},"provider":"good"}}` {
		t.Fatal(got, err, bodies)
	}
	for _, one := range []struct {
		status       int
		answer, want string
		refused      bool
	}{
		{200, `{"data":{"alexandria":[{"error":{"code":"BAD","message":"no city"}}]}}`, "BAD no city", true},
		{403, `{"code":"THIRD_PARTY_DATA_TERMS_REQUIRED","error":"x"}`, "user must accept", true},
		{429, `{}`, "too many requests", true},
		{402, `{}`, "too few credits", true},
		{400, `{"error":{"message":"wrong"}}`, "answered 400: wrong", true},
		{200, `nonsense`, "no sense", false},
	} {
		status, answer = one.status, one.answer
		_, err := c.Run(t.Context(), "", "good", "a/b", nil)
		if err == nil || !strings.Contains(err.Error(), one.want) || errors.As(err, new(Refusal)) != one.refused {
			t.Error(one, err)
		}
	}
}

func TestTrim(t *testing.T) {
	long := strings.Repeat("x", 400)
	got := Trim(json.RawMessage(`{"name":"A & B","id":12345678901234567890,"image_url":"u","photos":["p"],"token":"`+long+`","none":null,"empty":"","list":[]}`), 1000)
	if got != `{"id":12345678901234567890,"name":"A & B"}` {
		t.Fatal(got)
	}
	// All lists get shorter, so that a long one does not push out the next.
	many := "[" + strings.TrimSuffix(strings.Repeat(`"word word",`, 500), ",") + "]"
	got = Trim(json.RawMessage(`{"filters":`+many+`,"results":`+many+`}`), 1500)
	if len(got) > 1500 || !strings.Contains(got, `"results":["word word"`) || !strings.Contains(got, "more not shown") {
		t.Fatal(got)
	}
	if got := Trim(json.RawMessage(`"`+strings.Repeat("a b ", 900)+`"`), 100); len(got) > 120 || !strings.HasSuffix(got, "(cut off)") {
		t.Fatal(got)
	}
}
