package documents

import (
	"context"
	"errors"
	"testing"
	"time"

	"tuesdaisy/internal/documents/davtest"
)

func TestManage(t *testing.T) {
	server, files := davtest.New(t)
	files["a.txt"], files["b.txt"] = "A", "B"
	f, err := New("n", server.URL+"/docs", "u", "p", "")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := f.Move(ctx, "a.txt", "c.txt"); err == nil {
		t.Fatal("moved without the right")
	}
	f.Manage = true
	if err := f.Move(ctx, "a.txt", "b.txt"); !errors.Is(err, ErrThere) || files["b.txt"] != "B" {
		t.Fatal(err, files)
	}
	at, err := f.Remove(ctx, "a.txt", time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC))
	if err != nil || at != "Trash/20270102-030405 a.txt" || files[at] != "A" {
		t.Fatal(at, err, files)
	}
	if found, _, err := f.Find(ctx, "", "txt"); err != nil || len(found) != 1 {
		t.Fatal("the trash was searched", found, err)
	}
}
