// goat is a tiny headless tester: HTTP, an HTML DOM and plain forms, no JS
// engine and no renderer, so it runs in a few MB.
package main

import (
	"fmt"
	"os"
)

const usage = `goat %s, a headless site tester

  goat [flags] [file.goat | dir ...]   run tests (default: the project's .goat/)
  goat init [base-url]                 add .goat/ to the current directory
  goat bug "what went wrong"           report a goat bug to %s
  goat request "what goat should do"   ask for a goat feature in %s

flags:
`

func fail(code int, format string, a ...any) {
	fmt.Fprintf(os.Stderr, "goat: "+format+"\n", a...)
	os.Exit(code)
}