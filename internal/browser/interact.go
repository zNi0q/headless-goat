package browser

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/zNi0q/headless-goat/internal/dom"
	"golang.org/x/net/html"
)

func label(n *html.Node) string {
	if n.Data == "input" {
		return dom.Attr(n, "value")
	}
	if t := dom.VisibleText(n); t != "" {
		return t
	}
	return dom.Attr(n, "aria-label")
}

func clickable(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	switch n.Data {
	case "a", "button":
		return true
	case "input":
		t := strings.ToLower(dom.Attr(n, "type"))
		return t == "submit" || t == "button"
	}
	return false
}

func (s *Session) ClickText(text string) error {
	p, err := s.cur()
	if err != nil {
		return err
	}
	var exact, partial *html.Node
	dom.Walk(p.Doc, func(n *html.Node) {
		if !clickable(n) {
			return
		}
		l := label(n)
		if exact == nil && l == text {
			exact = n
		}
		if partial == nil && strings.Contains(l, text) {
			partial = n
		}
	})
	if exact == nil {
		exact = partial
	}
	if exact == nil {
		return fmt.Errorf("no link or button with text %q", text)
	}
	return s.activate(exact)
}

func (s *Session) ClickSel(sel dom.Selector) error {
	p, err := s.cur()
	if err != nil {
		return err
	}
	m := sel.All(p.Doc)
	if len(m) == 0 {
		return errors.New("no element matches")
	}
	return s.activate(m[0])
}

func (s *Session) activate(n *html.Node) error {
	if n.Data == "a" {
		href, ok := dom.LookupAttr(n, "href")
		switch {
		case !ok || strings.HasPrefix(strings.ToLower(strings.TrimSpace(href)), "javascript:"):
			return fmt.Errorf("link %q has no href; it needs JS", label(n))
		case strings.HasPrefix(href, "#"):
			return nil // in-page anchor, nothing to load
		}
		return s.navigate(href)
	}
	if clickable(n) {
		if form := formOf(n); form != nil {
			return s.submitForm(form, n)
		}
		return fmt.Errorf("button %q is not in a form; it needs JS", label(n))
	}
	return fmt.Errorf("<%s> does nothing without JS", n.Data)
}

func formOf(n *html.Node) *html.Node {
	for p := n; p != nil; p = p.Parent {
		if p.Type == html.ElementNode && p.Data == "form" {
			return p
		}
	}
	return nil
}

func (s *Session) Fill(sel dom.Selector, val string) error {
	p, err := s.cur()
	if err != nil {
		return err
	}
	m := sel.All(p.Doc)
	if len(m) == 0 {
		return errors.New("no element matches")
	}
	n := m[0]
	switch n.Data {
	case "input":
		switch strings.ToLower(dom.Attr(n, "type")) {
		case "checkbox", "radio":
			on := slices.Contains([]string{"on", "true", "yes", "checked"}, strings.ToLower(val))
			if on && strings.ToLower(dom.Attr(n, "type")) == "radio" {
				name := dom.Attr(n, "name")
				dom.Walk(p.Doc, func(o *html.Node) {
					if o.Data == "input" && dom.Attr(o, "name") == name {
						dom.RemoveAttr(o, "checked")
					}
				})
			}
			if on {
				dom.SetAttr(n, "checked", "")
			} else {
				dom.RemoveAttr(n, "checked")
			}
		default:
			dom.SetAttr(n, "value", val)
		}
	case "textarea":
		for c := n.FirstChild; c != nil; c = n.FirstChild {
			n.RemoveChild(c)
		}
		n.AppendChild(&html.Node{Type: html.TextNode, Data: val})
	case "select":
		found := false
		dom.Walk(n, func(o *html.Node) {
			if o.Type != html.ElementNode || o.Data != "option" {
				return
			}
			dom.RemoveAttr(o, "selected")
			if optionValue(o) == val || dom.VisibleText(o) == val {
				dom.SetAttr(o, "selected", "")
				found = true
			}
		})
		if !found {
			return fmt.Errorf("select has no option %q", val)
		}
	default:
		return fmt.Errorf("<%s> is not a form field", n.Data)
	}
	s.field = n
	return nil
}

func optionValue(o *html.Node) string {
	if v, ok := dom.LookupAttr(o, "value"); ok {
		return v
	}
	return dom.VisibleText(o)
}

func (s *Session) Submit(sel dom.Selector) error {
	p, err := s.cur()
	if err != nil {
		return err
	}
	if sel != nil {
		m := sel.All(p.Doc)
		if len(m) == 0 {
			return errors.New("no element matches")
		}
		if m[0].Data == "form" {
			return s.submitForm(m[0], nil)
		}
		return s.activate(m[0])
	}
	if s.field != nil {
		if form := formOf(s.field); form != nil {
			return s.submitForm(form, nil)
		}
	}
	m := dom.MustParseSelector("form").All(p.Doc)
	if len(m) != 1 {
		return fmt.Errorf("page has %d forms; use submit <selector>", len(m))
	}
	return s.submitForm(m[0], nil)
}

// submitForm does what a browser does on a plain HTML form submit.
func (s *Session) submitForm(form, submitter *html.Node) error {
	vals := url.Values{}
	dom.Walk(form, func(n *html.Node) {
		name := dom.Attr(n, "name")
		if n.Type != html.ElementNode || name == "" {
			return
		}
		if _, off := dom.LookupAttr(n, "disabled"); off {
			return
		}
		switch n.Data {
		case "input":
			switch strings.ToLower(dom.Attr(n, "type")) {
			case "submit", "image", "button", "reset":
				if n == submitter {
					vals.Add(name, dom.Attr(n, "value"))
				}
			case "file":
			case "checkbox", "radio":
				if _, on := dom.LookupAttr(n, "checked"); on {
					v, ok := dom.LookupAttr(n, "value")
					if !ok {
						v = "on"
					}
					vals.Add(name, v)
				}
			default:
				vals.Add(name, dom.Attr(n, "value"))
			}
		case "button":
			if n == submitter {
				vals.Add(name, dom.Attr(n, "value"))
			}
		case "textarea":
			var b strings.Builder
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.TextNode {
					b.WriteString(c.Data)
				}
			}
			vals.Add(name, b.String())
		case "select":
			var first, picked *html.Node
			dom.Walk(n, func(o *html.Node) {
				if o.Type == html.ElementNode && o.Data == "option" {
					if first == nil {
						first = o
					}
					if _, sel := dom.LookupAttr(o, "selected"); sel && picked == nil {
						picked = o
					}
				}
			})
			if picked == nil {
				picked = first
			}
			if picked != nil {
				vals.Add(name, optionValue(picked))
			}
		}
	})

	method, action := dom.Attr(form, "method"), dom.Attr(form, "action")
	if submitter != nil {
		if m, ok := dom.LookupAttr(submitter, "formmethod"); ok {
			method = m
		}
		if a, ok := dom.LookupAttr(submitter, "formaction"); ok {
			action = a
		}
	}
	u, err := s.resolve(action)
	if err != nil {
		return err
	}
	var req *http.Request
	if strings.EqualFold(method, "post") {
		req, err = http.NewRequest("POST", u.String(), strings.NewReader(vals.Encode()))
		if err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	} else {
		u.RawQuery = vals.Encode()
		req, err = http.NewRequest("GET", u.String(), nil)
	}
	if err != nil {
		return err
	}
	return s.load(req)
}
