package parse

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// small is a PDF of two pages, made here so that none has to be kept.
func small() []byte {
	var b strings.Builder
	var at []int
	add := func(body string) {
		at = append(at, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(at), body)
	}
	b.WriteString("%PDF-1.4\n")
	add("<</Type/Catalog/Pages 2 0 R>>")
	add("<</Type/Pages/Kids[3 0 R 5 0 R]/Count 2/MediaBox[0 0 200 200]/Resources<</Font<</F 7 0 R>>>>>>")
	for i, word := range []string{"first", "second"} {
		add(fmt.Sprintf("<</Type/Page/Parent 2 0 R/Contents %d 0 R>>", 4+2*i))
		text := "BT /F 12 Tf 20 100 Td (" + word + ") Tj ET"
		add(fmt.Sprintf("<</Length %d>>\nstream\n%s\nendstream", len(text), text))
	}
	add("<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>")
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, n := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", n)
	}
	fmt.Fprintf(&b, "trailer\n<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, xref)
	return []byte(b.String())
}

func TestExtract(t *testing.T) {
	all, ctx := Local(), context.Background()
	got, err := all.Extract(ctx, "a.pdf", small(), []int{2, 9})
	if err != nil || got.Total != 2 || len(got.Pages) != 1 || !strings.Contains(got.Pages[2], "second") {
		t.Fatal(got, err)
	}
	long := strings.Repeat(strings.Repeat("x", 100)+"\n", 70)
	got, err = all.Extract(ctx, "a.txt", []byte(long), nil)
	if err != nil || got.Total != 3 || got.Pages[1]+got.Pages[2]+got.Pages[3] != long {
		t.Fatal(got.Total, err)
	}
	if _, err := all.Extract(ctx, "a.bin", []byte{0, 1, 2}, nil); !errors.Is(err, ErrUnreadable) {
		t.Fatal(err)
	}
	if _, err := all.Extract(ctx, "a.pdf", []byte("%PDF-nonsense"), nil); err == nil {
		t.Fatal("read a damaged file")
	}
}

func TestLiteParse(t *testing.T) {
	up := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, header, err := r.FormFile("file")
		if !up || err != nil || r.URL.Path != "/lp/parse" || header.Filename != "file.pdf" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = io.WriteString(w, `{"pages":[{"pageNum":1,"text":"one"},{"pageNum":2,"text":"two"}]}`)
	}))
	defer server.Close()
	service, err := NewLiteParse(server.URL + "/lp/")
	if err != nil {
		t.Fatal(err)
	}
	all := append(Extractors{service}, Local()...)
	got, err := all.Extract(context.Background(), "Private Name.PDF", small(), []int{2})
	if err != nil || got.Total != 2 || got.Pages[2] != "two" || len(got.Pages) != 1 {
		t.Fatal(got, err)
	}
	up = false
	got, err = all.Extract(context.Background(), "a.pdf", small(), []int{2})
	if err != nil || !strings.Contains(got.Pages[2], "second") || !strings.Contains(got.Note, "service failed") {
		t.Fatal(got, err)
	}
}
