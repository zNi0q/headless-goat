package main

import (
	"fmt"
	"strconv"
	"strings"
)

// Known names, for "did you mean" hints.
var (
	commands     = []string{"visit", "click", "fill", "submit", "expect"}
	expectations = []string{"status", "url", "title", "text", "element", "count", "no text", "no element", "no js errors",
		"meta", "links", "assets", "time", "weight", "requests"}
)

// unknownError is a command goat doesn't have; it may become a feature request.
type unknownError struct{ kind, name string }

func (e *unknownError) Error() string { return fmt.Sprintf("unknown %s %q", e.kind, e.name) }

func (e *unknownError) known() []string {
	if e.kind == "command" {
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

func fmtBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.2fMB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1fKB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%dB", n)
}
