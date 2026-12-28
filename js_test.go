package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/zNi0q/headless-goat/internal/dom"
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
		s.ExpectCount(dom.MustParseSelector("ul#l > li.item"), 2),
		s.ExpectCount(dom.MustParseSelector("li.first.a"), 1),
		s.ExpectTitle("Made by JS"),
		s.ExpectCount(dom.MustParseSelector(`body[data-foo-bar=x] ul[data-count=xfooBar]`), 1),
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
	if err := s.ExpectCount(dom.MustParseSelector(`body[data-log="inline1:SCRIPT,a:a.js,inline2"]`), 1); err != nil {
		t.Error(err, render(s.page.Doc))
	}
}

// TestJSTurbopackPattern mimics how Next.js/Turbopack loads chunks: it checks
// the DOM for existing script/link tags, inserts new ones, and waits for
// their load events.
func TestJSTurbopackPattern(t *testing.T) {
	s := jsSite(t, map[string]string{
		"/": `<head><link rel="stylesheet" href="/a.css"></head><body><div id="app"></div>
<script src="/runtime.js"></script></body>`,
		"/a.css": `body{}`,
		"/b.css": `p{}`,
		"/runtime.js": `
(globalThis.CHUNKS = globalThis.CHUNKS || []);
function load(src) {
  return new Promise((ok, fail) => {
    if (document.querySelectorAll('script[src="' + src + '"]').length) return ok();
    const s = document.createElement('script');
    s.src = src; s.crossOrigin = null;
    s.onload = ok; s.onerror = () => fail(new Error('ChunkLoadError: ' + src));
    document.head.appendChild(s);
  });
}
function css(href) {
  return new Promise((ok, fail) => {
    for (const l of document.querySelectorAll('link[rel="stylesheet"]')) if (l.getAttribute('href') === href) return ok();
    const l = document.createElement('link');
    l.rel = 'stylesheet'; l.href = href; l.onload = ok; l.onerror = () => fail(new Error('css ' + href));
    document.head.appendChild(l);
  });
}
Promise.all([load('/chunk.js'), css('/a.css'), css('/b.css')]).then(() => {
  document.getElementById('app').textContent = 'booted with ' + CHUNKS.join('+');
});`,
		"/chunk.js": `CHUNKS.push(document.currentScript.getAttribute('src'))`,
	}, "/", 5*time.Second)
	noJSErrors(t, s)
	if err := s.ExpectText("booted with /chunk.js", true); err != nil {
		t.Fatal(err)
	}
	if err := s.ExpectCount(dom.MustParseSelector(`link[href="/b.css"]`), 1); err != nil {
		t.Error(err)
	}
}

func TestJSEventsTimersAndOrder(t *testing.T) {
	s := jsSite(t, map[string]string{"/": `<div id="outer"><button id="b">go</button></div><p id="out"></p>
<script>
const log = [];
const out = () => document.getElementById('out').textContent = log.join(' ');
document.getElementById('outer').addEventListener('click', () => log.push('outer-capture'), true);
document.getElementById('outer').addEventListener('click', () => log.push('outer-bubble'));
document.getElementById('b').addEventListener('click', (e) => log.push('button:' + e.target.id), { once: true });
document.getElementById('b').click();
document.getElementById('b').click();
document.addEventListener('DOMContentLoaded', () => log.push('dcl:' + document.readyState));
window.addEventListener('load', () => log.push('load:' + document.readyState));
Promise.resolve().then(() => log.push('microtask'));
setTimeout(() => log.push('t100@' + performance.now()), 100);
setTimeout(() => log.push('t0'), 0);
let n = 0;
const iv = setInterval(() => { if (++n === 3) { clearInterval(iv); log.push('interval3'); } }, 10);
const dead = setTimeout(() => log.push('never'), 5);
clearTimeout(dead);
requestAnimationFrame((ts) => log.push('raf'));
setTimeout(out, 200);
</script>`}, "/", 5*time.Second)
	noJSErrors(t, s)
	want := "outer-capture button:b outer-bubble outer-capture outer-bubble microtask dcl:interactive load:complete t0 raf interval3 t100@100"
	if err := s.ExpectText(want, true); err != nil {
		t.Errorf("%v\npage text: %s", err, dom.VisibleText(s.page.Doc))
	}
}

func TestJSInnerHTML(t *testing.T) {
	s := jsSite(t, map[string]string{"/": `<div id="d"></div><script>
const d = document.getElementById('d');
d.innerHTML = '<b class="x">bold</b><script>window.ran = true<\/script>';
d.setAttribute('data-ran', String(!!window.ran));
d.setAttribute('data-inner', d.innerHTML.includes('<b class="x">bold</b>'));
</script>`}, "/", 5*time.Second)
	noJSErrors(t, s)
	if err := s.ExpectCount(dom.MustParseSelector(`#d[data-ran=false][data-inner=true] > b.x`), 1); err != nil {
		t.Error(err, render(s.page.Doc))
	}
}

func TestJSErrorsAreCaught(t *testing.T) {
	s := jsSite(t, map[string]string{
		"/": `<script>throw new TypeError('boom')</script>
<script>console.error('bad', 42)</script>
<script>Promise.reject(new Error('nobody caught me'))</script>
<script>Promise.reject(new Error('caught')).catch(() => {})</script>
<script src="/missing.js"></script>
<script>document.body.addEventListener('x', () => { throw new Error('in listener') }); document.body.dispatchEvent(new Event('x'))</script>
<script>setTimeout(() => null.x, 10)</script>
<script>document.body.setAttribute('data-alive', 'yes')</script>`,
	}, "/", 5*time.Second)
	got := strings.Join(jsErrors(s), "\n")
	for _, want := range []string{
		"TypeError: boom at " + s.page.URL.String() + "#inline-1:1:7",
		"console.error: bad 42",
		"Uncaught (in promise) Error: nobody caught me",
		"failed to load script " + s.base.String() + "/missing.js: HTTP 404",
		"Error: in listener",
		"TypeError: Cannot read property 'x' of", // goja says "of undefined" for null too
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "caught\n") || strings.Contains(got, "Error: caught") {
		t.Errorf("handled rejection reported:\n%s", got)
	}
	if err := s.ExpectCount(dom.MustParseSelector("body[data-alive=yes]"), 1); err != nil {
		t.Error("scripts after an error must still run:", err)
	}
	err := s.ExpectNoJSErrors()
	var gm *goatMissing
	if err == nil || errors.As(err, &gm) {
		t.Errorf("page errors should be a site bug, got %v", err)
	}
}

func TestJSMissingFeaturesBlameGoat(t *testing.T) {
	s := jsSite(t, map[string]string{"/": `
<script>document.createTreeWalker(document.body)</script>
<script>new IntersectionObserver(() => {})</script>
<script>document.querySelector('p:first-child')</script>
<script>Promise.resolve().then(() => document.body.someFutureApi.x)</script>
<script type="module">import x from './x.js'</script>`}, "/", 5*time.Second)
	err := s.ExpectNoJSErrors()
	var gm *goatMissing
	if !errors.As(err, &gm) {
		t.Fatalf("want goatMissing, got %v", err)
	}
	want := []string{"Document.createTreeWalker", "IntersectionObserver", `selector "p:first-child"`, "<script type=module>", "HTMLBodyElement.someFutureApi"}
	if strings.Join(gm.Features, "|") != strings.Join(want, "|") {
		t.Errorf("features %q, want %q", gm.Features, want)
	}
}

func TestJSInfiniteLoopStopped(t *testing.T) {
	start := time.Now()
	s := jsSite(t, map[string]string{"/": `<script>while (true) {}</script>`}, "/", 300*time.Millisecond)
	if time.Since(start) > 3*time.Second {
		t.Fatal("infinite loop was not interrupted")
	}
	if got := strings.Join(jsErrors(s), "\n"); !strings.Contains(got, "page JS stopped") {
		t.Errorf("got %q", got)
	}
}

func TestJSOffByDefault(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<p>server</p><script>document.querySelector('p').textContent = 'js'</script>`)
	}))
	defer srv.Close()
	if err := run(t, srv.URL, "visit /\nexpect text \"server\""); err != nil {
		t.Error("JS ran without being asked for:", err)
	}
	steps, err := Parse(strings.NewReader("visit /\nexpect  no js   errors"))
	if err != nil || steps[0].JS || !steps[1].JS {
		t.Errorf("only the JS step should need JS: %+v %v", steps, err)
	}
}

func TestJSURL(t *testing.T) {
	s := jsSite(t, map[string]string{"/": `<p id="o"></p><script>
const out = [];
const u = new URL('../b/c.js?x=1&y=two+words#h', 'https://ex.com/a/d/e.html');
out.push(u.href, u.pathname, u.search, u.hash, u.origin, u.searchParams.get('y'));
u.searchParams.set('x', '2'); u.searchParams.append('z', 'a&b');
out.push(u.search);
u.pathname = '/new'; out.push(u.href);
out.push(String(new URL('https://h.io')), URL.canParse('nope'), new URLSearchParams({a: 1, b: 'x y'}).toString());
try { new URL('relative/only') } catch (e) { out.push(e.name) }
document.getElementById('o').textContent = out.join(' | ');
</script>`}, "/", 5*time.Second)
	noJSErrors(t, s)
	want := "https://ex.com/a/b/c.js?x=1&y=two+words#h | /a/b/c.js | ?x=1&y=two+words | #h | https://ex.com | two words | ?x=2&y=two+words&z=a%26b | https://ex.com/new?x=2&y=two+words&z=a%26b#h | https://h.io/ | false | a=1&b=x+y | TypeError"
	if err := s.ExpectText(want, true); err != nil {
		t.Errorf("%v\ngot: %s", err, dom.VisibleText(s.page.Doc))
	}
}
