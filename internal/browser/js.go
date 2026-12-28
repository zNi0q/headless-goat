package browser

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/zNi0q/headless-goat/internal/dom"
	"github.com/zNi0q/headless-goat/internal/version"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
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

type jsTask struct {
	at       float64
	seq, id  int
	every    float64
	run      func()
	canceled bool
}

type jsPage struct {
	s        *Session
	p        *Page
	vm       *goja.Runtime
	bridge   *goja.Object
	ids      map[*html.Node]int
	nodes    []*html.Node
	frags    map[*html.Node]bool
	started  map[*html.Node]bool
	current  *html.Node
	state    string
	now      float64
	seq      int
	tasks    []*jsTask
	byID     map[int]*jsTask
	pending  int // scripts and stylesheets still loading
	inline   int
	dead     bool
	missing  map[string]string // property → type it was missing on
	lastMiss string            // the latest missing read in the running script or callback
	rejects  []*goja.Promise
	open     map[*goja.Promise]string // unhandled rejection → lastMiss when it happened
	Errors   []JSError
}

func runJS(s *Session, p *Page) *jsPage {
	j := &jsPage{
		s: s, p: p, vm: goja.New(), state: "loading",
		ids: map[*html.Node]int{}, nodes: []*html.Node{nil}, frags: map[*html.Node]bool{},
		started: map[*html.Node]bool{}, byID: map[int]*jsTask{}, missing: map[string]string{},
		open: map[*goja.Promise]string{},
	}
	stop := time.AfterFunc(s.client.Timeout, func() { j.vm.Interrupt("timeout") })
	defer stop.Stop()
	j.vm.SetPromiseRejectionTracker(func(pr *goja.Promise, op goja.PromiseRejectionOperation) {
		if op == goja.PromiseRejectionReject {
			j.rejects = append(j.rejects, pr)
			j.open[pr] = j.lastMiss
		} else {
			delete(j.open, pr)
		}
	})
	j.install()
	if _, err := j.vm.RunProgram(domProg); err != nil {
		panic(fmt.Sprintf("goat/dom.js: %v", err)) // goat's own bug; reported as a crash
	}

	var scripts []*html.Node
	dom.Walk(p.Doc, func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "script" {
			scripts = append(scripts, n)
		}
	})
	for _, n := range scripts {
		if !j.dead && !j.started[n] {
			j.started[n] = true
			j.runScript(n)
		}
	}
	j.state = "interactive"
	j.fire(p.Doc, "DOMContentLoaded", true)
	j.loop(true)
	j.state = "complete"
	j.callHook("fireWindow", j.vm.ToValue("load"))
	j.loop(false)
	for _, pr := range j.rejects {
		if miss, ok := j.open[pr]; ok {
			j.lastMiss = miss
			j.addValue(pr.Result(), "Uncaught (in promise) ")
		}
	}
	return j
}

// --- scripts and loading ---

func (j *jsPage) runScript(n *html.Node) {
	if _, ok := dom.LookupAttr(n, "nomodule"); ok {
		return // a modern browser skips these
	}
	switch strings.ToLower(strings.TrimSpace(dom.Attr(n, "type"))) {
	case "", "text/javascript", "application/javascript", "text/ecmascript", "application/ecmascript":
	case "module":
		j.Errors = append(j.Errors, JSError{Msg: "module script not run", Where: dom.Attr(n, "src"), Missing: "<script type=module>"})
		return
	default:
		return // data blocks such as application/json
	}
	src, external := dom.LookupAttr(n, "src")
	if !external {
		j.inline++
		j.exec(n, fmt.Sprintf("%s#inline-%d", j.p.URL, j.inline), rawText(n))
		return
	}
	u, err := j.p.URL.Parse(src)
	if err != nil {
		j.Errors = append(j.Errors, JSError{Msg: fmt.Sprintf("bad script src %q", src)})
		return
	}
	code, err := j.s.fetchText(u.String())
	if err != nil {
		j.Errors = append(j.Errors, JSError{Msg: fmt.Sprintf("failed to load script %s: %v", u, err)})
		j.fire(n, "error", false)
		return
	}
	j.exec(n, u.String(), code)
	j.fire(n, "load", false)
}

func (j *jsPage) exec(n *html.Node, name, code string) {
	if j.dead {
		return
	}
	prog, err := goja.Compile(name, code, false)
	if err != nil {
		j.Errors = append(j.Errors, JSError{Msg: "SyntaxError: " + firstLine(err.Error())})
		return
	}
	prev := j.current
	j.current, j.lastMiss = n, ""
	_, err = j.vm.RunProgram(prog)
	j.current = prev
	j.check(err)
}

// inserted runs what a browser does when nodes join the document: start
// loading new scripts and stylesheets.
func (j *jsPage) inserted(root *html.Node) {
	dom.Walk(root, func(n *html.Node) {
		if n.Type != html.ElementNode || j.started[n] {
			return
		}
		switch n.Data {
		case "script":
			if _, ok := dom.LookupAttr(n, "src"); ok || rawText(n) != "" {
				j.started[n] = true
				j.pending++
				j.schedule(0, 0, func() { j.pending--; j.runScript(n) })
			}
		case "link":
			rel, href := strings.ToLower(dom.Attr(n, "rel")), dom.Attr(n, "href")
			if href != "" && (strings.Contains(rel, "stylesheet") || strings.Contains(rel, "preload")) {
				j.started[n] = true
				j.pending++
				j.schedule(0, 0, func() {
					j.pending--
					u, err := j.p.URL.Parse(href)
					if err == nil && !j.s.fetch(u.String()).broken() {
						j.fire(n, "load", false)
					} else {
						j.fire(n, "error", false)
					}
				})
			}
		}
	})
}

func (s *Session) fetchText(u string) (string, error) {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "goat/"+version.Version)
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes))
	return string(b), err
}

// --- event loop ---

func (j *jsPage) schedule(delay, every float64, fn func()) int {
	if math.IsNaN(delay) || delay < 0 {
		delay = 0
	}
	j.seq++
	t := &jsTask{at: j.now + delay, seq: j.seq, id: j.seq, every: every, run: fn}
	j.tasks = append(j.tasks, t)
	j.byID[t.id] = t
	return t.id
}

// loop runs due tasks in time order. With untilLoaded it stops once no
// script or stylesheet is still loading.
func (j *jsPage) loop(untilLoaded bool) {
	for n := 0; len(j.tasks) > 0 && !j.dead && n < jsMaxTasks; n++ {
		if untilLoaded && j.pending == 0 {
			return
		}
		i := 0
		for k, t := range j.tasks {
			if t.at < j.tasks[i].at || t.at == j.tasks[i].at && t.seq < j.tasks[i].seq {
				i = k
			}
		}
		t := j.tasks[i]
		if t.at > jsBudget {
			return
		}
		j.tasks = slices.Delete(j.tasks, i, i+1)
		if t.canceled {
			continue
		}
		j.now = max(j.now, t.at)
		if t.every > 0 {
			j.seq++
			t.at, t.seq = j.now+t.every, j.seq
			j.tasks = append(j.tasks, t)
		} else {
			delete(j.byID, t.id)
		}
		t.run()
	}
}

func (j *jsPage) timer(c goja.FunctionCall, repeat bool) goja.Value {
	fn, ok := goja.AssertFunction(c.Argument(0))
	if !ok {
		return j.vm.ToValue(0) // string bodies are not supported
	}
	delay := c.Argument(1).ToFloat()
	var args []goja.Value
	if len(c.Arguments) > 2 {
		args = c.Arguments[2:]
	}
	every := 0.0
	if repeat {
		every = max(delay, 1)
	}
	return j.vm.ToValue(j.schedule(delay, every, func() { j.call(fn, args...) }))
}

func (j *jsPage) cancel(c goja.FunctionCall) goja.Value {
	if t, ok := j.byID[int(c.Argument(0).ToInteger())]; ok {
		t.canceled = true
		delete(j.byID, t.id)
	}
	return goja.Undefined()
}

func (j *jsPage) call(fn goja.Callable, args ...goja.Value) {
	if !j.dead {
		j.lastMiss = ""
		_, err := fn(goja.Undefined(), args...)
		j.check(err)
	}
}

func (j *jsPage) callHook(name string, args ...goja.Value) {
	fn, ok := goja.AssertFunction(j.bridge.Get(name))
	if ok {
		j.call(fn, args...)
	}
}

func (j *jsPage) fire(n *html.Node, event string, bubbles bool) {
	j.callHook("fire", j.vm.ToValue(j.id(n)), j.vm.ToValue(event), j.vm.ToValue(bubbles))
}

// --- errors ---

func (j *jsPage) check(err error) {
	var intr *goja.InterruptedError
	var ex *goja.Exception
	switch {
	case err == nil:
	case errors.As(err, &intr):
		j.dead = true
		j.Errors = append(j.Errors, JSError{Msg: fmt.Sprintf("page JS stopped: still running after %s", j.s.client.Timeout)})
	case errors.As(err, &ex):
		j.addValue(ex.Value(), "")
	default:
		j.Errors = append(j.Errors, JSError{Msg: err.Error()})
	}
}

var stackAt = regexp.MustCompile(`at (?:\S+ \()?([^()\s]+:\d+:\d+)`)

// addValue records a thrown JS value, using its stack for the location.
func (j *jsPage) addValue(v goja.Value, prefix string) {
	e := JSError{Msg: prefix + v.String()}
	if o, ok := v.(*goja.Object); ok {
		for _, line := range strings.Split(o.Get("stack").String(), "\n") {
			if m := stackAt.FindStringSubmatch(line); m != nil && !strings.HasPrefix(m[1], "goat/dom.js") {
				e.Where = m[1]
				break
			}
		}
	}
	e.Missing = j.classify(e.Msg)
	j.Errors = append(j.Errors, e)
}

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

func (j *jsPage) classify(msg string) string {
	if m := unsupported.FindStringSubmatch(msg); m != nil {
		return m[1]
	}
	if m := noMember.FindStringSubmatch(msg); m != nil {
		if typ, ok := j.missing[m[1]]; ok {
			return typ + "." + m[1]
		}
	}
	if m := notDefined.FindStringSubmatch(msg); m != nil && slices.Contains(browserGlobals, m[1]) {
		return m[1]
	}
	// goja doesn't name the missing method, so blame the latest property
	// the script read that goat doesn't define.
	if j.lastMiss != "" && usedMissing.MatchString(msg) {
		return j.lastMiss
	}
	return ""
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// --- the native bridge used by dom.js ---

func (j *jsPage) id(n *html.Node) int {
	if n == nil {
		return 0
	}
	if i, ok := j.ids[n]; ok {
		return i
	}
	j.nodes = append(j.nodes, n)
	j.ids[n] = len(j.nodes) - 1
	return len(j.nodes) - 1
}

func (j *jsPage) node(id int) *html.Node {
	if id <= 0 || id >= len(j.nodes) {
		panic(j.vm.NewTypeError("goat: no node %d", id))
	}
	return j.nodes[id]
}

func (j *jsPage) array(ns []*html.Node) goja.Value {
	ids := make([]any, len(ns))
	for i, n := range ns {
		ids[i] = j.id(n)
	}
	return j.vm.NewArray(ids...)
}

func (j *jsPage) connected(n *html.Node) bool {
	for ; n != nil; n = n.Parent {
		if n == j.p.Doc {
			return true
		}
	}
	return false
}

func (j *jsPage) selector(s string) dom.Selector {
	sel, err := dom.ParseSelector(s)
	if err != nil {
		panic(j.vm.NewTypeError("goat: unsupported selector %q", s))
	}
	return sel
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
	dom.Walk(n, func(c *html.Node) {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
	})
	return b.String()
}

func (j *jsPage) kids(n *html.Node) []*html.Node {
	var out []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out = append(out, c)
	}
	return out
}

func (j *jsPage) insert(parent, child, ref *html.Node) {
	if ref != nil && ref.Parent != parent {
		panic(j.vm.NewTypeError("NotFoundError: the reference node is not a child of this node"))
	}
	for p := parent; p != nil; p = p.Parent {
		if p == child {
			panic(j.vm.NewTypeError("HierarchyRequestError: the new child is an ancestor of the parent"))
		}
	}
	if child == ref {
		return
	}
	moved := []*html.Node{child}
	if j.frags[child] {
		moved = j.kids(child)
	}
	for _, c := range moved {
		if c.Parent != nil {
			c.Parent.RemoveChild(c)
		}
		parent.InsertBefore(c, ref)
	}
	if j.connected(parent) {
		for _, c := range moved {
			j.inserted(c)
		}
	}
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

func (j *jsPage) install() {
	vm := j.vm
	N := vm.NewObject()
	j.bridge = N
	set := func(name string, fn any) { N.Set(name, fn) }

	set("doc", func() int { return j.id(j.p.Doc) })
	set("type", func(id int) int {
		n := j.node(id)
		switch {
		case j.frags[n]:
			return 11
		case n.Type == html.ElementNode:
			return 1
		case n.Type == html.TextNode:
			return 3
		case n.Type == html.CommentNode:
			return 8
		case n.Type == html.DocumentNode:
			return 9
		case n.Type == html.DoctypeNode:
			return 10
		}
		return 0
	})
	set("name", func(id int) string {
		n := j.node(id)
		switch n.Type {
		case html.ElementNode:
			if n.Namespace != "" {
				return n.Data
			}
			return strings.ToUpper(n.Data)
		case html.TextNode:
			return "#text"
		case html.CommentNode:
			return "#comment"
		case html.DocumentNode:
			if j.frags[n] {
				return "#document-fragment"
			}
			return "#document"
		}
		return n.Data
	})
	set("ns", func(id int) string { return j.node(id).Namespace })
	set("parent", func(id int) int { return j.id(j.node(id).Parent) })
	set("first", func(id int) int { return j.id(j.node(id).FirstChild) })
	set("last", func(id int) int { return j.id(j.node(id).LastChild) })
	set("next", func(id int) int { return j.id(j.node(id).NextSibling) })
	set("prev", func(id int) int { return j.id(j.node(id).PrevSibling) })
	set("kids", func(id int) goja.Value { return j.array(j.kids(j.node(id))) })
	set("connected", func(id int) bool { return j.connected(j.node(id)) })

	set("attr", func(id int, name string) any {
		n := j.node(id)
		if v, ok := dom.LookupAttr(n, attrKey(n, name)); ok {
			return v
		}
		return nil
	})
	set("setAttr", func(id int, name, val string) { n := j.node(id); dom.SetAttr(n, attrKey(n, name), val) })
	set("rmAttr", func(id int, name string) { n := j.node(id); dom.RemoveAttr(n, attrKey(n, name)) })
	set("attrs", func(id int) goja.Value {
		var names []any
		for _, a := range j.node(id).Attr {
			names = append(names, a.Key)
		}
		return vm.NewArray(names...)
	})

	set("text", func(id int) string { return rawText(j.node(id)) })
	set("setText", func(id int, s string) {
		n := j.node(id)
		if n.Type == html.TextNode || n.Type == html.CommentNode {
			n.Data = s
			return
		}
		for _, c := range j.kids(n) {
			n.RemoveChild(c)
		}
		if s != "" {
			n.AppendChild(&html.Node{Type: html.TextNode, Data: s})
		}
	})

	set("insert", func(pid, cid, rid int) {
		var ref *html.Node
		if rid != 0 {
			ref = j.node(rid)
		}
		j.insert(j.node(pid), j.node(cid), ref)
	})
	set("remove", func(pid, cid int) {
		p, c := j.node(pid), j.node(cid)
		if c.Parent != p {
			panic(vm.NewTypeError("NotFoundError: the node to be removed is not a child of this node"))
		}
		p.RemoveChild(c)
	})
	set("create", func(tag, ns string) int {
		return j.id(&html.Node{Type: html.ElementNode, Data: tag, DataAtom: atom.Lookup([]byte(tag)), Namespace: ns})
	})
	set("createText", func(s string, kind int) int {
		t := html.TextNode
		if kind == 8 {
			t = html.CommentNode
		}
		return j.id(&html.Node{Type: t, Data: s})
	})
	set("createFrag", func() int {
		f := &html.Node{Type: html.DocumentNode}
		j.frags[f] = true
		return j.id(f)
	})
	set("clone", func(id int, deep bool) int {
		n := j.node(id)
		c := clone(n, deep)
		if j.frags[n] {
			j.frags[c] = true
		}
		return j.id(c)
	})

	set("qsa", func(id int, s string) goja.Value {
		root := j.node(id)
		m := j.selector(s).All(root)
		return j.array(slices.DeleteFunc(m, func(n *html.Node) bool { return n == root }))
	})
	set("matches", func(id int, s string) bool { return j.selector(s).Match(j.node(id)) })
	set("byId", func(want string) int {
		var found *html.Node
		dom.Walk(j.p.Doc, func(n *html.Node) {
			if found == nil && n.Type == html.ElementNode && dom.Attr(n, "id") == want {
				found = n
			}
		})
		return j.id(found)
	})

	set("html", func(id int) string { return render(j.kids(j.node(id))...) })
	set("outer", func(id int) string { return render(j.node(id)) })
	set("setHTML", func(id int, s string) {
		n := j.node(id)
		ctx := n
		if n.Type != html.ElementNode {
			ctx = &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
		}
		parsed, err := html.ParseFragment(strings.NewReader(s), ctx)
		if err != nil {
			panic(vm.NewTypeError("goat: could not parse HTML: %v", err))
		}
		for _, c := range j.kids(n) {
			n.RemoveChild(c)
		}
		for _, c := range parsed {
			dom.Walk(c, func(k *html.Node) {
				if k.Type == html.ElementNode && k.Data == "script" {
					j.started[k] = true // scripts added through innerHTML never run
				}
			})
			n.AppendChild(c)
			if j.connected(n) {
				j.inserted(c)
			}
		}
	})

	set("resolve", func(ref string) string {
		if u, err := j.p.URL.Parse(ref); err == nil {
			return u.String()
		}
		return ref
	})
	set("url", func() map[string]any { return urlParts(j.p.URL) })
	set("parseURL", func(input, base string) map[string]any {
		u, err := url.Parse(input)
		if base != "" {
			var b *url.URL
			if b, err = url.Parse(base); err == nil && b.Scheme != "" {
				u, err = b.Parse(input)
			} else if err == nil {
				err = errors.New("base is not absolute")
			}
		}
		if err != nil || u.Scheme == "" {
			panic(vm.NewTypeError("Failed to construct 'URL': Invalid URL %q", input))
		}
		return urlParts(u)
	})
	set("setURL", func(href, part, val string) map[string]any {
		u, _ := url.Parse(href)
		switch part {
		case "href":
			if nu, err := url.Parse(val); err == nil && nu.Scheme != "" {
				u = nu
			}
		case "protocol":
			u.Scheme = strings.TrimSuffix(val, ":")
		case "host":
			u.Host = val
		case "hostname":
			if p := u.Port(); p != "" {
				val += ":" + p
			}
			u.Host = val
		case "port":
			u.Host = u.Hostname()
			if val != "" {
				u.Host += ":" + val
			}
		case "pathname":
			u.Path, u.RawPath = "", ""
			if p, err := url.Parse("/" + strings.TrimPrefix(val, "/")); err == nil {
				u.Path, u.RawPath = p.Path, p.RawPath
			}
		case "search":
			u.RawQuery = strings.TrimPrefix(val, "?")
		case "hash":
			u.Fragment = strings.TrimPrefix(val, "#")
		case "username", "password":
			name, pass := u.User.Username(), ""
			if p, ok := u.User.Password(); ok {
				pass = p
			}
			if part == "username" {
				name = val
			} else {
				pass = val
			}
			u.User = url.UserPassword(name, pass)
		}
		return urlParts(u)
	})
	set("now", func() float64 { return j.now })
	set("readyState", func() string { return j.state })
	set("currentScript", func() int { return j.id(j.current) })
	set("missing", func(typ, key string) {
		if _, ok := j.missing[key]; !ok {
			j.missing[key] = typ
		}
		j.lastMiss = typ + "." + key
	})
	set("reportError", func(v goja.Value) { j.addValue(v, "") })
	vm.Set("__goat", N)

	vm.Set("setTimeout", func(c goja.FunctionCall) goja.Value { return j.timer(c, false) })
	vm.Set("setInterval", func(c goja.FunctionCall) goja.Value { return j.timer(c, true) })
	vm.Set("clearTimeout", j.cancel)
	vm.Set("clearInterval", j.cancel)
	vm.Set("requestAnimationFrame", func(c goja.FunctionCall) goja.Value {
		fn, ok := goja.AssertFunction(c.Argument(0))
		if !ok {
			return vm.ToValue(0)
		}
		return vm.ToValue(j.schedule(16, 0, func() { j.call(fn, vm.ToValue(j.now)) }))
	})
	vm.Set("cancelAnimationFrame", j.cancel)

	console := vm.NewObject()
	quiet := func(goja.FunctionCall) goja.Value { return goja.Undefined() }
	for _, name := range []string{"log", "info", "debug", "warn", "trace", "table", "dir", "group", "groupEnd", "groupCollapsed", "time", "timeEnd", "count", "assert"} {
		console.Set(name, quiet)
	}
	console.Set("error", func(c goja.FunctionCall) goja.Value {
		parts := make([]string, len(c.Arguments))
		for i, a := range c.Arguments {
			parts[i] = a.String()
		}
		j.Errors = append(j.Errors, JSError{Msg: "console.error: " + strings.Join(parts, " ")})
		return goja.Undefined()
	})
	vm.Set("console", console)
}
