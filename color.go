package main

import (
	"os"
)

// Colors are on only when stdout is a terminal and NO_COLOR is unset.
var useColor = func() bool {
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0 && os.Getenv("NO_COLOR") == ""
}()