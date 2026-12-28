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

func TestJSChangesDOM(t *testing.T) {
	s := jsSite(t, map[string]string{"/": `<h1>Server</h1><ul id="l"></ul>
<script>
document.querySelector('h1').textContent = 'Hello from JS';
const ul = document.getElementById('l');
for (const n of ['a', 'b']) { const li = document.createElement('li'); li.className = 'item ' + n; li.append('item ', n); ul.appendChild(li); }
ul.firstElementChild.classList.add('first');
document.body.dataset.fooBar = 'x';
ul.setAttribute('data-count', document.body.dataset.fooBar + Object.keys(document.body.dataset).join());
document.title = 'Made by JS';
</script>`}, "/", 5*time.Second)
	noJSErrors(t, s)
	for _, check := range []error{
		s.ExpectText("Hello from JS", true),
		s.ExpectText("Server", false),
		s.ExpectCount(mustSel("ul#l > li.item"), 2),
		s.ExpectCount(mustSel("li.first.a"), 1),
		s.ExpectTitle("Made by JS"),
		s.ExpectCount(mustSel(`body[data-foo-bar=x] ul[data-count=xfooBar]`), 1),
	} {
		if check != nil {
			t.Error(check)
		}
	}
}

func TestJSScriptsInOrderWithCurrentScript(t *testing.T) {
	s := jsSite(t, map[string]string{
		"/":     `<script>window.log = ['inline1:' + document.currentScript.tagName]</script><script src="/a.js"></script><script>log.push('inline2')</script><script type="application/json">{"not": "js"}</script><script nomodule>log.push('nomodule')</script><script>document.body.setAttribute('data-log', log.join(','))</script>`,
		"/a.js": `log.push('a:' + document.currentScript.src.split('/').pop())`,
	}, "/", 5*time.Second)
	noJSErrors(t, s)
	if err := s.ExpectCount(mustSel(`body[data-log="inline1:SCRIPT,a:a.js,inline2"]`), 1); err != nil {
		t.Error(err, render(s.page.Doc))
	}
}