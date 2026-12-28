package main

// Known names, for "did you mean" hints.
var (
	commands     = []string{"visit", "click", "fill", "submit", "expect"}
	expectations = []string{"status", "url", "title", "text", "element", "count", "no text", "no element", "no js errors",
		"meta", "links", "assets", "time", "weight", "requests"}
)

// unknownError is a command goat doesn't have; it may become a feature request.
type unknownError struct{ kind, name string }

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

type token struct {
	s      string
	quoted bool
}