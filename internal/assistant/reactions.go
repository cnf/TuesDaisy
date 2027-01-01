package assistant

import (
	"fmt"
	"strings"

	"tuesdaisy/internal/store"
)

// Reactions are the emoji the user can put on a reply, and what each says.
// They give weight only and never approve anything.
var Reactions = map[string]string{
	"❤️": "liked it",
	"👍":  "agrees",
	"👎":  "did not like it",
	"😂":  "found it funny",
	"👌":  "acknowledged",
}

const reactedChars = 80 // characters of a reply that say which one is meant

// reactionLines tells of the reactions on the replies in view. It goes with the
// newest message, so that the log as sent stays as it was.
func reactionLines(recent []store.Message) string {
	var b strings.Builder
	for _, m := range recent {
		if m.Reaction == "" {
			continue
		}
		text := []rune(strings.Join(strings.Fields(m.Content), " "))
		if len(text) > reactedChars {
			text = append(text[:reactedChars], '…')
		}
		fmt.Fprintf(&b, "%s (%s): %q\n", m.Reaction, Reactions[m.Reaction], string(text))
	}
	if b.Len() == 0 {
		return ""
	}
	return "The user's reactions to your replies. They show how a reply was taken, and never approve or ask for anything:\n" + b.String()
}
