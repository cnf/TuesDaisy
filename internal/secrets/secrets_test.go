package secrets

import (
	"strings"
	"testing"
)

func TestCensor(t *testing.T) {
	// Put together here, so that no scanner takes this file for a leak.
	long := strings.Repeat("aB3d", 12)
	hex := strings.Repeat("a1b2", 8)
	for _, one := range [][2]string{
		{"mine is gh" + "p_" + long + ".", "mine is <github token censored>."},
		{"github" + "_pat_" + long, "<github token censored>"},
		{"sk-" + "ant-" + long, "<anthropic key censored>"},
		{"sk-" + "or-v1-" + hex, "<openrouter key censored>"},
		{"(sk-" + "proj-" + long + ")", "(<api key censored>)"},
		{"fc-" + hex + " ok", "<firecrawl key censored> ok"},
		{"AK" + "IA" + strings.Repeat("A1", 8), "<aws key censored>"},
		{"-----BEGIN RSA PRIV" + "ATE KEY-----\\nabc\n-----END RSA PRIV" + "ATE KEY----- after", "<private key censored> after"},
		{"-----BEGIN PRIV" + "ATE KEY-----\nabc and it was cut", "<private key censored>"},
		{"eyJ" + long + ".eyJ" + long + "." + long, "<access token censored>"},
		{"try abcd-efgh-" + "ijkl-mnop", "try <app password censored>"},
		{"https://me:hunter@host.test/x", "https://me:<password censored>@host.test/x"},
		{"Password: bluehorse", "Password: <password censored>"},
		{`{"password": "blue horse"}`, `{"password": "<password censored> horse"}`},
		{"mijn wachtwoord is horse42!", "mijn wachtwoord is <password censored>"},
		{"API key = 12345abcde", "API key = <secret censored>"},
		{"?token=" + hex, "?token=<secret censored>"},
		{"Authorization: Bearer " + hex, "Authorization: Bearer <access token censored>"},
	} {
		got := (*Scanner)(nil).Censor(one[0])
		if got != one[1] {
			t.Errorf("%q", got)
		}
		if again := New().Censor(got); again != got {
			t.Errorf("not stable: %q", again)
		}
	}
	for _, fine := range []string{
		"my password is wrong", "the token is expired today", "a task-force for sk-learn-with-many-long-words",
		"https://host.test/a?key=1", "meet at 12:30, ref 12345678", "[me:0:5:12] Mon", "a secret is something nobody knows", "the password",
	} {
		if got := (*Scanner)(nil).Censor(fine); got != fine {
			t.Errorf("%q", got)
		}
	}
}

func TestOwnSecrets(t *testing.T) {
	s := New("abcdefghijklmnop", "short", " ", "abcdefghijklmnop-and-more", "a.c+e*g(i")
	for text, want := range map[string]string{
		"it is abcd efgh ijkl mnop ok": "it is <secret of this app censored> ok",
		"abcdefghijklmnop-and-more":    "<secret of this app censored>",
		"a.c+e*g(i":                    "<secret of this app censored>",
		"short":                        "short",
	} {
		if got := s.Censor(text); got != want {
			t.Errorf("%q", got)
		}
	}
	if got := New("short").Censor("short"); got != "short" {
		t.Errorf("%q", got)
	}
	s.Add("added while in use", "short")
	if got := s.Censor("short: added while in use, abcdefghijklmnop"); got != "short: <secret of this app censored>, <secret of this app censored>" {
		t.Errorf("%q", got)
	}
}
