package assistant

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/mail"
	"tuesdaisy/internal/mail/mailtest"
	"tuesdaisy/internal/model"
)

type watched struct {
	*fixture
	fake *mailtest.Fake
	told []string
}

func withWatch(t *testing.T) *watched {
	t.Helper()
	f := &watched{fixture: setup(t)} // Monday 2027-06-07 12:00, brief off
	fake, box := mailtest.New(t, "personal")
	box.For, box.New, box.Brief = "my own mail", true, true
	f.fake = fake
	f.change(func(c *Connections) { c.Mail = []*mail.Account{box} })
	f.Notify = func(_ context.Context, text string) { f.told = append(f.told, text) }
	f.look(t, 0)
	return f
}

// look goes on in time, looks, and returns what the user was told.
func (f *watched) look(t *testing.T, later time.Duration) string {
	t.Helper()
	f.now, f.told = f.now.Add(later), nil
	if err := f.watchMail(t.Context()); err != nil {
		t.Log(err)
	}
	return strings.Join(f.told, "|")
}

func (f *watched) put(subject string) {
	f.fake.Put("INBOX", f.now, "From: Lena <lena@x.test>\nSubject: "+subject+"\n\nBody of "+subject+"\n")
}

func TestNewMail(t *testing.T) {
	f := withWatch(t)
	if got := f.look(t, 10*time.Minute); got != "" || len(f.tidy.seen) != 0 {
		t.Fatal("a model was asked about nothing:", got)
	}
	f.now = f.now.Add(time.Minute)
	f.put("One")
	f.put("Two")
	f.put("Three")
	f.tidy.then(say(`{"mails":[{"n":1,"verdict":"pressing","line":"She waits <now>."},{"n":2,"verdict":"mention","line":"A question."},{"n":3,"verdict":"quiet","line":"x"}]}`))
	if got := f.look(t, 9*time.Minute); got != "\U0001F4EC This looks pressing:\n- Lena: One (personal)\n  She waits (now)." {
		t.Fatalf("%q", got)
	}
	r := f.tidy.seen[0]
	if in := last(r); !strings.Contains(in, "Body of One") || !strings.Contains(in, usualPressing) || !strings.Contains(in, "my own mail") || len(r.Tools) != 0 ||
		!strings.HasPrefix(r.Messages[0].Content, "You sort new mail for the user of a personal assistant.") {
		t.Fatal(in)
	}
	if got := f.look(t, 10*time.Minute); got != "" || len(f.tidy.seen) != 1 {
		t.Fatal("told twice:", got)
	}
	// The rest comes at the next time that is set, once.
	if got := f.look(t, 2*time.Hour); got != "\U0001F4EC Mail that can wait:\n- Lena: Two (personal)\n  A question.\n\nAnd 1 more, nothing special." {
		t.Fatalf("%q", got)
	}
	if got := f.look(t, 10*time.Minute); got != "" {
		t.Fatal(got)
	}
	if !strings.Contains(f.texts(t), "This looks pressing") {
		t.Fatal("not in the chat")
	}
}

func TestNoMailAtNight(t *testing.T) {
	f := withWatch(t)
	f.look(t, 7*time.Hour) // 19:00, nothing to sum up
	f.now = time.Date(2027, 6, 7, 23, 30, 0, 0, time.Local)
	f.put("Late")
	if got := f.look(t, 10*time.Minute); got != "" || len(f.tidy.seen) != 0 {
		t.Fatal(got)
	}
	// Someone who writes is awake.
	f.send(t, "cannot sleep")
	f.tidy.then(say(`{"mails":[{"n":1,"verdict":"pressing","line":""}]}`))
	if got := f.look(t, time.Minute); !strings.Contains(got, "Late") {
		t.Fatal(got)
	}
	// With a brief it is quiet until that is done, and what it covered is not told again.
	if err := f.Store.SetSetting(briefTime, "10:00", "10:00", f.now, dayStart(f.now)); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.SetState(briefedOn, "2027-06-07"); err != nil {
		t.Fatal(err)
	}
	f.now = time.Date(2027, 6, 8, 9, 0, 0, 0, time.Local)
	f.put("Early")
	asked := len(f.tidy.seen)
	if got := f.look(t, 30*time.Minute); got != "" || len(f.tidy.seen) != asked {
		t.Fatal(got)
	}
	f.now = time.Date(2027, 6, 8, 10, 0, 0, 0, time.Local)
	f.chat.then(call("mail_list", args(`{"account":"personal"}`)), say("Quiet day."))
	f.RunDue(t.Context())
	f.now = f.now.Add(time.Minute)
	f.put("Next")
	f.tidy.then(say(`{"mails":[{"n":1,"verdict":"pressing","line":""}]}`))
	if got := f.look(t, time.Minute); !strings.Contains(got, "Next") || strings.Contains(got, "Early") {
		t.Fatal(got)
	}
}

func TestMailThatCannotBeJudged(t *testing.T) {
	f := withWatch(t)
	f.now = f.now.Add(time.Minute)
	f.put("One")
	down := func(model.Request) (model.Message, error) { return model.Message{}, errors.New("406") }
	f.tidy.then(down, say("no idea"), down)
	for range 3 {
		if got := f.look(t, 10*time.Minute); got != "" {
			t.Fatal(got)
		}
	}
	if got := f.look(t, 2*time.Hour); !strings.Contains(got, "- Lena: One (personal)") || len(f.tidy.seen) != 3 {
		t.Fatal(got, len(f.tidy.seen))
	}
}

func TestMailSettings(t *testing.T) {
	f := withWatch(t)
	for value, want := range map[string]string{"9:00,  18:30": "09:00, 18:30", "OFF": "off"} {
		if got, err := cleanTimes(value); err != nil || got != want {
			t.Error(got, err)
		}
	}
	for _, bad := range []string{"", "noon", "9:00,", "1:00,2:00,3:00,4:00,5:00,6:00,7:00"} {
		if _, err := cleanTimes(bad); err == nil {
			t.Error(bad)
		}
	}
	if got := f.do(t, "change_setting", `{"key":"pressing_mail","value":"Only Lena."}`); !strings.Contains(got, "Only Lena.") || !strings.Contains(f.mailRights(), "change pressing_mail") {
		t.Fatal(got)
	}
	f.put("One")
	f.tidy.then(say(`{"mails":[]}`))
	f.look(t, time.Minute)
	if in := last(f.tidy.seen[0]); !strings.Contains(in, "Only Lena.") {
		t.Fatal(in)
	}
	if !lastTime("off", f.now).IsZero() {
		t.Fatal("off")
	}
}
