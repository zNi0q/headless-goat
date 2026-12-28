// Package project finds a project's .goat/ folder and reads its config.
package project

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Project is a directory holding a .goat/ folder: tests plus a config file
//
//	base    http://localhost:3000
//	timeout 15s
//	issues  owner/repo      # file failing tests as GitHub issues here
//	js      on              # run page scripts in every test
type Project struct {
	Root    string // directory containing .goat/
	Dir     string // the .goat/ directory
	Base    string
	Timeout time.Duration
	Issues  string
	JS      bool
}

func (p *Project) Name() string { return filepath.Base(p.Root) }

// Find walks up from dir to the nearest .goat/ folder, like git does.
func Find(dir string) (*Project, error) {
	for {
		goatDir := filepath.Join(dir, ".goat")
		if info, err := os.Stat(goatDir); err == nil && info.IsDir() {
			p := &Project{Root: dir, Dir: goatDir, Timeout: 15 * time.Second}
			return p, p.readConfig()
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil, nil
		}
		dir = parent
	}
}

func (p *Project) readConfig() error {
	path := filepath.Join(p.Dir, "config")
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, _ := strings.Cut(line, " ")
		val = strings.TrimSpace(val)
		switch key {
		case "base":
			p.Base = val
		case "issues":
			p.Issues = val
		case "js":
			if val != "on" && val != "off" {
				return fmt.Errorf("%s:%d: js must be on or off", path, n)
			}
			p.JS = val == "on"
		case "timeout":
			if p.Timeout, err = time.ParseDuration(val); err != nil {
				return fmt.Errorf("%s:%d: %w", path, n, err)
			}
		default:
			return fmt.Errorf("%s:%d: unknown setting %q", path, n, key)
		}
	}
	return sc.Err()
}

var githubRemote = regexp.MustCompile(`github\.com[:/]([^/]+/[^/]+?)(\.git)?$`)

// Init creates .goat/config and a starter test in dir.
func Init(dir, base string) error {
	goatDir := filepath.Join(dir, ".goat")
	cfgPath := filepath.Join(goatDir, "config")
	if _, err := os.Stat(cfgPath); err == nil {
		return fmt.Errorf("%s already exists", cfgPath)
	}
	if err := os.MkdirAll(goatDir, 0o755); err != nil {
		return err
	}
	issues := "# issues owner/repo"
	out, err := exec.Command("git", "-C", dir, "remote", "get-url", "origin").Output()
	if m := githubRemote.FindStringSubmatch(strings.TrimSpace(string(out))); err == nil && m != nil {
		issues = "issues " + m[1]
	}
	cfg := fmt.Sprintf("base %s\ntimeout 15s\n%s\n", base, issues)
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		return err
	}
	smoke := "# Starter smoke test. Commands: see goat's README.\nvisit /\nexpect status 200\nexpect assets ok\nexpect links ok\n"
	smokePath := filepath.Join(goatDir, "smoke.goat")
	if _, err := os.Stat(smokePath); os.IsNotExist(err) {
		if err := os.WriteFile(smokePath, []byte(smoke), 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("created %s\n%s", cfgPath, cfg)
	return nil
}
