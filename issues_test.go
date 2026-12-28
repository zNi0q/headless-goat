package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zNi0q/headless-goat/internal/report"
	"github.com/zNi0q/headless-goat/internal/testsite"
)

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
	log := testsite.FakeGH(t, `[]`)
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
	l := testsite.ReadLog(t, log)
	creates := strings.Count(l, "ARGS issue create")
	if creates != 2 {
		t.Errorf("%d issues filed, want 2 (site bug + feature request)\n%s", creates, l)
	}
	for _, want := range []string{
		"--repo me/site --title [goat] .goat/site.goat fails: expect status 200",
		"--repo " + report.GoatRepo + ` --title [goat] request: command "hover"`,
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
