package server

import (
	"encoding/json"
	"strings"
	"testing"
	"tuesdaisy/internal/store"
)

func TestRender(t *testing.T) {
	got := render("**Roy Bridge:**\n- **Tue:** sleet\n- Wed\n\n| a | b |\n|:--|--:|\n| 1 | 2 |\n\nfirst\nsecond ~~old~~ https://x.test/p")
	for _, want := range []string{"<strong>Roy Bridge:</strong>", "<li><strong>Tue:</strong> sleet</li>", `<th align="left">a</th>`, "first<br>", "<del>old</del>",
		`<a href="https://x.test/p" target="_blank" rel="noopener noreferrer">https://x.test/p</a>`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
}

func TestRenderIsRestricted(t *testing.T) {
	for in, c := range map[string]struct{ want, never []string }{
		"<script>alert(1)</script>":                       {[]string{"&lt;script&gt;"}, []string{"<script"}},
		"a <img src=x onerror=alert(1)> b":                {[]string{"&lt;img"}, []string{"<img"}},
		"![chart](https://evil.test/?q=secret)":           {[]string{`<a href="https://evil.test/?q=secret"`, ">chart</a> (evil.test)"}, []string{"<img"}},
		"![](https://evil.test/a.png)":                    {[]string{">image</a>"}, []string{"<img"}},
		"[![logo](https://a.test/l.png)](https://b.test)": {[]string{">logo</a> (b.test)"}, []string{"<img", "a.test"}},
		"[click](javascript:alert(1))":                    {[]string{"click"}, []string{"javascript:"}},
		"<javascript:alert(1)>":                           {nil, []string{`href="javascript:`}},
		"[d](data:text/html,<b>x</b>)":                    {nil, []string{`href="data:`, "<b>"}},
		"[bbc.co.uk](https://evil.test/bbc.co.uk)":        {[]string{"</a> (evil.test)"}, nil},
		"[**x.test** page](https://x.test/p)":             {[]string{"</a></p>"}, []string{"(x.test)"}},
	} {
		got := render(in)
		for _, want := range c.want {
			if !strings.Contains(got, want) {
				t.Errorf("%s: no %q in %s", in, want, got)
			}
		}
		for _, never := range c.never {
			if strings.Contains(got, never) {
				t.Errorf("%s: %q in %s", in, never, got)
			}
		}
	}
}

func TestShowsAList(t *testing.T) {
	m := store.Message{Role: "assistant", Content: "Here.\n\nLamps:\n- Lamp", List: `{"title":"Lamps","items":[{"title":"Lamp"}],"from":5}`}
	data, err := json.Marshal(show(m))
	if err != nil || !strings.Contains(string(data), `"list":{"title":"Lamps"`) || strings.Contains(show(m).HTML, "Lamp") {
		t.Fatal(string(data), err)
	}
	m.List = `{"from":99}`
	if got := show(m); got.List != nil || !strings.Contains(got.HTML, "Lamp") {
		t.Fatal(got)
	}
}
