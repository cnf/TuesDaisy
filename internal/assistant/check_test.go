package assistant

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"tuesdaisy/internal/google/googletest"
	"tuesdaisy/internal/model"
	"tuesdaisy/internal/store"
)

func TestSmartAsks(t *testing.T) {
	f, fake := withGoogle(t)
	withWeb(t, f)
	f.Connected().Outside[0].Smart = true
	const move = `{"id":"g:dentist","start":"2027-06-10 10:00"}`
	for name, answer := range map[string]func(model.Request) (model.Message, error){
		"no":        say(`{"why":"x","asked":false}`),
		"unclear":   say("ok"),
		"no answer": say(`{"why":"x"}`),
		"both":      say(`{"asked":true} or {"asked":false}`),
		"text":      say(`{"asked":"true"}`),
		"failed":    func(model.Request) (model.Message, error) { return model.Message{}, errors.New("406") },
	} {
		f.tidy.then(answer)
		if got := f.do(t, "calendar_change", move); !strings.Contains(got, "not done yet") || fake.Writes() != 0 {
			t.Fatal(name, got)
		}
		if err := f.Decide(f.proposals(t)[0].ID, false); err != nil {
			t.Fatal(name, err)
		}
	}
	// After reading the web it is not even asked.
	asked := len(f.tidy.seen)
	f.chat.then(call("web_search", args(`{"query":"q"}`)), call("calendar_change", args(`{"id":"g:dentist","start":"2027-06-10 11:00"}`)), say("ok"))
	f.send(t, "look it up")
	if fake.Writes() != 0 || len(f.tidy.seen) != asked {
		t.Fatal("web")
	}
	if err := f.Decide(f.proposals(t)[0].ID, false); err != nil {
		t.Fatal(err)
	}
	f.tidy.then(say("```json\n{\"why\":\"x\",\"asked\":true}\n```"))
	if got := f.do(t, "calendar_change", move); !strings.HasPrefix(got, "done") || fake.Writes() != 1 || f.proposals(t)[0].Status != store.Direct {
		t.Fatal(got)
	}
}

func TestWhatTheCheckSees(t *testing.T) {
	f, fake := withGoogle(t)
	f.Connected().Outside[0].Smart = true
	fake.Put("other", googletest.Event{"summary": "dentist, check", "start": googletest.Event{"date": "2027-07-20"}, "end": googletest.Event{"date": "2027-07-21"}})
	fake.Put("far", googletest.Event{"summary": "Holiday", "start": googletest.Event{"date": "2027-07-20"}, "end": googletest.Event{"date": "2027-07-21"}})
	if err := f.Connected().Outside[0].Refresh(t.Context(), f.now); err != nil {
		t.Fatal(err)
	}
	f.chat.then(say("Daisy's own words"))
	f.send(t, "I hate the dentist")
	f.tidy.then(say(`{"asked":true}`), say(`{"asked":true}`))
	const add = `{"title":"Walk","start":"2027-06-09 10:00","end":"2027-06-09 11:00","calendar":"google"}`
	f.chat.then(call("calendar_add", args(add)), call("calendar_change", args(`{"id":"g:dentist","start":"2027-06-10 10:00"}`)), say("ok"))
	f.send(t, "dentist an hour later please")
	if len(f.tidy.seen) != 2 {
		t.Fatal(len(f.tidy.seen))
	}
	r := f.tidy.seen[1]
	var in checkInput
	if err := json.Unmarshal([]byte(last(r)), &in); err != nil {
		t.Fatal(err)
	}
	if len(in.Messages) != 2 || !strings.HasSuffix(in.Messages[1], "] dentist an hour later please") || in.For != "appointments" || !strings.HasPrefix(in.Now, "Mon 2027-06-07 ") {
		t.Fatalf("%+v", in)
	}
	if len(in.Done) != 1 || !strings.Contains(in.Done[0], "Walk") || !strings.Contains(in.Change, "\nto: Thu 2027-06-10 10:00-10:30") {
		t.Fatalf("%+v", in)
	}
	others := strings.Join(in.Others, "|")
	if !strings.Contains(others, "dentist, check") || !strings.Contains(others, "Yoga") || strings.Contains(others, "Holiday") || strings.Contains(others, "09:00") {
		t.Fatal(others)
	}
	if strings.Contains(last(r), "own words") || len(r.Tools) != 0 || !strings.HasPrefix(r.Messages[0].Content, "You check one calendar change ") {
		t.Fatal(r)
	}
	// A message too long to show whole is not judged.
	f.chat.then(call("calendar_add", args(add)), say("ok"))
	f.send(t, strings.Repeat("x", checkChars+1))
	if len(f.tidy.seen) != 2 || f.proposals(t)[0].Status != store.Pending {
		t.Fatal("judged")
	}
}
