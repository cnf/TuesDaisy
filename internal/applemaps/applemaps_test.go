package applemaps

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"tuesdaisy/internal/places"
)

type fake func(*http.Request) (int, string, string) // status, where to, body

func (f fake) RoundTrip(r *http.Request) (*http.Response, error) {
	status, to, body := f(r)
	res := &http.Response{StatusCode: status, Status: http.StatusText(status), Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}
	if to != "" {
		res.Header.Set("Location", to)
	}
	return res, nil
}

func text(n byte, s string) string {
	return string(binary.AppendUvarint([]byte{n<<3 | 2}, uint64(len(s)))) + s
}

func number(n byte, v uint64) string { return string(binary.AppendUvarint([]byte{n << 3}, v)) }

func float(n byte, v float64) string {
	return string(binary.LittleEndian.AppendUint64([]byte{n<<3 | 1}, math.Float64bits(v)))
}

const big = "14302252854247868942" // more than JavaScript can count to

var sample = text(1, "Food & café") + text(2, number(1, 9902)+number(2, 14302252854247868942)) +
	text(2, text(3, "Church Street 1, Inverness, UK")+text(4, float(1, 57.48)+float(2, -4.23))+text(5, "Leakey's?>~"))

const page = `<meta property="place:location:latitude" content="39.00"><meta property="place:location:longitude" content="-92.29"><meta property="og:title" content="Barn &amp; Co">
<script id="shell-props" type="application/json">{"initialState":{"placeCache":{"` + big + `":{"component":[{"value":"odd"},{"value":[{"entity":{"localizedCategory":[{},{"localizedName":[{"stringValue":"Arts"}]},{"localizedName":[{"stringValue":"Theater"}]}]}}]},
{"value":[{"addressObject":{"formattedAddressLines":["2900 E Nifong Blvd","Columbia, MO  65201","United States"],"getDisplayLocality":"Columbia","countryName":"United States"}}]}]}}}}</script>`

func TestReadGuide(t *testing.T) {
	c := New()
	std := base64.StdEncoding.EncodeToString([]byte(sample))
	web := base64.RawURLEncoding.EncodeToString([]byte(sample))
	c.Use(fake(func(r *http.Request) (int, string, string) {
		if r.URL.Host != "maps.apple" {
			t.Error("asked", r.URL)
		}
		if r.URL.Path == "/away" {
			return 301, "https://evil.test/?user=" + web, ""
		}
		return 301, "https://maps.apple.com/guides?user=" + web, ""
	}))
	for _, link := range []string{"https://maps.apple.com/guides?user=" + web, "https://guides.apple.com/?ug=" + std, "https://guides.apple.com/?ug=" + url.QueryEscape(std), "Look at this: https://maps.apple/p/abc"} {
		g, err := c.ReadGuide(t.Context(), link)
		if err != nil || g.Name != "Food & café" || len(g.Items) != 2 || g.Items[0].ID != big {
			t.Fatal(link, g, err)
		}
		if p := g.Items[1]; p.ID != "" || p.Name != "Leakey's?>~" || p.Lat != 57.48 || p.Lon != -4.23 {
			t.Fatal(p)
		}
	}
	for _, link := range []string{"", "x", "https://evil.test/?user=" + web, "http://maps.apple.com/guides?user=" + web, "https://maps.apple/away", "https://maps.apple.com/guides?curated=1",
		"https://maps.apple.com/guides?user=!!", "https://maps.apple.com/guides?user=" + web[:len(web)-9]} {
		if g, err := c.ReadGuide(t.Context(), link); !errors.Is(err, ErrLink) {
			t.Error(link, g, err)
		}
	}
}

func TestReadPlace(t *testing.T) {
	c := New()
	to := ""
	c.Use(fake(func(r *http.Request) (int, string, string) {
		if r.URL.Host != "maps.apple" {
			t.Error("asked", r.URL)
		}
		return 301, to, ""
	}))
	pin := func(name, address string) Item {
		return Item{Match: places.Match{Name: name, Address: address, Lat: 57.48, Lon: -4.23}}
	}
	for link, want := range map[string]Item{
		"https://maps.apple.com/place?auid=" + big + "&name=x":                      {ID: big},
		"https://maps.apple.com/place?place-id=IF149E70A3B3C4CB2":                   {ID: "IF149E70A3B3C4CB2"},
		"https://maps.apple.com/place?coordinate=57.48,-4.23&name=My%20Bench":       pin("My Bench", ""),
		"https://maps.apple.com/place?coordinate=57.48,-4.23&address=1%20Mill,Town": pin("1 Mill", "1 Mill,Town"),
		"https://maps.apple.com/?ll=57.48,-4.23&q=Mill":                             pin("Mill", ""),
		"https://maps.apple.com/place?coordinate=57.48,-4.23":                       pin("Dropped pin", ""),
	} {
		to = link
		for _, text := range []string{link, "Look: https://maps.apple/p/abc"} {
			g, err := c.ReadGuide(t.Context(), text)
			if err != nil || !g.Single || g.Name != "" || len(g.Items) != 1 || g.Items[0] != want {
				t.Error(link, g, err)
			}
		}
	}
	for _, rest := range []string{"place?place-id=my-location", "place?auid=x", "place?coordinate=NaN,1", "place?coordinate=91,1", "place?name=x", "directions?ll=1,2", ""} {
		if g, err := c.ReadGuide(t.Context(), "https://maps.apple.com/"+rest); !errors.Is(err, ErrLink) {
			t.Error(rest, g, err)
		}
	}
}

func FuzzDecode(f *testing.F) {
	f.Add(base64.RawURLEncoding.EncodeToString([]byte(sample)))
	f.Fuzz(func(_ *testing.T, text string) { _, _ = decode(text) })
}

func TestLook(t *testing.T) {
	c := New()
	c.Pause = 0
	answer, status, to := page, 200, ""
	c.Use(fake(func(r *http.Request) (int, string, string) {
		if r.URL.Host != host {
			t.Error("asked", r.URL)
		}
		if r.URL.Query().Has("auid") && to != "" {
			return 302, to, ""
		}
		return status, "", answer
	}))
	want := "Barn & Co|theater|2900 E Nifong Blvd, Columbia, MO  65201, United States|Columbia|United States"
	for _, to = range []string{"", "https://maps.apple.com/place?place-id=I1"} {
		m, err := c.Look(t.Context(), big)
		if got := strings.Join([]string{m.Name, m.Kind, m.Address, m.Area, m.Country}, "|"); err != nil || got != want || m.Lat != 39 || m.Lon != -92.29 {
			t.Fatal(got, m, err)
		}
	}
	// By its other ID, which is not what the page lists it under.
	to = ""
	if m, err := c.Look(t.Context(), "IF149E70A3B3C4CB2"); err != nil || m.Area != "Columbia" {
		t.Fatal(m, err)
	}
	to = "https://evil.test/"
	if _, err := c.Look(t.Context(), big); !errors.Is(err, ErrGone) {
		t.Fatal(err)
	}
	to, answer = "", "<title>Apple Maps</title>"
	if _, err := c.Look(t.Context(), big); !errors.Is(err, ErrGone) {
		t.Fatal(err)
	}
	status = 429
	if _, err := c.Look(t.Context(), big); err == nil || errors.Is(err, ErrGone) {
		t.Fatal(err)
	}
	if _, err := c.Look(t.Context(), "1&x=y"); err == nil {
		t.Fatal("not a number")
	}
}
