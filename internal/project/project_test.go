package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFindProject(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".goat"), 0o755)
	os.MkdirAll(filepath.Join(root, "src", "deep"), 0o755)
	os.WriteFile(filepath.Join(root, ".goat", "config"), []byte("# c\nbase http://localhost:8080\ntimeout 3s\nissues me/site\n"), 0o644)
	p, err := Find(filepath.Join(root, "src", "deep"))
	if err != nil || p == nil {
		t.Fatalf("got %v, %v", p, err)
	}
	if p.Root != root || p.Base != "http://localhost:8080" || p.Timeout != 3*time.Second || p.Issues != "me/site" {
		t.Errorf("got %+v", p)
	}
	os.WriteFile(filepath.Join(root, ".goat", "config"), []byte("colour blue\n"), 0o644)
	if _, err := Find(root); err == nil || !strings.Contains(err.Error(), `unknown setting "colour"`) {
		t.Errorf("bad key: %v", err)
	}
}

func TestInitProject(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, "http://localhost:5173"); err != nil {
		t.Fatal(err)
	}
	p, err := Find(dir)
	if err != nil || p.Base != "http://localhost:5173" {
		t.Fatalf("got %+v, %v", p, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".goat", "smoke.goat")); err != nil {
		t.Error(err)
	}
	if err := Init(dir, "x"); err == nil {
		t.Error("second init should refuse to overwrite")
	}
}
