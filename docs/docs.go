// Package docs has the user's documentation, so that Daisy can look up how she is
// used, in the version that is running.
package docs

import (
	"embed"
	"regexp"
	"strings"
)

//go:embed using-daisy.md calendars.md mail.md connections.md getting-started.md safety.md configuration.md
var files embed.FS

// Section is a part of a page, with the smaller headings below it.
type Section struct {
	Name string // the page and the heading, such as "mail: Passwords"
	Text string
}

// Links within the docs lead nowhere in a chat. Those to the web stay.
var inner = regexp.MustCompile(`\[([^\]]+)\]\((?:[^)h]|h[^)t])[^)]*\)`)

// Sections are all parts, in the order of the pages above.
var Sections = read("using-daisy", "calendars", "mail", "connections", "getting-started", "safety", "configuration")

func read(pages ...string) (out []Section) {
	for _, page := range pages {
		data, err := files.ReadFile(page + ".md")
		if err != nil {
			panic(err) // it is in the program, or this does not compile
		}
		text := inner.ReplaceAllString(string(data), "$1")
		for part := range strings.SplitSeq("\n"+text, "\n## ") {
			heading, _, _ := strings.Cut(strings.TrimLeft(part, "\n# "), "\n")
			out = append(out, Section{page + ": " + heading, strings.TrimSpace(part)})
		}
	}
	return out
}
