package home

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tuesdaisy/internal/store"
)

func TestNew(t *testing.T) {
	if c, err := New("", "", "", ""); c != nil || err != nil || c.Sources() != nil {
		t.Fatal(c, err)
	}
	for _, bad := range [][4]string{
		{"", "k", "a.b=c", ""},
		{"hass.test", "k", "a.b=c", ""},
		{"https://hass.test", "", "a.b=c", ""},
		{"https://hass.test", "k", "", ""},
		{"https://hass.test", "k", "a.b", ""},
		{"https://hass.test", "k", "a.b/../x=c", ""},
		{"https://hass.test", "k", "", "frank"},
	} {
		if _, err := New(bad[0], bad[1], bad[2], bad[3]); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestRead(t *testing.T) {
	states := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state, ok := states[strings.TrimPrefix(r.URL.Path, "/api/states/")]
		switch {
		case r.Method != http.MethodGet:
			t.Error("wrote:", r.Method)
		case r.Header.Get("Authorization") != "Bearer secret":
			w.WriteHeader(http.StatusUnauthorized)
		case !ok:
			w.WriteHeader(http.StatusNotFound)
		case state == "redirect":
			http.Redirect(w, r, "/api/states/person.me", http.StatusFound)
		default:
			_, _ = io.WriteString(w, `{"state":"`+state+`","last_changed":"2027-06-07T05:30:00.5+00:00"}`)
		}
	}))
	defer srv.Close()
	c, err := New(srv.URL+"/", "secret", "alarm_control_panel.home=armed_night, binary_sensor.phone=on", "person.me")
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ alarm, phone, person, want string }{
		{"armed_night", "on", "home", "asleep asleep home"},
		{"disarmed", "off", "not_home", "awake awake away"},
		{"armed_home", "unavailable", "Work", "awake away"},
		{"triggered", "unknown", "unknown", ""},
	} {
		states["alarm_control_panel.home"], states["binary_sensor.phone"], states["person.me"] = step.alarm, step.phone, step.person
		got, err := c.Read(context.Background())
		var names []string
		for _, s := range got {
			names = append(names, s.Name)
		}
		if err != nil || strings.Join(names, " ") != step.want {
			t.Errorf("%+v: %v %v", step, names, err)
		}
	}
	// One that fails leaves the others, and no error shows the token.
	delete(states, "binary_sensor.phone")
	states["alarm_control_panel.home"], states["person.me"] = "redirect", "home"
	got, err := c.Read(context.Background())
	if len(got) != 1 || got[0].Name != store.Home || got[0].At.Minute() != 30 || err == nil || !strings.Contains(err.Error(), "302") || strings.Contains(err.Error(), "secret") {
		t.Fatal(got, err)
	}
	c.token = "wrong"
	if _, err := c.Read(context.Background()); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatal(err)
	}
}
