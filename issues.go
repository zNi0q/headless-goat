package main

import (
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
)

const (
	version  = "0.3.0"
	goatRepo = "zNi0q/headless-goat-issues" // private: where goat's own bugs and feature requests go
)

// Tracker files GitHub issues through the gh CLI, so goat never handles a
// token. An issue whose title is already open is not filed again.
type Tracker struct {
	Dry  bool
	open map[string]map[string]string // repo → open issue title → url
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
	return fmt.Sprintf("\n\n---\n_Filed by goat %s (%s/%s)_\n", version, runtime.GOOS, runtime.GOARCH)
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

func requestIssue(u *unknownError, line, path string, proj *Project) (title, body string) {
	title = fmt.Sprintf("[goat] request: %s %q", u.kind, u.name)
	body = fmt.Sprintf("A test in project **%s** uses a %s goat doesn't have yet.\n\n%s:\n```\n%s\n```",
		proj.Name(), u.kind, path, redact(line))
	return title, body
}