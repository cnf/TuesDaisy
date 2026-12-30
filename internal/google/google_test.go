package google_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"tuesdaisy/internal/calendar"
	"tuesdaisy/internal/google"
	"tuesdaisy/internal/google/googletest"
)

func TestNew(t *testing.T) {
	if c, err := google.New("x", "", ""); c != nil || err != nil || c.Refresh(context.Background(), time.Now()) != nil || c.Events(time.Now(), time.Now()) != nil {
		t.Fatal(c, err)
	}
	f, _ := googletest.New(t)
	for _, bad := range [][2]string{{f.Key, ""}, {"", "me"}, {"secret-text", "me"}, {`{"type":"service_account","private_key":"secret-text"}`, "me"},
		{strings.Replace(f.Key, "BEGIN PRIVATE", "BEGIN secret-text", 1), "me"}} {
		if _, err := google.New("x", bad[0], bad[1]); err == nil || strings.Contains(err.Error(), "secret-text") {
			t.Error(err)
		}
	}
}

func TestRead(t *testing.T) {
	f, c := googletest.New(t)
	now := time.Date(2027, 6, 7, 12, 0, 0, 0, time.UTC)
	if c.Problem(now, now, now) == "" {
		t.Fatal("unread calendar must be reported")
	}
	f.Put("a", googletest.Event{"summary": "Trip <b>", "start": googletest.Event{"date": "2027-06-08"}, "end": googletest.Event{"date": "2027-06-10"}})
	f.Put("b", googletest.Event{"start": googletest.Event{"dateTime": "2027-06-08T09:00:00+02:00"}, "end": googletest.Event{"dateTime": "2027-06-08T10:00:00+02:00"}, "status": "tentative"})
	f.Put("c", googletest.Event{"start": googletest.Event{"date": "2027-06-08"}, "end": googletest.Event{"date": "2027-06-09"}, "status": "cancelled"})
	if err := c.Refresh(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	got := c.Events(now, now.AddDate(0, 0, 7))
	if len(got) != 2 || got[0].Title != "Trip (b)" || !got[0].AllDay || got[0].End.Day() != 10 || got[1].Start.Hour() != 7 || !got[1].Tentative || got[1].ID != "g:b" {
		t.Fatalf("%+v", got)
	}
	// What a feed has as well shows once; other things in the feed stay.
	feed := c.Without([]calendar.Event{{UID: "a@google.com", Start: now, End: now.Add(time.Hour)}, {UID: "x", Start: now, End: now}, {UID: "a@google.com", Start: now.AddDate(-1, 0, 0), End: now.AddDate(-1, 0, 0)}})
	if len(feed) != 2 {
		t.Fatal(feed)
	}
	f.Fail(403)
	err := c.Refresh(context.Background(), now)
	if err == nil || !strings.Contains(err.Error(), "daisy@robot.test") || strings.Contains(err.Error(), "me@mail") || len(c.Events(now, now.AddDate(0, 0, 7))) != 2 {
		t.Fatal(err)
	}
	if c.Problem(now, now, now) != "" || !strings.Contains(c.Problem(now, now, now.AddDate(2, 0, 0)), "only known") || !strings.Contains(c.Problem(now.Add(3*time.Hour), now, now), "out of date") {
		t.Fatal("problem")
	}
}
