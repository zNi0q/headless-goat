package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// jsSite serves pages[path] (HTML, or JS for .js paths) and visits path with JS on.
func jsSite(t *testing.T, pages map[string]string, path string, timeout time.Duration) *Session {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := pages[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(r.URL.Path, ".js") {
			w.Header().Set("Content-Type", "text/javascript")
		}
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	s := NewSession(base, timeout)
	s.JS = true
	if err := s.Visit(path); err != nil {
		t.Fatal(err)
	}
	return s
}

func jsErrors(s *Session) []string {
	var out []string
	for _, e := range s.page.JS.Errors {
		out = append(out, e.String())
	}
	return out
}

func noJSErrors(t *testing.T, s *Session) {
	t.Helper()
	if errs := jsErrors(s); len(errs) > 0 {
		t.Fatalf("unexpected JS errors:\n%s", strings.Join(errs, "\n"))
	}
}