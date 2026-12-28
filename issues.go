package main

import (
	"fmt"
	"regexp"
	"runtime"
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

func footer() string {
	return fmt.Sprintf("\n\n---\n_Filed by goat %s (%s/%s)_\n", version, runtime.GOOS, runtime.GOARCH)
}

// quoted values in fill steps can be passwords; keep them out of issues.
var fillValue = regexp.MustCompile(`^(fill\s.*?\s)"(?:[^"\\]|\\.)*"$`)

func redact(step string) string {
	return fillValue.ReplaceAllString(step, `$1"•••"`)
}