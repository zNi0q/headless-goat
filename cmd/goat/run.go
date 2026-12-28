package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/zNi0q/headless-goat/internal/browser"
	"github.com/zNi0q/headless-goat/internal/project"
	"github.com/zNi0q/headless-goat/internal/report"
	"github.com/zNi0q/headless-goat/internal/script"
	"github.com/zNi0q/headless-goat/internal/term"
)

// Result is the outcome of one test file.
type Result struct {
	Path   string      // relative to the project root
	Step   script.Step // the failing step
	Err    error
	Passed []string
}

type crashError struct {
	val   any
	stack []byte
}

func (e *crashError) Error() string { return fmt.Sprintf("goat crashed: %v", e.val) }

func runFile(path string, proj *project.Project, base *url.URL) (r Result) {
	r.Path = path
	if abs, err := filepath.Abs(path); err == nil {
		if rel, err := filepath.Rel(proj.Root, abs); err == nil && !strings.HasPrefix(rel, "..") {
			r.Path = rel
		}
	}
	fmt.Println(term.Bold(r.Path))
	f, err := os.Open(path)
	if err != nil {
		r.Err = err
		fmt.Printf("  %s %s\n", term.Red("✗"), term.ErrText(err))
		return r
	}
	steps, err := script.Parse(f)
	f.Close()
	if err != nil {
		r.Err = err
		fmt.Printf("  %s %s\n", term.Red("✗"), term.ErrText(err))
		return r
	}
	s := browser.NewSession(base, proj.Timeout)
	s.JS = proj.JS || slices.ContainsFunc(steps, func(st script.Step) bool { return st.JS })
	for _, st := range steps {
		t := time.Now()
		if err := runStep(st, s); err != nil {
			r.Step, r.Err = st, err
			fmt.Printf("  %s %s\n    %s %s\n", term.Red("✗"), term.Red(term.Bold(st.Text)), term.Dim(fmt.Sprintf("line %d:", st.Line)), term.ErrText(err))
			return r
		}
		r.Passed = append(r.Passed, report.Redact(st.Text))
		fmt.Printf("  %s %s  %s\n", term.Green("✓"), st.Text, took(time.Since(t)))
	}
	return r
}

// took shows a step's duration, in yellow when it is slow.
func took(d time.Duration) string {
	s := d.Round(time.Millisecond).String()
	if d >= time.Second {
		return term.Yellow(s)
	}
	return term.Dim(s)
}

// runStep turns a panic inside goat into an error that gets reported as a goat bug.
func runStep(st script.Step, s *browser.Session) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = &crashError{v, debug.Stack()}
		}
	}()
	return st.Run(s)
}

func reportGoat(kind, text string) error {
	cwd, _ := os.Getwd()
	title := fmt.Sprintf("[goat] %s: %s", kind, report.Clip(text, 90))
	msg, err := (&report.Tracker{}).File(report.GoatRepo, title, text+fmt.Sprintf("\n\nReported from `%s`.", filepath.Base(cwd)))
	if err == nil {
		fmt.Println(msg)
	}
	return err
}

func peakRSS() string {
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) != nil {
		return "?"
	}
	return browser.FormatBytes(ru.Maxrss << 10) // Linux reports KB
}
