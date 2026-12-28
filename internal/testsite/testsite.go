// Package testsite holds fixtures shared by goat's tests.
package testsite

import (
	"os"
	"path/filepath"
	"testing"
)

// FakeGH puts a gh script first on PATH. It logs every call (and the issue
// body from stdin) and answers "issue list" with openJSON.
func FakeGH(t *testing.T, openJSON string) (log string) {
	dir := t.TempDir()
	log = filepath.Join(dir, "gh.log")
	script := `#!/bin/sh
echo "ARGS $*" >> "$FAKE_GH_LOG"
case "$1 $2" in
"issue list") echo '` + openJSON + `' ;;
"issue create") cat >> "$FAKE_GH_LOG"; echo "https://github.com/x/y/issues/7" ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_GH_LOG", log)
	return log
}

func ReadLog(t *testing.T, path string) string {
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}
