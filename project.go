package main

import (
	"path/filepath"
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