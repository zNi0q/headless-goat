package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strings"

	"github.com/zNi0q/headless-goat/internal/version"
)

// goatRepo is private: where goat's own bugs and feature requests go.
const goatRepo = "zNi0q/headless-goat-issues"

// Tracker files GitHub issues through the gh CLI, so goat never handles a
// token. An issue whose title is already open is not filed again.
type Tracker struct {
	Dry  bool
	open map[string]map[string]string // repo → open issue title → url
}

func (t *Tracker) openIssues(repo string) (map[string]string, error) {
	if m, ok := t.open[repo]; ok {
		return m, nil
	}
	out, err := gh("issue", "list", "--repo", repo, "--state", "open", "--limit", "500", "--json", "title,url")
	if err != nil {
		return nil, err
	}
	var list []struct{ Title, URL string }
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, fmt.Errorf("gh issue list: %w", err)
	}
	m := map[string]string{}
	for _, i := range list {
		m[i.Title] = i.URL
	}
	if t.open == nil {
		t.open = map[string]map[string]string{}
	}
	t.open[repo] = m
	return m, nil
}

// File opens an issue unless one with the same title is already open, and
// returns a line describing what happened.
func (t *Tracker) File(repo, title, body string) (string, error) {
	open, err := t.openIssues(repo)
	if err != nil {
		return "", err
	}
	if url, ok := open[title]; ok {
		return "already open: " + url, nil
	}
	if t.Dry {
		return fmt.Sprintf("would file in %s: %s", repo, title), nil
	}
	cmd := exec.Command("gh", "issue", "create", "--repo", repo, "--title", title, "--body-file", "-")
	cmd.Stdin = strings.NewReader(body + footer())
	out, err := cmd.Output()
	if err != nil {
		return "", ghErr(err)
	}
	url := strings.TrimSpace(string(out))
	open[title] = url
	return "filed " + url, nil
}

func gh(args ...string) ([]byte, error) {
	out, err := exec.Command("gh", args...).Output()
	return out, ghErr(err)
}

func ghErr(err error) error {
	var ee *exec.ExitError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, exec.ErrNotFound):
		return errors.New("gh CLI not installed; issue not filed")
	case errors.As(err, &ee):
		return fmt.Errorf("gh: %s", strings.TrimSpace(string(ee.Stderr)))
	}
	return err
}

func footer() string {
	return fmt.Sprintf("\n\n---\n_Filed by goat %s (%s/%s)_\n", version.Version, runtime.GOOS, runtime.GOARCH)
}

// quoted values in fill steps can be passwords; keep them out of issues.
var fillValue = regexp.MustCompile(`^(fill\s.*?\s)"(?:[^"\\]|\\.)*"$`)

func redact(step string) string {
	return fillValue.ReplaceAllString(step, `$1"•••"`)
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		return s[:n-1] + "…"
	}
	return s
}

func siteBugIssue(r Result, proj *Project, base string) (title, body string) {
	title = fmt.Sprintf("[goat] %s fails: %s", r.Path, clip(redact(r.Step.Text), 80))
	var b bytes.Buffer
	fmt.Fprintf(&b, "goat test **%s** failed against `%s`.\n\n", r.Path, base)
	fmt.Fprintf(&b, "Failing step (line %d):\n```\n%s\n```\n", r.Step.Line, redact(r.Step.Text))
	fmt.Fprintf(&b, "Error:\n```\n%s\n```\n", r.Err)
	if len(r.Passed) > 0 {
		fmt.Fprintf(&b, "Steps that passed before it:\n```\n%s\n```\n", strings.Join(r.Passed, "\n"))
	}
	fmt.Fprintf(&b, "\nReproduce: `cd %s && goat %s`", proj.Name(), r.Path)
	return title, b.String()
}

func crashIssue(r Result, proj *Project) (title, body string) {
	var c *crashError
	errors.As(r.Err, &c)
	title = "[goat] crash: " + clip(fmt.Sprint(c.val), 90)
	body = fmt.Sprintf("goat panicked in project **%s**, %s line %d:\n```\n%s\n```\n\nPanic: `%v`\n```\n%s\n```",
		proj.Name(), r.Path, r.Step.Line, redact(r.Step.Text), c.val, c.stack)
	return title, body
}

func requestIssue(u *unknownError, line, path string, proj *Project) (title, body string) {
	title = fmt.Sprintf("[goat] request: %s %q", u.kind, u.name)
	body = fmt.Sprintf("A test in project **%s** uses a %s goat doesn't have yet.\n\n%s:\n```\n%s\n```",
		proj.Name(), u.kind, path, redact(line))
	return title, body
}

func missingIssue(feature string, r Result, proj *Project) (title, body string) {
	title = "[goat] request: js " + clip(feature, 80)
	body = fmt.Sprintf("Page JS in project **%s** needs `%s`, which goat doesn't implement yet, so %s can't pass.\n\nWhat goat saw:\n```\n%s\n```",
		proj.Name(), feature, r.Path, r.Err)
	return title, body
}

// suggest returns the known name closest to s if it is likely a typo.
func suggest(s string, known []string) string {
	best, bestD := "", 3
	for _, k := range known {
		if d := editDistance(s, k); d < bestD {
			best, bestD = k, d
		}
	}
	return best
}

func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}
