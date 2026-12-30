package assistant

import (
	"fmt"
	"strings"
	"time"

	"tuesdaisy/internal/mail"
)

const maxQuoted = 20000 // characters of a mail put below a reply

// quoteWords makes quotes comparable: line breaks and spaces do not count.
func quoteWords(text string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(text, ">", " > ")), " ")
}

// checkQuotes sees to it that all that a draft quotes is in the mail it
// answers, so that nobody has words put in their mouth. Only whole words count:
// "I can" is not in "I cannot".
func checkQuotes(text, original string) error {
	original = " " + quoteWords(original) + " "
	var block []string
	check := func() error {
		quote := quoteWords(strings.Join(block, "\n"))
		block = nil
		if quote != "" && !strings.Contains(original, " "+quote+" ") {
			return fmt.Errorf("lines that start with > must be copied word for word from the mail that reply_to names, and without gaps; this is not in it: %q", quote)
		}
		return nil
	}
	for line := range strings.Lines(text) {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), ">"); ok {
			block = append(block, rest)
			continue
		}
		if err := check(); err != nil {
			return err
		}
	}
	return check()
}

// quoted is a mail as it goes below a reply. The line above it has no words, as
// the mail can be in any language.
func quoted(m mail.Message, loc *time.Location) string {
	text := []rune(strings.ReplaceAll(m.Text, "\r\n", "\n"))
	if len(text) > maxQuoted {
		text, m.Cut = text[:maxQuoted], true
	}
	whole := string(text)
	if m.Cut {
		whole += "\n[\u2026]"
	}
	var b strings.Builder
	b.WriteString(strings.Join(strings.Fields(m.From), " ") + ", " + m.At.In(loc).Format("2006-01-02 15:04") + ":")
	for line := range strings.SplitSeq(whole, "\n") {
		b.WriteString("\n>")
		if line != "" && !strings.HasPrefix(line, ">") {
			b.WriteString(" ")
		}
		b.WriteString(line)
	}
	return b.String()
}
