// Package dom holds goat's HTML helpers and its own CSS selector engine.
package dom

import (
	"fmt"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// Selector is a small CSS subset: tag, #id, .class, [attr], [attr=v],
// [attr*=v], [attr^=v], [attr$=v], [attr~=v], descendant " ", child ">",
// and "," for alternatives.
type Selector [][]compound

type compound struct {
	comb    byte // relation to the compound before it: ' ' or '>'
	tag, id string
	classes []string
	attrs   []attrSel
}

type attrSel struct{ name, op, val string }

func ParseSelector(s string) (Selector, error) {
	var sel Selector
	for _, group := range splitTop(s, ',') {
		chain, err := parseChain(strings.TrimSpace(group))
		if err != nil {
			return nil, fmt.Errorf("selector %q: %w", s, err)
		}
		sel = append(sel, chain)
	}
	return sel, nil
}

// splitTop splits on sep outside [...].
func splitTop(s string, sep byte) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[':
			depth++
		case ']':
			depth--
		case sep:
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

func parseChain(s string) ([]compound, error) {
	if s == "" {
		return nil, fmt.Errorf("empty")
	}
	var chain []compound
	comb := byte(' ')
	i := 0
	for i < len(s) {
		switch s[i] {
		case ' ', '\t':
			i++
			continue
		case '>':
			comb = '>'
			i++
			continue
		}
		c := compound{comb: comb}
		comb = ' '
		j := i
		for j < len(s) && isIdent(s[j]) {
			j++
		}
		c.tag = strings.ToLower(s[i:j])
		if c.tag == "*" {
			c.tag = ""
		}
		i = j
		for i < len(s) && s[i] != ' ' && s[i] != '>' && s[i] != '\t' {
			switch s[i] {
			case '#', '.':
				j := i + 1
				for j < len(s) && isIdent(s[j]) {
					j++
				}
				if j == i+1 {
					return nil, fmt.Errorf("empty %c name", s[i])
				}
				if s[i] == '#' {
					c.id = s[i+1 : j]
				} else {
					c.classes = append(c.classes, s[i+1:j])
				}
				i = j
			case '[':
				end := strings.IndexByte(s[i:], ']')
				if end < 0 {
					return nil, fmt.Errorf("unclosed [")
				}
				a, err := parseAttr(s[i+1 : i+end])
				if err != nil {
					return nil, err
				}
				c.attrs = append(c.attrs, a)
				i += end + 1
			default:
				return nil, fmt.Errorf("unexpected %q", s[i])
			}
		}
		chain = append(chain, c)
	}
	if comb == '>' {
		return nil, fmt.Errorf("dangling >")
	}
	return chain, nil
}

func isIdent(c byte) bool {
	return c == '-' || c == '_' || c == '*' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func parseAttr(s string) (attrSel, error) {
	i := strings.IndexByte(s, '=')
	if i < 0 {
		return attrSel{name: strings.TrimSpace(s)}, nil
	}
	name, op := s[:i], "="
	if i > 0 && strings.ContainsRune("*^$~", rune(s[i-1])) {
		name, op = s[:i-1], s[i-1:i+1]
	}
	val := strings.TrimSpace(s[i+1:])
	if len(val) >= 2 && (val[0] == '"' || val[0] == '\'') && val[len(val)-1] == val[0] {
		val = val[1 : len(val)-1]
	}
	return attrSel{strings.TrimSpace(name), op, val}, nil
}

func (c compound) match(n *html.Node) bool {
	if n.Type != html.ElementNode || c.tag != "" && n.Data != c.tag {
		return false
	}
	if c.id != "" && Attr(n, "id") != c.id {
		return false
	}
	classes := strings.Fields(Attr(n, "class"))
	for _, cl := range c.classes {
		if !slices.Contains(classes, cl) {
			return false
		}
	}
	for _, a := range c.attrs {
		v, ok := LookupAttr(n, a.name)
		if !ok {
			return false
		}
		switch a.op {
		case "=":
			ok = v == a.val
		case "*=":
			ok = strings.Contains(v, a.val)
		case "^=":
			ok = strings.HasPrefix(v, a.val)
		case "$=":
			ok = strings.HasSuffix(v, a.val)
		case "~=":
			ok = slices.Contains(strings.Fields(v), a.val)
		}
		if !ok {
			return false
		}
	}
	return true
}

func matchChain(n *html.Node, chain []compound) bool {
	last := chain[len(chain)-1]
	if !last.match(n) {
		return false
	}
	rest := chain[:len(chain)-1]
	if len(rest) == 0 {
		return true
	}
	for p := n.Parent; p != nil && p.Type == html.ElementNode; p = p.Parent {
		if matchChain(p, rest) {
			return true
		}
		if last.comb == '>' {
			break
		}
	}
	return false
}

func (sel Selector) Match(n *html.Node) bool {
	for _, chain := range sel {
		if matchChain(n, chain) {
			return true
		}
	}
	return false
}

func (sel Selector) All(root *html.Node) []*html.Node {
	var out []*html.Node
	Walk(root, func(n *html.Node) {
		if sel.Match(n) {
			out = append(out, n)
		}
	})
	return out
}

// MustParseSelector is ParseSelector for selectors known to be valid.
func MustParseSelector(s string) Selector {
	sel, err := ParseSelector(s)
	if err != nil {
		panic(err)
	}
	return sel
}
