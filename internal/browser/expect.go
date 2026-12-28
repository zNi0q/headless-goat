package browser

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/zNi0q/headless-goat/internal/dom"
	"golang.org/x/net/html"
)

// MissingFeature is a failure caused by a browser feature goat doesn't have
// yet, so it is filed as a goat feature request rather than a site bug.
type MissingFeature struct {
	Features []string
	msg      string
}

func (e *MissingFeature) Error() string {
	return e.msg + "\n    goat doesn't support yet: " + strings.Join(e.Features, ", ")
}

func (s *Session) ExpectStatus(code int) error {
	p, err := s.cur()
	if err != nil {
		return err
	}
	if p.Status != code {
		return fmt.Errorf("status %d, want %d", p.Status, code)
	}
	return nil
}

func (s *Session) ExpectURL(want string) error {
	p, err := s.cur()
	if err != nil {
		return err
	}
	got := p.URL.Path
	if strings.Contains(want, "?") {
		got = p.URL.RequestURI()
	}
	if got = strings.TrimPrefix(got, s.prefix()); got == "" || got[0] != '/' {
		got = "/" + got
	}
	if strings.Contains(want, "://") {
		got = p.URL.String()
	}
	if got != want {
		return fmt.Errorf("url is %s, want %s", got, want)
	}
	return nil
}

func (s *Session) ExpectTitle(sub string) error {
	p, err := s.cur()
	if err != nil {
		return err
	}
	title := ""
	if m := dom.MustParseSelector("title").All(p.Doc); len(m) > 0 {
		title = dom.VisibleText(m[0])
	}
	if !strings.Contains(title, sub) {
		return fmt.Errorf("title is %q", title)
	}
	return nil
}

func (s *Session) ExpectText(sub string, present bool) error {
	p, err := s.cur()
	if err != nil {
		return err
	}
	if strings.Contains(dom.VisibleText(p.Doc), sub) != present {
		if present {
			return fmt.Errorf("text %q not on page", sub)
		}
		return fmt.Errorf("text %q is on page", sub)
	}
	return nil
}

// ExpectCount checks how many elements match; n < 0 means "at least one".
func (s *Session) ExpectCount(sel dom.Selector, n int) error {
	p, err := s.cur()
	if err != nil {
		return err
	}
	got := len(sel.All(p.Doc))
	if n < 0 && got == 0 {
		return errors.New("no element matches")
	}
	if n >= 0 && got != n {
		return fmt.Errorf("%d elements match, want %d", got, n)
	}
	return nil
}

func (s *Session) ExpectMeta(name, sub string) error {
	p, err := s.cur()
	if err != nil {
		return err
	}
	sel, err := dom.ParseSelector(fmt.Sprintf(`meta[name="%s"], meta[property="%s"]`, name, name))
	if err != nil {
		return err
	}
	m := sel.All(p.Doc)
	if len(m) == 0 {
		return fmt.Errorf("no meta %s", name)
	}
	content := dom.Attr(m[0], "content")
	if content == "" {
		return fmt.Errorf("meta %s is empty", name)
	}
	if !strings.Contains(content, sub) {
		return fmt.Errorf("meta %s is %q", name, content)
	}
	return nil
}

func (s *Session) ExpectLinksOK() error {
	p, err := s.cur()
	if err != nil {
		return err
	}
	var urls []string
	dom.Walk(p.Doc, func(n *html.Node) {
		if n.Type != html.ElementNode || n.Data != "a" {
			return
		}
		href, ok := dom.LookupAttr(n, "href")
		if !ok || strings.HasPrefix(href, "#") {
			return
		}
		u, err := s.resolve(href)
		if err != nil || u.Host != p.URL.Host || (u.Scheme != "http" && u.Scheme != "https") {
			return
		}
		urls = append(urls, u.String())
	})
	return brokenErr("links", s.fetchAll(urls))
}

func (s *Session) ExpectAssetsOK() error {
	assets, err := s.assets()
	if err != nil {
		return err
	}
	return brokenErr("assets", assets)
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
		return NetError{err} // nothing answered with an HTTP error, so blame the network
	}
	return err
}

func (s *Session) ExpectNoJSErrors() error {
	p, err := s.cur()
	if err != nil {
		return err
	}
	if p.JS == nil || len(p.JS.Errors) == 0 {
		return nil
	}
	var lines, missing []string
	for _, e := range p.JS.Errors {
		lines = append(lines, "    "+e.String())
		if e.Missing != "" && !slices.Contains(missing, e.Missing) {
			missing = append(missing, e.Missing)
		}
	}
	n := len(lines)
	if n > 10 {
		lines = append(lines[:10], fmt.Sprintf("    ...and %d more", n-10))
	}
	msg := fmt.Sprintf("%d JS errors:\n%s", n, strings.Join(lines, "\n"))
	if len(missing) > 0 {
		return &MissingFeature{missing, msg}
	}
	return errors.New(msg)
}

func (s *Session) ExpectTime(limit time.Duration) error {
	p, err := s.cur()
	if err != nil {
		return err
	}
	if p.Elapsed >= limit {
		return fmt.Errorf("page took %s, limit %s", p.Elapsed.Round(time.Millisecond), limit)
	}
	return nil
}

func (s *Session) ExpectWeight(limit int64) error {
	assets, err := s.assets()
	if err != nil {
		return err
	}
	total := s.page.Size
	for _, a := range assets {
		total += a.Size
	}
	if total >= limit {
		return fmt.Errorf("page weighs %s (html %s + %d assets), limit %s",
			FormatBytes(total), FormatBytes(s.page.Size), len(assets), FormatBytes(limit))
	}
	return nil
}

func (s *Session) ExpectRequests(limit int) error {
	assets, err := s.assets()
	if err != nil {
		return err
	}
	if n := 1 + len(assets); n >= limit {
		return fmt.Errorf("page makes %d requests, limit %d", n, limit)
	}
	return nil
}
