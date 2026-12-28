package term

import (
	"errors"
	"strings"
	"testing"
)

func TestColor(t *testing.T) {
	defer func(old bool) { Enabled = old }(Enabled)
	err := errors.New("2 of 9 links broken:\n    404 http://x/a\n    ERR http://x/b (timeout)\n    ...and 1 more")
	Enabled = false
	if got := ErrText(err); got != err.Error() {
		t.Errorf("no-color output changed: %q", got)
	}
	Enabled = true
	got := ErrText(err)
	for _, want := range []string{"\x1b[33m2 of 9 links broken:\x1b[0m", "    \x1b[31m404\x1b[0m http://x/a", "    \x1b[31mERR\x1b[0m http://x/b", "\x1b[2m    ...and 1 more\x1b[0m"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}
