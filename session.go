package main

import (
	"fmt"
	"strings"

	"golang.org/x/net/html"
)

const (
	maxPageBytes = 20 << 20
	parallel     = 8
)

type Resource struct {
	URL    string
	Status int
	Size   int64
	Err    error
}

// netError is a failure to reach the server rather than a bug in the site,
// so it is never filed as an issue.
type netError struct{ err error }

func (e netError) Error() string { return e.err.Error() }
func (e netError) Unwrap() error { return e.err }

func (r Resource) broken() bool { return r.Err != nil || r.Status >= 400 }

func (r Resource) String() string {
	if r.Err != nil {
		return fmt.Sprintf("ERR %s (%v)", r.URL, r.Err)
	}
	return fmt.Sprintf("%d %s", r.Status, r.URL)
}

// --- interaction ---

func label(n *html.Node) string {
	if n.Data == "input" {
		return attr(n, "value")
	}
	if t := textOf(n); t != "" {
		return t
	}
	return attr(n, "aria-label")
}

func clickable(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	switch n.Data {
	case "a", "button":
		return true
	case "input":
		t := strings.ToLower(attr(n, "type"))
		return t == "submit" || t == "button"
	}
	return false
}

func formOf(n *html.Node) *html.Node {
	for p := n; p != nil; p = p.Parent {
		if p.Type == html.ElementNode && p.Data == "form" {
			return p
		}
	}
	return nil
}

func optionValue(o *html.Node) string {
	if v, ok := attrOK(o, "value"); ok {
		return v
	}
	return textOf(o)
}

func brokenErr(kind string, rs []Resource) error {
	var bad []string
	allNet := true
	for _, r := range rs {
		if r.broken() {
			bad = append(bad, "    "+r.String())
			allNet = allNet && r.Err != nil
		}
	}
	n := len(bad)
	if n == 0 {
		return nil
	}
	if n > 10 {
		bad = append(bad[:10], fmt.Sprintf("    ...and %d more", n-10))
	}
	err := fmt.Errorf("%d of %d %s broken:\n%s", n, len(rs), kind, strings.Join(bad, "\n"))
	if allNet {
		return netError{err} // nothing answered with an HTTP error, so blame the network
	}
	return err
}

// goatMissing is a failure caused by a browser feature goat doesn't have
// yet, so it is filed as a goat feature request rather than a site bug.
type goatMissing struct {
	Features []string
	msg      string
}

func (e *goatMissing) Error() string {
	return e.msg + "\n    goat doesn't support yet: " + strings.Join(e.Features, ", ")
}