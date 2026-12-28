package report

import (
	"strings"
	"testing"

	"github.com/zNi0q/headless-goat/internal/testsite"
	"github.com/zNi0q/headless-goat/internal/version"
)

func TestTrackerDedupe(t *testing.T) {
	log := testsite.FakeGH(t, `[{"title":"[goat] old","url":"https://github.com/x/y/issues/1"}]`)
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
	l := testsite.ReadLog(t, log)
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
		if got := Redact(in); got != want {
			t.Errorf("redact(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSuggest(t *testing.T) {
	cases := map[string]string{"vist": "visit", "clik": "click", "titel": "title", "hover": "", "screenshot": ""}
	for in, want := range cases {
		known := []string{"visit", "click", "fill", "submit", "expect"}
		if in == "titel" {
			known = []string{"status", "url", "title", "text"}
		}
		if got := Suggest(in, known); got != want {
			t.Errorf("suggest(%q) = %q, want %q", in, got, want)
		}
	}
}
