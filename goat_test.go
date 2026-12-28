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

	"golang.org/x/net/html"
)

const home = `<!doctype html><html><head>
<title>Acme | Home</title>
<meta name="description" content="Acme builds rockets">
<meta property="og:title" content="Acme">
<link rel="stylesheet" href="/style.css"><script src="/app.js"></script>
</head><body>
<nav class="main nav"><a href="/about">About</a> <a href="/missing">Old page</a>
<a href="https://example.com/">Elsewhere</a> <a href="#top">Top</a></nav>
<img src="/logo.png">
<form id="login" method="post" action="/login">
  <input name="email" type="email"><input name="password" type="password">
  <input name="remember" type="checkbox">
  <select name="plan"><option value="free">Free</option><option value="pro">Pro</option></select>
  <button type="submit" name="go" value="1">Sign in</button>
</form>
<form id="search" action="/search"><input name="q"><input type="submit" value="Search"></form>
<button id="js-only">Menu</button>
<script>document.write("hidden script text")</script>
</body></html>`

func site() *httptest.Server {
	mux := http.NewServeMux()
	page := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, body)
		}
	}
	mux.HandleFunc("GET /{$}", page(home))
	mux.HandleFunc("GET /about", page(`<title>About</title><h1>About us</h1>`))
	mux.HandleFunc("GET /style.css", page(strings.Repeat("a", 1000)))
	mux.HandleFunc("GET /app.js", page(strings.Repeat("b", 2000)))
	mux.HandleFunc("POST /login", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("go") != "1" {
			http.Error(w, "no submitter", 400)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "who", Value: url.QueryEscape(r.Form.Get("email") + "|" + r.Form.Get("plan") + "|" + r.Form.Get("remember"))})
		http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
	})
	mux.HandleFunc("GET /dashboard", func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("who")
		if err != nil {
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		v, _ := url.QueryUnescape(c.Value)
		fmt.Fprintf(w, "<p>Welcome %s</p>", v)
	})
	mux.HandleFunc("GET /search", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "<p>Results for %s</p>", html.EscapeString(r.URL.Query().Get("q")))
	})
	mux.HandleFunc("GET /many", page(`<a href="/gone">x</a>`+
		`<a href="/g1">1</a><a href="/g2">2</a><a href="/g3">3</a><a href="/g4">4</a><a href="/g5">5</a>`+
		`<a href="/g6">6</a><a href="/g7">7</a><a href="/g8">8</a><a href="/g9">9</a><a href="/g10">10</a><a href="/g11">11</a>`))
	mux.HandleFunc("GET /slow", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(60 * time.Millisecond)
		fmt.Fprint(w, "<p>slow</p>")
	})
	return httptest.NewServer(mux)
}

// run executes a script and returns the error of the first failing step.
func run(t *testing.T, baseURL, script string) error {
	t.Helper()
	steps, err := Parse(strings.NewReader(script))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	base, _ := url.Parse(baseURL)
	s := NewSession(base, 5*time.Second)
	for _, st := range steps {
		if err := st.Run(s); err != nil {
			return fmt.Errorf("line %d %q: %w", st.Line, st.Text, err)
		}
	}
	return nil
}

func TestPassingScript(t *testing.T) {
	srv := site()
	defer srv.Close()
	err := run(t, srv.URL, `
# smoke
visit /
expect status 200
expect title "Home"
expect meta description "rockets"
expect meta og:title
expect text "Sign in"
expect no text "hidden script text"
expect element nav.main > a[href="/about"]
expect count form 2
expect count nav a 4
expect no element .does-not-exist
expect time < 2s
expect requests < 5
expect weight < 10KB
click "Top"
expect url /

# navigation
click "About"
expect url /about
expect text "About us"

# POST form with cookie + redirect
visit /
fill input[name=email] "a@b.c"
fill input[name="password"] "secret"
fill input[name=remember] "on"
fill select[name=plan] "Pro"
click "Sign in"
expect url /dashboard
expect text "Welcome a@b.c|pro|on"

# GET form, bare submit finds the form of the last filled field
visit /
fill #search input[name=q] "fuel & oxygen"
submit
expect url /search
expect text "Results for fuel & oxygen"
`)
	if err != nil {
		t.Fatal(err)
	}
}

func TestFailures(t *testing.T) {
	srv := site()
	defer srv.Close()
	cases := []struct{ script, want string }{
		{`expect status 200`, "no page loaded"},
		{"visit /nope\nexpect status 200", "status 404, want 200"},
		{"visit /\nexpect title \"Nope\"", `title is "Acme | Home"`},
		{"visit /\nexpect links ok", "1 of 2 links broken:\n    404 " + srv.URL + "/missing"},
		{"visit /\nexpect assets ok", "1 of 3 assets broken"},
		{"visit /many\nexpect links ok", "12 of 12 links broken"},
		{"visit /many\nexpect links ok", "...and 2 more"},
		{"visit /\nexpect weight < 1KB", "page weighs"},
		{"visit /\nexpect requests < 3", "page makes 4 requests"},
		{"visit /slow\nexpect time < 50ms", "page took"},
		{"visit /\nclick \"Menu\"", "not in a form; it needs JS"},
		{"visit /\nclick \"Nothing\"", `no link or button with text "Nothing"`},
		{"visit /\nsubmit", "page has 2 forms"},
		{"visit /\nfill select[name=plan] \"Gold\"", `no option "Gold"`},
		{"visit /\nexpect count form 3", "2 elements match, want 3"},
		{"visit /\nexpect meta keywords", "no meta keywords"},
		{"visit /dashboard\nexpect url /dashboard", "url is /, want /dashboard"},
	}
	for _, c := range cases {
		err := run(t, srv.URL, c.script)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("script %q:\n got  %v\n want ...%s...", c.script, err, c.want)
		}
	}
}

func TestBasePath(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /pre/{$}", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<a href="/pre/about">About</a>`)
	})
	mux.HandleFunc("GET /pre/about", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<p>about page</p>`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	err := run(t, srv.URL+"/pre/", "visit /\nexpect url /\nclick \"About\"\nexpect url /about\nvisit /about\nexpect text \"about page\"")
	if err != nil {
		t.Fatal(err)
	}
}

func TestParseErrors(t *testing.T) {
	for _, script := range []string{
		"fly /",
		"visit",
		`expect title Home`,
		"expect time < fast",
		"expect weight < 10",
		`fill input "unclosed`,
		"expect element div >",
	} {
		if _, err := Parse(strings.NewReader(script)); err == nil {
			t.Errorf("%q: expected parse error", script)
		}
	}
}

func TestSelectors(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<div id="a" class="x y"><p data-k="hello world">1</p><span><p>2</p></span></div><p class="x">3</p>`))
	cases := map[string]int{
		"p":                       3,
		"div p":                   2,
		"div > p":                 1,
		"#a > span > p":           1,
		".x":                      2,
		"div.x.y":                 1,
		"p.x":                     1,
		`p[data-k="hello world"]`: 1,
		"p[data-k^=hel]":          1,
		"p[data-k$=world]":        1,
		"p[data-k*=lo wo]":        1,
		"p[data-k~=world]":        1,
		"[data-k]":                1,
		"span, #a":                2,
		"*":                       8, // html head body div p span p p
	}
	for sel, want := range cases {
		s, err := ParseSelector(sel)
		if err != nil {
			t.Errorf("%s: %v", sel, err)
			continue
		}
		if got := len(s.All(doc)); got != want {
			t.Errorf("%s: %d matches, want %d", sel, got, want)
		}
	}
}

func TestColor(t *testing.T) {
	defer func(old bool) { useColor = old }(useColor)
	err := errors.New("2 of 9 links broken:\n    404 http://x/a\n    ERR http://x/b (timeout)\n    ...and 1 more")
	useColor = false
	if got := errText(err); got != err.Error() {
		t.Errorf("no-color output changed: %q", got)
	}
	useColor = true
	got := errText(err)
	for _, want := range []string{"\x1b[33m2 of 9 links broken:\x1b[0m", "    \x1b[31m404\x1b[0m http://x/a", "    \x1b[31mERR\x1b[0m http://x/b", "\x1b[2m    ...and 1 more\x1b[0m"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}
