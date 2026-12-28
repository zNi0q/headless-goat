// Package script parses .goat test files into steps a browser.Session runs.
package script

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/zNi0q/headless-goat/internal/browser"
	"github.com/zNi0q/headless-goat/internal/dom"
)

// Step is one line of a .goat file, compiled into the action it performs.
type Step struct {
	Line int
	Text string
	Run  func(*browser.Session) error
	JS   bool // the step needs page JS to run
}

// Known names, for "did you mean" hints.
var (
	commands     = []string{"visit", "click", "fill", "submit", "expect"}
	expectations = []string{"status", "url", "title", "text", "element", "count", "no text", "no element", "no js errors",
		"meta", "links", "assets", "time", "weight", "requests"}
)

// UnknownError is a command goat doesn't have; it may become a feature request.
type UnknownError struct{ Kind, Name string }

func (e *UnknownError) Error() string { return fmt.Sprintf("unknown %s %q", e.Kind, e.Name) }

// Known lists the names goat does have, for "did you mean" hints.
func (e *UnknownError) Known() []string {
	if e.Kind == "command" {
		return commands
	}
	return expectations
}

type ParseError struct {
	Line int
	Text string
	Err  error
}

func (e *ParseError) Error() string { return fmt.Sprintf("line %d: %s: %v", e.Line, e.Text, e.Err) }
func (e *ParseError) Unwrap() error { return e.Err }

type token struct {
	s      string
	quoted bool
}

// tokenize splits on spaces. A token starting with " is a Go-style string;
// [...] in a selector stays one token even if it holds spaces or quotes.
func tokenize(line string) ([]token, error) {
	var toks []token
	i := 0
	for i < len(line) {
		if line[i] == ' ' || line[i] == '\t' {
			i++
			continue
		}
		if line[i] == '"' {
			j := i + 1
			for j < len(line) && (line[j] != '"' || line[j-1] == '\\') {
				j++
			}
			if j == len(line) {
				return nil, fmt.Errorf("unclosed quote")
			}
			s, err := strconv.Unquote(line[i : j+1])
			if err != nil {
				return nil, err
			}
			toks = append(toks, token{s, true})
			i = j + 1
			continue
		}
		j, depth, inQuote := i, 0, false
		for j < len(line) {
			c := line[j]
			if c == '"' && depth > 0 {
				inQuote = !inQuote
			} else if !inQuote && c == '[' {
				depth++
			} else if !inQuote && c == ']' {
				depth--
			} else if depth == 0 && (c == ' ' || c == '\t') {
				break
			}
			j++
		}
		toks = append(toks, token{line[i:j], false})
		i = j
	}
	return toks, nil
}

// joinSel turns unquoted tokens back into a selector string.
func joinSel(toks []token) (string, error) {
	parts := make([]string, len(toks))
	for i, t := range toks {
		if t.quoted {
			return "", fmt.Errorf("unexpected string %q in selector", t.s)
		}
		parts[i] = t.s
	}
	if len(parts) == 0 {
		return "", fmt.Errorf("missing selector")
	}
	return strings.Join(parts, " "), nil
}

func Parse(r io.Reader) ([]Step, error) {
	var steps []Step
	sc := bufio.NewScanner(r)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		run, err := compile(line)
		if err != nil {
			return nil, &ParseError{n, line, err}
		}
		steps = append(steps, Step{n, line, run, strings.Join(strings.Fields(line), " ") == "expect no js errors"})
	}
	return steps, sc.Err()
}

func compile(line string) (func(*browser.Session) error, error) {
	toks, err := tokenize(line)
	if err != nil {
		return nil, err
	}
	verb, args := toks[0].s, toks[1:]
	switch verb {
	case "visit":
		if len(args) != 1 {
			return nil, fmt.Errorf("usage: visit <path>")
		}
		return func(s *browser.Session) error { return s.Visit(args[0].s) }, nil

	case "click":
		if len(args) == 1 && args[0].quoted {
			return func(s *browser.Session) error { return s.ClickText(args[0].s) }, nil
		}
		sel, err := parseSel(args)
		if err != nil {
			return nil, err
		}
		return func(s *browser.Session) error { return s.ClickSel(sel) }, nil

	case "fill":
		if len(args) < 2 || !args[len(args)-1].quoted {
			return nil, fmt.Errorf(`usage: fill <selector> "value"`)
		}
		sel, err := parseSel(args[:len(args)-1])
		if err != nil {
			return nil, err
		}
		val := args[len(args)-1].s
		return func(s *browser.Session) error { return s.Fill(sel, val) }, nil

	case "submit":
		var sel dom.Selector
		if len(args) > 0 {
			if sel, err = parseSel(args); err != nil {
				return nil, err
			}
		}
		return func(s *browser.Session) error { return s.Submit(sel) }, nil

	case "expect":
		if len(args) == 0 {
			return nil, fmt.Errorf("expect what?")
		}
		return compileExpect(args[0].s, args[1:])
	}
	return nil, &UnknownError{"command", verb}
}

func parseSel(toks []token) (dom.Selector, error) {
	s, err := joinSel(toks)
	if err != nil {
		return nil, err
	}
	return dom.ParseSelector(s)
}

func compileExpect(what string, args []token) (func(*browser.Session) error, error) {
	one := func() (token, error) {
		if len(args) != 1 {
			return token{}, fmt.Errorf("expect %s takes one value", what)
		}
		return args[0], nil
	}
	switch what {
	case "status":
		t, err := one()
		if err != nil {
			return nil, err
		}
		code, err := strconv.Atoi(t.s)
		if err != nil {
			return nil, err
		}
		return func(s *browser.Session) error { return s.ExpectStatus(code) }, nil

	case "url":
		t, err := one()
		if err != nil {
			return nil, err
		}
		return func(s *browser.Session) error { return s.ExpectURL(t.s) }, nil

	case "title", "text":
		t, err := one()
		if err != nil || !t.quoted {
			return nil, fmt.Errorf(`usage: expect %s "substring"`, what)
		}
		if what == "title" {
			return func(s *browser.Session) error { return s.ExpectTitle(t.s) }, nil
		}
		return func(s *browser.Session) error { return s.ExpectText(t.s, true) }, nil

	case "element":
		sel, err := parseSel(args)
		if err != nil {
			return nil, err
		}
		return func(s *browser.Session) error { return s.ExpectCount(sel, -1) }, nil

	case "count":
		if len(args) < 2 {
			return nil, fmt.Errorf("usage: expect count <selector> <n>")
		}
		n, err := strconv.Atoi(args[len(args)-1].s)
		if err != nil {
			return nil, err
		}
		sel, err := parseSel(args[:len(args)-1])
		if err != nil {
			return nil, err
		}
		return func(s *browser.Session) error { return s.ExpectCount(sel, n) }, nil

	case "no":
		if len(args) < 2 {
			return nil, fmt.Errorf(`usage: expect no text "x" | expect no element <selector>`)
		}
		switch args[0].s {
		case "text":
			if len(args) != 2 || !args[1].quoted {
				return nil, fmt.Errorf(`usage: expect no text "x"`)
			}
			return func(s *browser.Session) error { return s.ExpectText(args[1].s, false) }, nil
		case "element":
			sel, err := parseSel(args[1:])
			if err != nil {
				return nil, err
			}
			return func(s *browser.Session) error { return s.ExpectCount(sel, 0) }, nil
		case "js":
			if len(args) != 2 || args[1].s != "errors" {
				return nil, fmt.Errorf("usage: expect no js errors")
			}
			return func(s *browser.Session) error { return s.ExpectNoJSErrors() }, nil
		}
		return nil, &UnknownError{"expectation", "no " + args[0].s}

	case "meta":
		if len(args) == 0 || len(args) > 2 || args[0].quoted {
			return nil, fmt.Errorf(`usage: expect meta <name> ["substring"]`)
		}
		want := ""
		if len(args) == 2 {
			want = args[1].s
		}
		return func(s *browser.Session) error { return s.ExpectMeta(args[0].s, want) }, nil

	case "links", "assets":
		if len(args) != 1 || args[0].s != "ok" {
			return nil, fmt.Errorf("usage: expect %s ok", what)
		}
		if what == "links" {
			return func(s *browser.Session) error { return s.ExpectLinksOK() }, nil
		}
		return func(s *browser.Session) error { return s.ExpectAssetsOK() }, nil

	case "time", "weight", "requests":
		if len(args) != 2 || args[0].s != "<" {
			return nil, fmt.Errorf("usage: expect %s < <limit>", what)
		}
		switch what {
		case "time":
			d, err := time.ParseDuration(args[1].s)
			if err != nil {
				return nil, err
			}
			return func(s *browser.Session) error { return s.ExpectTime(d) }, nil
		case "weight":
			b, err := parseBytes(args[1].s)
			if err != nil {
				return nil, err
			}
			return func(s *browser.Session) error { return s.ExpectWeight(b) }, nil
		default:
			n, err := strconv.Atoi(args[1].s)
			if err != nil {
				return nil, err
			}
			return func(s *browser.Session) error { return s.ExpectRequests(n) }, nil
		}
	}
	return nil, &UnknownError{"expectation", what}
}

func parseBytes(s string) (int64, error) {
	units := []struct {
		suffix string
		mult   float64
	}{{"KB", 1 << 10}, {"MB", 1 << 20}, {"GB", 1 << 30}, {"B", 1}}
	up := strings.ToUpper(s)
	for _, u := range units {
		if num, ok := strings.CutSuffix(up, u.suffix); ok {
			f, err := strconv.ParseFloat(num, 64)
			if err != nil {
				return 0, err
			}
			return int64(f * u.mult), nil
		}
	}
	return 0, fmt.Errorf("size %q needs a unit: B, KB, MB, GB", s)
}
