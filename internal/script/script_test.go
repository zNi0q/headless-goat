package script

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/zNi0q/headless-goat/internal/browser"
	"github.com/zNi0q/headless-goat/internal/testsite"
)

// run executes a script and returns the error of the first failing step.
func run(t *testing.T, baseURL, script string) error {
	t.Helper()
	steps, err := Parse(strings.NewReader(script))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	base, _ := url.Parse(baseURL)
	s := browser.NewSession(base, 5*time.Second)
	for _, st := range steps {
		if err := st.Run(s); err != nil {
			return fmt.Errorf("line %d %q: %w", st.Line, st.Text, err)
		}
	}
	return nil
}

func TestPassingScript(t *testing.T) {
	srv := testsite.Site()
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
	srv := testsite.Site()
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

func TestStepNeedsJS(t *testing.T) {
	steps, err := Parse(strings.NewReader("visit /\nexpect  no js   errors"))
	if err != nil || steps[0].JS || !steps[1].JS {
		t.Errorf("only the JS step should need JS: %+v %v", steps, err)
	}
}
