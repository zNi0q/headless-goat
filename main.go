// goat is a tiny headless tester: HTTP, an HTML DOM and plain forms, no JS
// engine and no renderer, so it runs in a few MB.
package main

import (
	"errors"
	"flag"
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
	"github.com/zNi0q/headless-goat/internal/version"
)

const usage = `goat %s, a headless site tester

  goat [flags] [file.goat | dir ...]   run tests (default: the project's .goat/)
  goat init [base-url]                 add .goat/ to the current directory
  goat bug "what went wrong"           report a goat bug to %s
  goat request "what goat should do"   ask for a goat feature in %s

flags:
`

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "init":
			base := "http://localhost:3000"
			if len(os.Args) > 2 {
				base = os.Args[2]
			}
			cwd, _ := os.Getwd()
			check(project.Init(cwd, base))
			return
		case "bug", "request":
			if len(os.Args) != 3 {
				fail(2, `usage: goat %s "description"`, os.Args[1])
			}
			check(reportGoat(os.Args[1], os.Args[2]))
			return
		}
	}
	os.Exit(runTests(os.Args[1:]))
}

func check(err error) {
	if err != nil {
		fail(1, "%v", err)
	}
}

func fail(code int, format string, a ...any) {
	fmt.Fprintf(os.Stderr, "goat: "+format+"\n", a...)
	os.Exit(code)
}

func runTests(args []string) int {
	fs := flag.NewFlagSet("goat", flag.ExitOnError)
	base := fs.String("base", "", "base URL (default: base in .goat/config)")
	timeout := fs.Duration("timeout", 0, "per-request timeout (default: .goat/config, else 15s)")
	noIssues := fs.Bool("no-issues", false, "don't file GitHub issues for failures")
	dry := fs.Bool("dry", false, "print the issues that would be filed instead of filing them")
	js := fs.Bool("js", false, "run page scripts in every test (default: js in .goat/config)")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, usage, version.Version, report.GoatRepo, report.GoatRepo)
		fs.PrintDefaults()
	}
	fs.Parse(args)

	cwd, _ := os.Getwd()
	proj, err := project.Find(cwd)
	check(err)
	if proj == nil {
		proj = &project.Project{Root: cwd, Timeout: 15 * time.Second}
	}
	if *base != "" {
		proj.Base = *base
	}
	if *timeout != 0 {
		proj.Timeout = *timeout
	}
	proj.JS = proj.JS || *js
	u, err := url.Parse(proj.Base)
	if proj.Base == "" || err != nil || u.Host == "" {
		fail(2, "no valid base URL: run `goat init`, set base in .goat/config, or pass -base")
	}

	paths := fs.Args()
	if len(paths) == 0 {
		if proj.Dir == "" {
			fail(2, "no .goat/ folder here or above; run `goat init` or name test files")
		}
		paths = []string{proj.Dir}
	}
	files, err := collect(paths)
	check(err)
	if len(files) == 0 {
		fail(2, "no .goat files found")
	}

	tracker := &report.Tracker{Dry: *dry}
	file := func(repo, title, body string) {
		if *noIssues {
			return
		}
		msg, err := tracker.File(repo, title, body)
		if err != nil {
			msg = "not filed: " + err.Error()
		}
		fmt.Println("    →", term.Cyan(msg))
	}

	start := time.Now()
	failed := 0
	for _, f := range files {
		r := runFile(f, proj, u)
		if r.Err == nil {
			continue
		}
		failed++
		var (
			pe  *script.ParseError
			ue  *script.UnknownError
			ce  *crashError
			gm  *browser.MissingFeature
			net browser.NetError
		)
		switch {
		case errors.As(r.Err, &ue):
			if s := report.Suggest(ue.Name, ue.Known()); s != "" {
				fmt.Printf("    did you mean %s?\n", term.Yellow(s))
			} else {
				errors.As(r.Err, &pe)
				title, body := requestIssue(ue, pe.Text, r.Path, proj)
				file(report.GoatRepo, title, body)
			}
		case errors.As(r.Err, &pe):
			// a mistake in the test file, not in the site or goat
		case errors.As(r.Err, &ce):
			title, body := crashIssue(r, proj)
			file(report.GoatRepo, title, body)
		case errors.As(r.Err, &gm):
			for _, f := range gm.Features {
				title, body := missingIssue(f, r, proj)
				file(report.GoatRepo, title, body)
			}
		case errors.As(r.Err, &net):
			fmt.Println(term.Dim("    (network or server unreachable; not filed)"))
		case proj.Issues != "":
			title, body := siteBugIssue(r, proj, u.String())
			file(proj.Issues, title, body)
		}
	}
	passed, failures := term.Dim("0 passed"), term.Dim("0 failed")
	if n := len(files) - failed; n > 0 {
		passed = term.Green(term.Bold(fmt.Sprintf("%d passed", n)))
	}
	if failed > 0 {
		failures = term.Red(term.Bold(fmt.Sprintf("%d failed", failed)))
	}
	fmt.Printf("\n%s, %s · %s · peak memory %s\n", passed, failures,
		time.Since(start).Round(time.Millisecond), term.Cyan(peakRSS()))
	if failed > 0 {
		return 1
	}
	return 0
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
