package dom

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestSelectors(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<div id="a" class="x y"><p data-k="hello world">1</p><span><p>2</p></span></div><p class="x">3</p>`))
	cases := map[string]int{
		"p":                       3,
		"div p":                   2,
		"div > p":                 1,
		"#a > span > p":           1,
		".x":                      2,
		"div.x.y":                 1,
		"p.x":                     1,
		`p[data-k="hello world"]`: 1,
		"p[data-k^=hel]":          1,
		"p[data-k$=world]":        1,
		"p[data-k*=lo wo]":        1,
		"p[data-k~=world]":        1,
		"[data-k]":                1,
		"span, #a":                2,
		"*":                       8, // html head body div p span p p
	}
	for sel, want := range cases {
		s, err := ParseSelector(sel)
		if err != nil {
			t.Errorf("%s: %v", sel, err)
			continue
		}
		if got := len(s.All(doc)); got != want {
			t.Errorf("%s: %d matches, want %d", sel, got, want)
		}
	}
}
