package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zNi0q/headless-goat/internal/version"
)

// fakeGH puts a gh script first on PATH. It logs every call (and the issue
// body from stdin) and answers "issue list" with openJSON.
func fakeGH(t *testing.T, openJSON string) (log string) {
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

func readLog(t *testing.T, path string) string {
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

func TestTrackerDedupe(t *testing.T) {
	log := fakeGH(t, `[{"title":"[goat] old","url":"https://github.com/x/y/issues/1"}]`)
	tr := &Tracker{}
	msg, err := tr.File("x/y", "[goat] old", "body")
	if err != nil || msg != "already open: https://github.com/x/y/issues/1" {
		t.Fatalf("got %q, %v", msg, err)
	}
	msg, err = tr.File("x/y", "[goat] new", "the body")
	if err != nil || msg != "filed https://github.com/x/y/issues/7" {
		t.Fatalf("got %q, %v", msg, err)
	}
	msg, _ = tr.File("x/y", "[goat] new", "the body")
	if !strings.HasPrefix(msg, "already open") {
		t.Fatalf("second file of same title: %q", msg)
	}
	l := readLog(t, log)
	if n := strings.Count(l, "ARGS issue create"); n != 1 {
		t.Errorf("%d creates, want 1\n%s", n, l)
	}
	if n := strings.Count(l, "ARGS issue list"); n != 1 {
		t.Errorf("open issues listed %d times, want once (cached)", n)
	}
	if !strings.Contains(l, "the body") || !strings.Contains(l, "Filed by goat "+version.Version) {
		t.Errorf("body or footer missing:\n%s", l)
	}
}

func TestTrackerNoGH(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := (&Tracker{}).File("x/y", "t", "b")
	if err == nil || !strings.Contains(err.Error(), "gh CLI not installed") {
		t.Fatalf("got %v", err)
	}
}

func TestRedact(t *testing.T) {
	cases := map[string]string{
		`fill input[name=password] "hunter2"`: `fill input[name=password] "•••"`,
		`fill #q "say \"hi\""`:                `fill #q "•••"`,
		`expect text "hunter2"`:               `expect text "hunter2"`,
	}
	for in, want := range cases {
		if got := redact(in); got != want {
			t.Errorf("redact(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSuggest(t *testing.T) {
	cases := map[string]string{"vist": "visit", "clik": "click", "titel": "title", "hover": "", "screenshot": ""}
	for in, want := range cases {
		known := commands
		if in == "titel" {
			known = expectations
		}
		if got := suggest(in, known); got != want {
			t.Errorf("suggest(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFindProject(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".goat"), 0o755)
	os.MkdirAll(filepath.Join(root, "src", "deep"), 0o755)
	os.WriteFile(filepath.Join(root, ".goat", "config"), []byte("# c\nbase http://localhost:8080\ntimeout 3s\nissues me/site\n"), 0o644)
	p, err := findProject(filepath.Join(root, "src", "deep"))
	if err != nil || p == nil {
		t.Fatalf("got %v, %v", p, err)
	}
	if p.Root != root || p.Base != "http://localhost:8080" || p.Timeout != 3*time.Second || p.Issues != "me/site" {
		t.Errorf("got %+v", p)
	}
	os.WriteFile(filepath.Join(root, ".goat", "config"), []byte("colour blue\n"), 0o644)
	if _, err := findProject(root); err == nil || !strings.Contains(err.Error(), `unknown setting "colour"`) {
		t.Errorf("bad key: %v", err)
	}
}

func TestInitProject(t *testing.T) {
	dir := t.TempDir()
	if err := initProject(dir, "http://localhost:5173"); err != nil {
		t.Fatal(err)
	}
	p, err := findProject(dir)
	if err != nil || p.Base != "http://localhost:5173" {
		t.Fatalf("got %+v, %v", p, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".goat", "smoke.goat")); err != nil {
		t.Error(err)
	}
	if err := initProject(dir, "x"); err == nil {
		t.Error("second init should refuse to overwrite")
	}
}

func TestNetErrors(t *testing.T) {
	srv := site()
	defer srv.Close()
	var ne netError
	if err := run(t, srv.URL, "visit http://127.0.0.1:1/"); !errors.As(err, &ne) {
		t.Errorf("connection refused should be a netError, got %v", err)
	}
	if err := run(t, srv.URL, "visit /nope\nexpect status 200"); errors.As(err, &ne) {
		t.Errorf("a 404 is a site bug, not a netError: %v", err)
	}
	if err := run(t, srv.URL, "visit /\nexpect assets ok"); errors.As(err, &ne) {
		t.Errorf("a missing asset is a site bug: %v", err)
	}
	if err := brokenErr("assets", []Resource{{URL: "u", Err: errors.New("timeout")}}); !errors.As(err, &ne) {
		t.Errorf("only network failures should be a netError: %v", err)
	}
}

func TestCrashRecovered(t *testing.T) {
	err := runStep(Step{Run: func(*Session) error { panic("boom") }}, nil)
	var ce *crashError
	if !errors.As(err, &ce) || ce.val != "boom" || !strings.Contains(string(ce.stack), "runStep") {
		t.Fatalf("got %v", err)
	}
}

// TestRunFilesIssues runs a whole project and checks that each kind of
// failure goes to the right place.
func TestRunFilesIssues(t *testing.T) {
	log := fakeGH(t, `[]`)
	srv := site()
	defer srv.Close()
	root := t.TempDir()
	goatDir := filepath.Join(root, ".goat")
	os.MkdirAll(goatDir, 0o755)
	files := map[string]string{
		"config":     fmt.Sprintf("base %s\nissues me/site\n", srv.URL),
		"pass.goat":  "visit /\nexpect status 200",
		"site.goat":  "visit /\nfill input[name=password] \"hunter2\"\nvisit /nope\nexpect status 200",
		"want.goat":  "visit /\nhover nav",
		"typo.goat":  "vist /",
		"net.goat":   "visit http://127.0.0.1:1/",
		"usage.goat": "expect title Home",
	}
	for name, body := range files {
		os.WriteFile(filepath.Join(goatDir, name), []byte(body), 0o644)
	}
	t.Chdir(root)
	if code := runTests(nil); code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
	l := readLog(t, log)
	creates := strings.Count(l, "ARGS issue create")
	if creates != 2 {
		t.Errorf("%d issues filed, want 2 (site bug + feature request)\n%s", creates, l)
	}
	for _, want := range []string{
		"--repo me/site --title [goat] .goat/site.goat fails: expect status 200",
		"--repo " + goatRepo + ` --title [goat] request: command "hover"`,
		"status 404, want 200",
	} {
		if !strings.Contains(l, want) {
			t.Errorf("log missing %q\n%s", want, l)
		}
	}
	if strings.Contains(l, "hunter2") {
		t.Errorf("fill value leaked into an issue:\n%s", l)
	}
	if strings.Contains(l, "vist") || strings.Contains(l, "127.0.0.1:1") {
		t.Errorf("typo or network failure was filed:\n%s", l)
	}
}
