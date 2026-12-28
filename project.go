package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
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