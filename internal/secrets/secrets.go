// Package secrets takes keys and passwords out of text, so that they do not reach
// a model. It knows the usual forms and the secrets the program itself has. A
// password in plain words, without a hint that it is one, cannot be recognised.
package secrets

import (
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

const minOwn = 8 // characters; a shorter value would hit ordinary words

// kind is a form of secret. If the expression has a group, only that is taken out.
type kind struct {
	name  string
	form  *regexp.Regexp
	digit bool // only if there is a digit in it, as words can look the same
}

// The first that matches names it, so special forms go before general ones.
var kinds = []kind{
	{"private key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY(?: BLOCK)?-----[\s\S]*?(?:-----END [A-Z ]*PRIVATE KEY(?: BLOCK)?-----|\z)`), false},
	{"github token", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{40,})`), false},
	{"gitlab token", regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`), false},
	{"anthropic key", regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}`), false},
	{"openrouter key", regexp.MustCompile(`\bsk-or-[A-Za-z0-9_-]{20,}`), false},
	{"api key", regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}`), true},
	{"stripe key", regexp.MustCompile(`\b[rs]k_(?:live|test)_[A-Za-z0-9]{16,}`), false},
	{"aws key", regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`), false},
	{"google key", regexp.MustCompile(`\b(?:AIza[A-Za-z0-9_-]{35}|ya29\.[A-Za-z0-9_-]{20,}|GOCSPX-[A-Za-z0-9_-]{20,})`), false},
	{"slack token", regexp.MustCompile(`\bxox[abeoprs]-[A-Za-z0-9-]{10,}`), false},
	{"tailscale key", regexp.MustCompile(`\btskey-[A-Za-z0-9-]{16,}`), false},
	{"firecrawl key", regexp.MustCompile(`\bfc-[a-f0-9]{32}\b`), false},
	{"hugging face token", regexp.MustCompile(`\bhf_[A-Za-z0-9]{30,}`), false},
	{"npm token", regexp.MustCompile(`\bnpm_[A-Za-z0-9]{30,}`), false},
	{"telegram token", regexp.MustCompile(`\b[0-9]{8,10}:[A-Za-z0-9_-]{35}\b`), false},
	{"access token", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]*`), false},
	{"private calendar link", regexp.MustCompile(`https?://calendar\.google\.com/calendar/ical/[^\s<>"']+/private-[^\s<>"']+`), false},
	{"app password", regexp.MustCompile(`\b[a-z]{4}-[a-z]{4}-[a-z]{4}-[a-z]{4}\b`), false},
	{"password", regexp.MustCompile(`://[^\s/:@<>"']+:([^\s/@<>"']+)@`), false},
	{"access token", regexp.MustCompile(`(?i)\bbearer\s+([a-z0-9._~+/=-]{16,})`), true},
	{"password", regexp.MustCompile(`(?i)(?:password|passwd|passphrase|passcode|wachtwoord)["']?\s*[:=]\s*["']?([^\s<>"']{4,})`), false},
	{"password", regexp.MustCompile(`(?i)(?:password|passwd|passphrase|passcode|wachtwoord)\s+is\s+["']?([^\s<>"']{4,})`), true},
	{"secret", regexp.MustCompile(`(?i)(?:api[ _-]?key|access[ _-]?key|secret|token)["']?\s*(?:[:=]|\bis\b)\s*["']?([^\s<>"']{8,})`), true},
}

// Scanner takes secrets out. A nil Scanner knows only the usual forms.
type Scanner struct {
	mu    sync.Mutex // guards forms
	forms []string
	own   atomic.Pointer[regexp.Regexp]
}

// New also knows some secrets by their value, see Add.
func New(values ...string) *Scanner {
	s := &Scanner{}
	s.Add(values...)
	return s
}

// Add has it know more secrets by their value, also while it is in use. They are
// found with spaces in them as well, as app passwords are often written.
func (s *Scanner) Add(values ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, value := range values {
		value = strings.TrimSpace(value)
		if len([]rune(value)) < minOwn {
			continue
		}
		var form strings.Builder
		for i, r := range []rune(value) {
			if i > 0 {
				form.WriteString(" ?")
			}
			form.WriteString(regexp.QuoteMeta(string(r)))
		}
		if !slices.Contains(s.forms, form.String()) {
			s.forms = append(s.forms, form.String())
		}
	}
	if len(s.forms) == 0 {
		return
	}
	// The longest first, as one can be the start of another.
	slices.SortFunc(s.forms, func(a, b string) int { return len(b) - len(a) })
	s.own.Store(regexp.MustCompile(strings.Join(s.forms, "|")))
}

// Censor puts a mark that says what it was in place of each secret. Text that has
// been censored stays as it is.
func (s *Scanner) Censor(text string) string {
	if s != nil {
		if own := s.own.Load(); own != nil {
			text = own.ReplaceAllString(text, "<secret of this app censored>")
		}
	}
	for _, k := range kinds {
		text = k.censor(text)
	}
	return text
}

func (k kind) censor(text string) string {
	found := k.form.FindAllStringSubmatchIndex(text, -1)
	if found == nil {
		return text
	}
	var b strings.Builder
	end := 0
	for _, at := range found {
		from, to := at[len(at)-2], at[len(at)-1]
		if k.digit && !strings.ContainsAny(text[from:to], "0123456789") {
			continue
		}
		b.WriteString(text[end:from] + "<" + k.name + " censored>")
		end = to
	}
	return b.String() + text[end:]
}
