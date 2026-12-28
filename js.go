package main

import (
	_ "embed"
)

// Page JS runs on goja (a JS engine in pure Go) against the page's own HTML
// tree, so goat's checks see what scripts did. There is no layout or
// rendering. Timers run on a virtual clock that skips ahead instead of waiting.

//go:embed dom.js
var domJS string