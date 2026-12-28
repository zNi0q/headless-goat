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
	"strings"
	"sync"
	"time"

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

// NetError is a failure to reach the server rather than a bug in the site,
// so it is never filed as an issue.
type NetError struct{ err error }

func (e NetError) Error() string { return e.err.Error() }
func (e NetError) Unwrap() error { return e.err }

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
