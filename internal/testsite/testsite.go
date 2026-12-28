// Package testsite holds fixtures shared by goat's tests.
package testsite

import (
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// FakeGH puts a gh script first on PATH. It logs every call (and the issue
// body from stdin) and answers "issue list" with openJSON.
func FakeGH(t *testing.T, openJSON string) (log string) {
	dir := t.TempDir()
	log = filepath.Join(dir, "gh.log")
	script := `#!/bin/sh
echo "ARGS $*" >> "$FAKE_GH_LOG"
case "$1 $2" in
"issue list") echo '` + openJSON + `' ;;
"issue create") cat >> "$FAKE_GH_LOG"; echo "https://github.com/x/y/issues/7" ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_GH_LOG", log)
	return log
}

func ReadLog(t *testing.T, path string) string {
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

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

// Site serves a small site with links, assets and forms (some broken on purpose).
func Site() *httptest.Server {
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
