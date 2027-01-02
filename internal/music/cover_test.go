package music

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const png = "\x89PNG\r\n\x1a\nmade up"

func TestCover(t *testing.T) {
	art, body, asked := "", png, []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_, _ = fmt.Fprintf(w, `[{"player_id":"k","name":"Kitchen","available":true,"playback_state":"playing","current_media":{"title":"Song","image_url":%q}}]`, art)
			return
		}
		if r.Header.Get("Authorization") != "" {
			t.Error("the token went along")
		}
		asked = append(asked, r.URL.String())
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()
	id := strings.Repeat("0a", 32)
	get := func(address string) (Cover, error) {
		t.Helper()
		art = address
		c, err := New(srv.URL, "t")
		if err != nil {
			t.Fatal(err)
		}
		key := c.Playing(t.Context())[0].Cover
		if strings.Contains(key, "/") {
			t.Error("the page gets the address:", key)
		}
		got, err := c.Cover(t.Context(), key)
		if again, err2 := c.Cover(t.Context(), key); err == nil && (err2 != nil || string(again.Data) != string(got.Data)) {
			t.Error(err2)
		}
		return got, err
	}
	// The server's own name for itself is not asked, but the address typed in.
	got, err := get("http://10.9.9.9:8095/imageproxy/" + id + "?size=512&fmt=jpg")
	if err != nil || got.Type != "image/png" || string(got.Data) != png {
		t.Fatal(got, err)
	}
	if len(asked) != 1 || asked[0] != "/imageproxy/"+id+"?size=512&fmt=jpg" {
		t.Error("not asked once:", asked)
	}
	asked = nil
	// Others must not lead into the user's network.
	for _, address := range []string{"", srv.URL + "/other.png", srv.URL + "/imageproxy/../api", "file:///etc/passwd", "x"} {
		if _, err := get(address); !errors.Is(err, ErrNoCover) {
			t.Error(address, err)
		}
	}
	if len(asked) != 0 {
		t.Error("asked:", asked)
	}
	for _, body = range []string{`<svg xmlns="http://www.w3.org/2000/svg"><script/></svg>`, "<html>", "", png + strings.Repeat("x", maxCover)} {
		if _, err := get(srv.URL + "/imageproxy/" + id); !errors.Is(err, ErrNoCover) {
			t.Error("passed on what is no picture:", err)
		}
	}
}
