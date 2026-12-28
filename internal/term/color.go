// Package term colors goat's terminal output.
package term

import (
	"os"
	"regexp"
	"strings"
)

// Colors are on only when stdout is a terminal and NO_COLOR is unset.
var Enabled = func() bool {
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0 && os.Getenv("NO_COLOR") == ""
}()

func paint(code, s string) string {
	if !Enabled || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func Green(s string) string  { return paint("32", s) }
func Red(s string) string    { return paint("31", s) }
func Yellow(s string) string { return paint("33", s) }
func Cyan(s string) string   { return paint("36", s) }
func Dim(s string) string    { return paint("2", s) }
func Bold(s string) string   { return paint("1", s) }

// brokenLine matches the "    404 https://..." lines of a broken links/assets error.
var brokenLine = regexp.MustCompile(`^(\s+)(\d{3}|ERR)( .*)$`)

// ErrText colors an error message: the first line in Yellow, and the status
// codes of broken resources in Red.
func ErrText(err error) string {
	lines := strings.Split(err.Error(), "\n")
	lines[0] = Yellow(lines[0])
	for i, l := range lines[1:] {
		if m := brokenLine.FindStringSubmatch(l); m != nil {
			lines[i+1] = m[1] + Red(m[2]) + m[3]
		} else {
			lines[i+1] = Dim(l)
		}
	}
	return strings.Join(lines, "\n")
}
