package main

import (
	_ "embed"
	"regexp"

	"github.com/dop251/goja"
)

// Page JS runs on goja (a JS engine in pure Go) against the page's own HTML
// tree, so goat's checks see what scripts did. There is no layout or
// rendering. Timers run on a virtual clock that skips ahead instead of waiting.

//go:embed dom.js
var domJS string

var domProg = goja.MustCompile("goat/dom.js", domJS, true)

const (
	jsBudget   = 5000.0 // ms of page time to simulate
	jsMaxTasks = 20000
)

// JSError is an uncaught exception, console.error call or unhandled rejection.
type JSError struct {
	Msg, Where string
	Missing    string // a browser feature goat lacks and the page needed; "" for a page bug
}

func (e JSError) String() string {
	if e.Where == "" {
		return e.Msg
	}
	return e.Msg + " at " + e.Where
}

var stackAt = regexp.MustCompile(`at (?:\S+ \()?([^()\s]+:\d+:\d+)`)

var (
	noMember    = regexp.MustCompile(`has no member '([^']+)'`)
	usedMissing = regexp.MustCompile(`is not an object: undefined|is not a function|of undefined`)
	notDefined  = regexp.MustCompile(`ReferenceError: ([\w$]+) is not defined`)
	unsupported = regexp.MustCompile(`goat: unsupported (.+)$`)
)