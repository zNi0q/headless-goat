package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zNi0q/headless-goat/internal/browser"
	"github.com/zNi0q/headless-goat/internal/report"
	"github.com/zNi0q/headless-goat/internal/script"
	"github.com/zNi0q/headless-goat/internal/testsite"
)

func TestCrashRecovered(t *testing.T) {
	err := runStep(script.Step{Run: func(*browser.Session) error { panic("boom") }}, nil)
	var ce *crashError
	if !errors.As(err, &ce) || ce.val != "boom" || !strings.Contains(string(ce.stack), "runStep") {
		t.Fatalf("got %v", err)
	}
}

// TestRunFilesIssues runs a whole project and checks that each kind of
// failure goes to the right place.
func TestRunFilesIssues(t *testing.T) {
	log := testsite.FakeGH(t, `[]`)
	srv := testsite.Site()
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
