package assistant

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"

	"tuesdaisy/internal/trains"
)

func TestPageWords(t *testing.T) {
	f, _ := withData(t)
	data := f.Data
	f.Data, f.Trains = nil, nil
	if got := f.pageWords(); !strings.Contains(got, "- Ticket:") || strings.Contains(got, "Panel") {
		t.Fatal(got)
	}
	f.Data = data
	if got := f.pageWords(); !strings.Contains(got, "- Comparison:") || strings.Contains(got, "- Trains:") {
		t.Fatal(got)
	}
	var err error
	if f.Trains, err = trains.New("transitous", ""); err != nil {
		t.Fatal(err)
	}
	f.send(t, "what is a panel?")
	system := f.chat.seen[len(f.chat.seen)-1].Messages[0].Content
	// The user reads the same names in the docs, which the Nix build leaves out.
	docs, err := os.ReadFile("../../docs/using-daisy.md")
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		t.Fatal(err)
	}
	for _, name := range []string{"Card", "Ticket", "Approval", "Panel", "Trains", "List", "Comparison", "Menu"} {
		if !strings.Contains(system, "- "+name+":") || (!missing && !strings.Contains(string(docs), "**"+name+"**")) {
			t.Error(name)
		}
	}
}
