// Package browser is goat's engine: it loads pages over HTTP, keeps
// cookies, follows links, submits forms, runs page JS when asked, and checks
// what it finds.
package browser

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zNi0q/headless-goat/internal/dom"
	"github.com/zNi0q/headless-goat/internal/version"
	"golang.org/x/net/html"
)

const (
	maxPageBytes = 20 << 20
	parallel     = 8
)

// Session is one test file's browser: its cookies, current page and a
// cache of already-checked URLs.
type Session struct {
	JS     bool // run page scripts
	base   *url.URL
	client *http.Client
	page   *Page
	field  *html.Node // last filled form field, so bare "submit" knows the form

	mu    sync.Mutex
	cache map[string]Resource
}

type Page struct {
	URL     *url.URL
	Status  int
	Size    int64
	Elapsed time.Duration
	Doc     *html.Node
	assets  []Resource
	loaded  bool
	JS      *jsPage // nil unless the session runs JS
}

type Resource struct {
	URL    string
	Status int
	Size   int64
	Err    error
}

// NetError is a failure to reach the server rather than a bug in the site,
// so it is never filed as an issue.
type NetError struct{ err error }

func (e NetError) Error() string { return e.err.Error() }
func (e NetError) Unwrap() error { return e.err }

func (r Resource) broken() bool { return r.Err != nil || r.Status >= 400 }

func (r Resource) String() string {
	if r.Err != nil {
		return fmt.Sprintf("ERR %s (%v)", r.URL, r.Err)
	}
	return fmt.Sprintf("%d %s", r.Status, r.URL)
}

func NewSession(base *url.URL, timeout time.Duration) *Session {
	jar, _ := cookiejar.New(nil)
	return &Session{
		base:   base,
		client: &http.Client{Jar: jar, Timeout: timeout},
		cache:  map[string]Resource{},
	}
}

func (s *Session) cur() (*Page, error) {
	if s.page == nil {
		return nil, errors.New("no page loaded; start with visit")
	}
	return s.page, nil
}

func (s *Session) resolve(ref string) (*url.URL, error) {
	from := s.base
	if s.page != nil {
		from = s.page.URL
	}
	u, err := from.Parse(ref)
	if err != nil {
		return nil, err
	}
	u.Fragment = ""
	return u, nil
}

func (s *Session) load(req *http.Request) error {
	req.Header.Set("User-Agent", "goat/"+version.Version)
	start := time.Now()
	resp, err := s.client.Do(req)
	if err != nil {
		return NetError{err}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes))
	if err != nil {
		return NetError{err}
	}
	elapsed := time.Since(start)
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return err
	}
	s.page = &Page{URL: resp.Request.URL, Status: resp.StatusCode, Size: int64(len(body)), Elapsed: elapsed, Doc: doc}
	s.field = nil
	if s.JS {
		s.page.JS = runJS(s, s.page)
	}
	return nil
}

// prefix is the base URL's path, so "visit /about" works on a site
// served under a sub-path such as /preview/.
func (s *Session) prefix() string { return strings.TrimSuffix(s.base.Path, "/") }

// Visit loads a path written in a test, relative to the base URL.
func (s *Session) Visit(ref string) error {
	if strings.HasPrefix(ref, "/") && !strings.HasPrefix(ref, "//") {
		ref = s.prefix() + ref
	}
	return s.navigate(ref)
}

// navigate loads an href found on the current page.
func (s *Session) navigate(ref string) error {
	u, err := s.resolve(ref)
	if err != nil {
		return err
	}
	req, err := http.NewRequest("GET", u.String(), nil)
	if err != nil {
		return err
	}
	return s.load(req)
}

// --- interaction ---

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

// --- expectations ---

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

// MissingFeature is a failure caused by a browser feature goat doesn't have
// yet, so it is filed as a goat feature request rather than a site bug.
type MissingFeature struct {
	Features []string
	msg      string
}

func (e *MissingFeature) Error() string {
	return e.msg + "\n    goat doesn't support yet: " + strings.Join(e.Features, ", ")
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

// assets fetches what a browser would load before running any JS:
// scripts, stylesheets, icons, preloads, images and media.
func (s *Session) assets() ([]Resource, error) {
	p, err := s.cur()
	if err != nil {
		return nil, err
	}
	if p.loaded {
		return p.assets, nil
	}
	var urls []string
	add := func(ref string) {
		if ref == "" || strings.HasPrefix(ref, "data:") {
			return
		}
		if u, err := s.resolve(ref); err == nil {
			urls = append(urls, u.String())
		}
	}
	dom.Walk(p.Doc, func(n *html.Node) {
		if n.Type != html.ElementNode {
			return
		}
		switch n.Data {
		case "script", "img", "source", "audio", "iframe":
			add(dom.Attr(n, "src"))
		case "video":
			add(dom.Attr(n, "src"))
			add(dom.Attr(n, "poster"))
		case "link":
			rel := strings.ToLower(dom.Attr(n, "rel"))
			if strings.Contains(rel, "stylesheet") || strings.Contains(rel, "icon") || strings.Contains(rel, "preload") {
				add(dom.Attr(n, "href"))
			}
		}
	})
	p.assets, p.loaded = s.fetchAll(urls), true
	return p.assets, nil
}

// fetchAll GETs each unique URL, parallel, counting bytes without keeping them.
func (s *Session) fetchAll(urls []string) []Resource {
	slices.Sort(urls)
	urls = slices.Compact(urls)
	out := make([]Resource, len(urls))
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for i, u := range urls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			out[i] = s.fetch(u)
		}()
	}
	wg.Wait()
	return out
}

func (s *Session) fetch(u string) Resource {
	s.mu.Lock()
	r, ok := s.cache[u]
	s.mu.Unlock()
	if ok {
		return r
	}
	r = Resource{URL: u}
	req, err := http.NewRequest("GET", u, nil)
	if err == nil {
		req.Header.Set("User-Agent", "goat/"+version.Version)
		var resp *http.Response
		if resp, err = s.client.Do(req); err == nil {
			r.Status = resp.StatusCode
			r.Size, err = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
	}
	r.Err = err
	s.mu.Lock()
	s.cache[u] = r
	s.mu.Unlock()
	return r
}

// FormatBytes renders a byte count for people.
func FormatBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.2fMB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1fKB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%dB", n)
}
