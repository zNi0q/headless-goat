package browser

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/zNi0q/headless-goat/internal/dom"
	"github.com/zNi0q/headless-goat/internal/version"
	"golang.org/x/net/html"
)

type Resource struct {
	URL    string
	Status int
	Size   int64
	Err    error
}

func (r Resource) broken() bool { return r.Err != nil || r.Status >= 400 }

func (r Resource) String() string {
	if r.Err != nil {
		return fmt.Sprintf("ERR %s (%v)", r.URL, r.Err)
	}
	return fmt.Sprintf("%d %s", r.Status, r.URL)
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

func (s *Session) fetchText(u string) (string, error) {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "goat/"+version.Version)
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes))
	return string(b), err
}
