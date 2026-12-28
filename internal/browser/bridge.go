package browser

import (
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/dop251/goja"
	"github.com/zNi0q/headless-goat/internal/dom"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// The native bridge dom.js calls: nodes are addressed by small integer ids.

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
