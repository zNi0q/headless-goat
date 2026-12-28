package main

// Known names, for "did you mean" hints.
var (
	commands     = []string{"visit", "click", "fill", "submit", "expect"}
	expectations = []string{"status", "url", "title", "text", "element", "count", "no text", "no element", "no js errors",
		"meta", "links", "assets", "time", "weight", "requests"}
)