package main

import (
	_ "embed"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/dop251/goja"
	"golang.org/x/net/html"
)

// Page JS runs on goja (a JS engine in pure Go) against the page's own HTML
// tree, so goat's checks see what scripts did. There is no layout or
// rendering. Timers run on a virtual clock that skips ahead instead of waiting.

//go:embed dom.js
var domJS string

var domProg = goja.MustCompile("goat/dom.js", domJS, true)

const (
	jsBudget   = 5000.0 // ms of page time to simulate
	jsMaxTasks = 20000
)

// JSError is an uncaught exception, console.error call or unhandled rejection.
type JSError struct {
	Msg, Where string
	Missing    string // a browser feature goat lacks and the page needed; "" for a page bug
}

func (e JSError) String() string {
	if e.Where == "" {
		return e.Msg
	}
	return e.Msg + " at " + e.Where
}

var stackAt = regexp.MustCompile(`at (?:\S+ \()?([^()\s]+:\d+:\d+)`)

var (
	noMember    = regexp.MustCompile(`has no member '([^']+)'`)
	usedMissing = regexp.MustCompile(`is not an object: undefined|is not a function|of undefined`)
	notDefined  = regexp.MustCompile(`ReferenceError: ([\w$]+) is not defined`)
	unsupported = regexp.MustCompile(`goat: unsupported (.+)$`)
)

// Browser globals goat doesn't provide yet; a ReferenceError for one of
// these means goat is missing a feature, not that the page is broken.
var browserGlobals = strings.Fields(`fetch XMLHttpRequest WebSocket EventSource MutationObserver
IntersectionObserver ResizeObserver PerformanceObserver matchMedia getComputedStyle localStorage
sessionStorage indexedDB caches history URL URLSearchParams TextEncoder TextDecoder AbortController
AbortSignal Headers Request Response FormData Blob File FileReader ReadableStream WritableStream
TransformStream structuredClone atob btoa crypto MessageChannel BroadcastChannel Worker
requestIdleCallback cancelIdleCallback DOMParser Image Audio innerWidth innerHeight outerWidth
outerHeight scrollX scrollY pageXOffset pageYOffset devicePixelRatio screen visualViewport scrollTo
scroll scrollBy getSelection alert confirm prompt open close focus blur postMessage CSS
CSSStyleSheet customElements ShadowRoot HTMLCollection NodeList DOMException DOMRect TreeWalker
NodeFilter Range Selection ErrorEvent PopStateEvent HashChangeEvent PointerEvent TouchEvent
WheelEvent InputEvent FocusEvent AnimationEvent TransitionEvent StorageEvent reportError
trustedTypes Intl WeakRef FinalizationRegistry`)

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

func attrKey(n *html.Node, name string) string {
	if n.Namespace == "" {
		return strings.ToLower(name)
	}
	return name
}

// rawText is textContent: all descendant text, scripts included.
func rawText(n *html.Node) string {
	if n.Type == html.TextNode || n.Type == html.CommentNode {
		return n.Data
	}
	var b strings.Builder
	walk(n, func(c *html.Node) {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
	})
	return b.String()
}

func clone(n *html.Node, deep bool) *html.Node {
	c := &html.Node{Type: n.Type, Data: n.Data, DataAtom: n.DataAtom, Namespace: n.Namespace, Attr: slices.Clone(n.Attr)}
	if deep {
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			c.AppendChild(clone(k, true))
		}
	}
	return c
}

func urlParts(u *url.URL) map[string]any {
	search, hash := "", ""
	if u.RawQuery != "" {
		search = "?" + u.RawQuery
	}
	if u.Fragment != "" {
		hash = "#" + u.EscapedFragment()
	}
	if u.Path == "" && u.Opaque == "" && u.Host != "" {
		c := *u // browsers always show a root path: https://h.io/
		c.Path = "/"
		u = &c
	}
	path := u.EscapedPath()
	pass, _ := u.User.Password()
	return map[string]any{
		"href": u.String(), "protocol": u.Scheme + ":", "host": u.Host, "hostname": u.Hostname(),
		"port": u.Port(), "pathname": path, "search": search, "hash": hash,
		"origin": u.Scheme + "://" + u.Host, "username": u.User.Username(), "password": pass,
	}
}

func render(ns ...*html.Node) string {
	var b strings.Builder
	for _, n := range ns {
		html.Render(&b, n)
	}
	return b.String()
}