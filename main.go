// goat is a tiny headless tester: HTTP, an HTML DOM and plain forms, no JS
// engine and no renderer, so it runs in a few MB.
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
)

const usage = `goat %s, a headless site tester

  goat [flags] [file.goat | dir ...]   run tests (default: the project's .goat/)
  goat init [base-url]                 add .goat/ to the current directory
  goat bug "what went wrong"           report a goat bug to %s
  goat request "what goat should do"   ask for a goat feature in %s

flags:
`

func check(err error) {
	if err != nil {
		fail(1, "%v", err)
	}
}

func fail(code int, format string, a ...any) {
	fmt.Fprintf(os.Stderr, "goat: "+format+"\n", a...)
	os.Exit(code)
}

func collect(paths []string) ([]string, error) {
	var files []string
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			files = append(files, p)
			continue
		}
		err = filepath.WalkDir(p, func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(path, ".goat") {
				files = append(files, path)
			}
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	slices.Sort(files)
	return files, nil
}

// Result is the outcome of one test file.
type Result struct {
	Path   string // relative to the project root
	Step   Step   // the failing step
	Err    error
	Passed []string
}

type crashError struct {
	val   any
	stack []byte
}

func (e *crashError) Error() string { return fmt.Sprintf("goat crashed: %v", e.val) }

func runFile(path string, proj *Project, base *url.URL) (r Result) {
	r.Path = path
	if abs, err := filepath.Abs(path); err == nil {
		if rel, err := filepath.Rel(proj.Root, abs); err == nil && !strings.HasPrefix(rel, "..") {
			r.Path = rel
		}
	}
	fmt.Println(bold(r.Path))
	f, err := os.Open(path)
	if err != nil {
		r.Err = err
		fmt.Printf("  %s %s\n", red("✗"), errText(err))
		return r
	}
	steps, err := Parse(f)
	f.Close()
	if err != nil {
		r.Err = err
		fmt.Printf("  %s %s\n", red("✗"), errText(err))
		return r
	}
	s := NewSession(base, proj.Timeout)
	s.JS = proj.JS || slices.ContainsFunc(steps, func(st Step) bool { return st.JS })
	for _, st := range steps {
		t := time.Now()
		if err := runStep(st, s); err != nil {
			r.Step, r.Err = st, err
			fmt.Printf("  %s %s\n    %s %s\n", red("✗"), red(bold(st.Text)), dim(fmt.Sprintf("line %d:", st.Line)), errText(err))
			return r
		}
		r.Passed = append(r.Passed, redact(st.Text))
		fmt.Printf("  %s %s  %s\n", green("✓"), st.Text, took(time.Since(t)))
	}
	return r
}

// took shows a step's duration, in yellow when it is slow.
func took(d time.Duration) string {
	s := d.Round(time.Millisecond).String()
	if d >= time.Second {
		return yellow(s)
	}
	return dim(s)
}

// runStep turns a panic inside goat into an error that gets reported as a goat bug.
func runStep(st Step, s *Session) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = &crashError{v, debug.Stack()}
		}
	}()
	return st.Run(s)
}

func peakRSS() string {
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) != nil {
		return "?"
	}
	return fmtBytes(ru.Maxrss << 10) // Linux reports KB
}
