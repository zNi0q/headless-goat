package main

import (
	"os"
	"regexp"
	"strings"
)

// Colors are on only when stdout is a terminal and NO_COLOR is unset.
var useColor = func() bool {
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0 && os.Getenv("NO_COLOR") == ""
}()

func paint(code, s string) string {
	if !useColor || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func green(s string) string  { return paint("32", s) }
func red(s string) string    { return paint("31", s) }
func yellow(s string) string { return paint("33", s) }
func cyan(s string) string   { return paint("36", s) }
func dim(s string) string    { return paint("2", s) }
func bold(s string) string   { return paint("1", s) }

// brokenLine matches the "    404 https://..." lines of a broken links/assets error.
var brokenLine = regexp.MustCompile(`^(\s+)(\d{3}|ERR)( .*)$`)

// errText colors an error message: the first line in yellow, and the status
// codes of broken resources in red.
func errText(err error) string {
	lines := strings.Split(err.Error(), "\n")
	lines[0] = yellow(lines[0])
	for i, l := range lines[1:] {
		if m := brokenLine.FindStringSubmatch(l); m != nil {
			lines[i+1] = m[1] + red(m[2]) + m[3]
		} else {
			lines[i+1] = dim(l)
		}
	}
	return strings.Join(lines, "\n")
}
