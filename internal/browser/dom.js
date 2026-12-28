// goat's DOM for page JS. Nodes live in Go (the same HTML tree goat's own
// checks read); these classes are thin views over them, addressed by id
// through the native bridge N.
(function (g, N) {
  'use strict';
  const ID = Symbol('goat.node');
  const cache = new Map();
  const listeners = new WeakMap();
  const tagClass = {};

  function W(id) {
    if (!id) return null;
    let o = cache.get(id);
    if (o) return o;
    const t = N.type(id);
    let C = Node;
    if (t === 1) C = N.ns(id) === 'svg' ? SVGElement : tagClass[N.name(id).toLowerCase()] || HTMLElement;
    else if (t === 3) C = Text;
    else if (t === 8) C = Comment;
    else if (t === 9) C = Document;
    else if (t === 10) C = DocumentType;
    else if (t === 11) C = DocumentFragment;
    o = Object.create(C.prototype);
    Object.defineProperty(o, ID, { value: id });
    cache.set(id, o);
    return o;
  }
  function idOf(o) {
    if (o == null) return 0;
    const id = o[ID];
    if (!id) throw new TypeError('parameter is not of type Node');
    return id;
  }
  const list = (ids) => ids.map(W);
  const nodes = (args) => args.map((a) => (a !== null && typeof a === 'object' && a[ID] ? a : document.createTextNode(String(a))));
  const mixin = (C, m) => Object.defineProperties(C.prototype, Object.getOwnPropertyDescriptors(m));
  const capt = (o) => (typeof o === 'boolean' ? o : !!(o && o.capture));

  // --- events ---

  class EventTarget {
    addEventListener(type, fn, opts) {
      if (!fn) return;
      let m = listeners.get(this);
      if (!m) listeners.set(this, (m = new Map()));
      let l = m.get(type);
      if (!l) m.set(type, (l = []));
      const capture = capt(opts);
      if (!l.some((x) => x.fn === fn && x.capture === capture)) l.push({ fn, capture, once: !!(opts && opts.once) });
    }
    removeEventListener(type, fn, opts) {
      const l = listeners.get(this)?.get(type);
      const i = l ? l.findIndex((x) => x.fn === fn && x.capture === capt(opts)) : -1;
      if (i >= 0) l.splice(i, 1);
    }
    dispatchEvent(ev) {
      ev.target = this;
      const path = [];
      for (let n = this.parentNode; n; n = n.parentNode) path.push(n);
      if ((path.length ? path[path.length - 1] : this) === document) path.push(g);
      ev.eventPhase = 1;
      for (let i = path.length - 1; i >= 0 && !ev._stop; i--) invoke(path[i], ev, true);
      ev.eventPhase = 2;
      if (!ev._stop) invoke(this, ev, true);
      if (!ev._stop) invoke(this, ev, false);
      ev.eventPhase = 3;
      for (let i = 0; ev.bubbles && i < path.length && !ev._stop; i++) invoke(path[i], ev, false);
      ev.eventPhase = 0;
      ev.currentTarget = null;
      return !ev.defaultPrevented;
    }
  }
  function invoke(t, ev, capture) {
    ev.currentTarget = t;
    const l = listeners.get(t)?.get(ev.type);
    for (const x of l ? l.slice() : []) {
      if (x.capture !== capture) continue;
      if (x.once) EventTarget.prototype.removeEventListener.call(t, ev.type, x.fn, x.capture);
      try {
        typeof x.fn === 'function' ? x.fn.call(t, ev) : x.fn.handleEvent(ev);
      } catch (e) {
        N.reportError(e);
      }
      if (ev._stopNow) return;
    }
    const h = capture ? null : t['on' + ev.type];
    if (typeof h === 'function') {
      try {
        if (h.call(t, ev) === false) ev.preventDefault();
      } catch (e) {
        N.reportError(e);
      }
    }
  }

  class Event {
    constructor(type, init) {
      init = init || {};
      this.type = String(type);
      this.bubbles = !!init.bubbles;
      this.cancelable = !!init.cancelable;
      this.composed = !!init.composed;
      this.defaultPrevented = false;
      this.isTrusted = false;
      this.target = this.currentTarget = null;
      this.eventPhase = 0;
      this.timeStamp = N.now();
      this._stop = this._stopNow = false;
    }
    get srcElement() { return this.target; }
    preventDefault() { if (this.cancelable) this.defaultPrevented = true; }
    stopPropagation() { this._stop = true; }
    stopImmediatePropagation() { this._stop = this._stopNow = true; }
  }
  class CustomEvent extends Event {
    constructor(type, init) {
      super(type, init);
      this.detail = init && init.detail !== undefined ? init.detail : null;
    }
  }
  class UIEvent extends Event {}
  class MouseEvent extends UIEvent {}
  class KeyboardEvent extends UIEvent {}

  // --- nodes ---

  class Node extends EventTarget {
    get nodeType() { return N.type(this[ID]); }
    get nodeName() { return N.name(this[ID]); }
    get parentNode() { return W(N.parent(this[ID])); }
    get parentElement() { const p = this.parentNode; return p && p.nodeType === 1 ? p : null; }
    get childNodes() { return list(N.kids(this[ID])); }
    get firstChild() { return W(N.first(this[ID])); }
    get lastChild() { return W(N.last(this[ID])); }
    get nextSibling() { return W(N.next(this[ID])); }
    get previousSibling() { return W(N.prev(this[ID])); }
    get ownerDocument() { return this === document ? null : document; }
    get isConnected() { return N.connected(this[ID]); }
    get textContent() { const t = this.nodeType; return t === 9 || t === 10 ? null : N.text(this[ID]); }
    set textContent(v) { if (this.nodeType !== 9) N.setText(this[ID], v == null ? '' : String(v)); }
    get nodeValue() { const t = this.nodeType; return t === 3 || t === 8 ? N.text(this[ID]) : null; }
    set nodeValue(v) { const t = this.nodeType; if (t === 3 || t === 8) N.setText(this[ID], String(v)); }
    hasChildNodes() { return N.first(this[ID]) !== 0; }
    appendChild(c) { N.insert(this[ID], idOf(c), 0); return c; }
    insertBefore(c, ref) { N.insert(this[ID], idOf(c), idOf(ref)); return c; }
    removeChild(c) { N.remove(this[ID], idOf(c)); return c; }
    replaceChild(c, old) { N.insert(this[ID], idOf(c), idOf(old)); N.remove(this[ID], idOf(old)); return old; }
    contains(o) { for (let n = o; n; n = n.parentNode) if (n === this) return true; return false; }
    cloneNode(deep) { return W(N.clone(this[ID], !!deep)); }
    getRootNode() { let n = this; while (n.parentNode) n = n.parentNode; return n; }
    isSameNode(o) { return o === this; }
  }
  Object.assign(Node, { ELEMENT_NODE: 1, TEXT_NODE: 3, COMMENT_NODE: 8, DOCUMENT_NODE: 9, DOCUMENT_TYPE_NODE: 10, DOCUMENT_FRAGMENT_NODE: 11 });

  const childNode = {
    remove() { const p = this.parentNode; if (p) p.removeChild(this); },
    before(...a) { const p = this.parentNode; if (p) for (const n of nodes(a)) p.insertBefore(n, this); },
    after(...a) { const p = this.parentNode; const ref = this.nextSibling; if (p) for (const n of nodes(a)) p.insertBefore(n, ref); },
    replaceWith(...a) {
      const p = this.parentNode;
      if (!p) return;
      const ref = this.nextSibling;
      p.removeChild(this);
      for (const n of nodes(a)) p.insertBefore(n, ref);
    },
  };
  const parentNode = {
    get children() { return list(N.kids(this[ID]).filter((i) => N.type(i) === 1)); },
    get firstElementChild() { return this.children[0] || null; },
    get lastElementChild() { const c = this.children; return c[c.length - 1] || null; },
    get childElementCount() { return this.children.length; },
    append(...a) { for (const n of nodes(a)) this.appendChild(n); },
    prepend(...a) { const f = this.firstChild; for (const n of nodes(a)) this.insertBefore(n, f); },
    querySelector(s) { const r = N.qsa(this[ID], String(s)); return r.length ? W(r[0]) : null; },
    querySelectorAll(s) { return list(N.qsa(this[ID], String(s))); },
    getElementsByTagName(t) { return this.querySelectorAll(t); },
    getElementsByClassName(c) {
      const s = String(c).split(/\s+/).filter(Boolean).map((x) => '.' + x).join('');
      return s ? this.querySelectorAll(s) : [];
    },
  };

  class CharacterData extends Node {
    get data() { return N.text(this[ID]); }
    set data(v) { N.setText(this[ID], String(v)); }
    get length() { return this.data.length; }
  }
  mixin(CharacterData, childNode);
  class Text extends CharacterData {
    get wholeText() { return this.data; }
  }
  class Comment extends CharacterData {}
  class DocumentType extends Node {
    get name() { return N.name(this[ID]); }
  }
  class DocumentFragment extends Node {}
  mixin(DocumentFragment, parentNode);

  class DOMTokenList {
    constructor(el, attr) { this._el = el; this._attr = attr; }
    _get() { return (this._el.getAttribute(this._attr) || '').split(/\s+/).filter(Boolean); }
    _set(l) { this._el.setAttribute(this._attr, l.join(' ')); }
    get length() { return this._get().length; }
    get value() { return this._get().join(' '); }
    item(i) { const l = this._get(); return i < l.length ? l[i] : null; }
    contains(t) { return this._get().includes(t); }
    add(...t) { const l = this._get(); for (const x of t) if (!l.includes(x)) l.push(x); this._set(l); }
    remove(...t) { this._set(this._get().filter((x) => !t.includes(x))); }
    toggle(t, force) {
      const want = force === undefined ? !this.contains(t) : !!force;
      want ? this.add(t) : this.remove(t);
      return want;
    }
    replace(a, b) {
      const l = this._get();
      const i = l.indexOf(a);
      if (i < 0) return false;
      l[i] = b;
      this._set(l);
      return true;
    }
    forEach(f, self) { this._get().forEach((x, i) => f.call(self, x, i, this)); }
    [Symbol.iterator]() { return this._get()[Symbol.iterator](); }
    toString() { return this.value; }
  }

  class Element extends Node {
    get tagName() { return N.name(this[ID]); }
    get localName() { return N.name(this[ID]).toLowerCase(); }
    get id() { return this.getAttribute('id') || ''; }
    set id(v) { this.setAttribute('id', v); }
    get className() { return this.getAttribute('class') || ''; }
    set className(v) { this.setAttribute('class', v); }
    get classList() { return new DOMTokenList(this, 'class'); }
    get dataset() {
      const el = this;
      const attr = (k) => 'data-' + String(k).replace(/[A-Z]/g, (c) => '-' + c.toLowerCase());
      const prop = (a) => a.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase());
      return new Proxy({}, {
        get: (t, k) => (typeof k === 'string' ? el.getAttribute(attr(k)) ?? undefined : undefined),
        set: (t, k, v) => { el.setAttribute(attr(k), v); return true; },
        deleteProperty: (t, k) => { el.removeAttribute(attr(k)); return true; },
        has: (t, k) => el.hasAttribute(attr(k)),
        ownKeys: () => el.getAttributeNames().filter((a) => a.startsWith('data-')).map(prop),
        getOwnPropertyDescriptor: (t, k) => (el.hasAttribute(attr(k)) ? { value: el.getAttribute(attr(k)), enumerable: true, configurable: true, writable: true } : undefined),
      });
    }
    getAttribute(n) { return N.attr(this[ID], String(n)); }
    setAttribute(n, v) { N.setAttr(this[ID], String(n), String(v)); }
    removeAttribute(n) { N.rmAttr(this[ID], String(n)); }
    hasAttribute(n) { return N.attr(this[ID], String(n)) !== null; }
    toggleAttribute(n, force) {
      const want = force === undefined ? !this.hasAttribute(n) : !!force;
      want ? this.setAttribute(n, '') : this.removeAttribute(n);
      return want;
    }
    getAttributeNames() { return N.attrs(this[ID]); }
    get attributes() { return N.attrs(this[ID]).map((name) => ({ name, value: this.getAttribute(name) })); }
    matches(s) { return N.matches(this[ID], String(s)); }
    closest(s) { for (let n = this; n && n.nodeType === 1; n = n.parentNode) if (n.matches(s)) return n; return null; }
    get innerHTML() { return N.html(this[ID]); }
    set innerHTML(v) { N.setHTML(this[ID], String(v)); }
    get outerHTML() { return N.outer(this[ID]); }
  }
  mixin(Element, childNode);
  mixin(Element, parentNode);

  class HTMLElement extends Element {
    click() { this.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true })); }
  }
  class SVGElement extends Element {}

  // Properties that mirror attributes.
  const reflect = (name, get, set) => Object.defineProperty(HTMLElement.prototype, name, { get, set, configurable: true });
  for (const a of ['src', 'href', 'action']) {
    reflect(a, function () { const v = this.getAttribute(a); return v === null ? '' : N.resolve(v); }, function (v) { this.setAttribute(a, v); });
  }
  for (const a of ['rel', 'type', 'name', 'value', 'as', 'media', 'charset', 'integrity', 'nonce', 'title', 'lang', 'dir',
    'alt', 'placeholder', 'content', 'target', 'download', 'role', 'method', 'enctype', 'autocomplete', 'htmlFor']) {
    const attr = a === 'htmlFor' ? 'for' : a;
    reflect(a, function () { return this.getAttribute(attr) || ''; }, function (v) { this.setAttribute(attr, v); });
  }
  for (const [p, attr] of [['crossOrigin', 'crossorigin'], ['referrerPolicy', 'referrerpolicy']]) {
    reflect(p, function () { return this.getAttribute(attr); }, function (v) { v === null ? this.removeAttribute(attr) : this.setAttribute(attr, v); });
  }
  for (const [p, attr] of [['async', 'async'], ['defer', 'defer'], ['noModule', 'nomodule'], ['hidden', 'hidden'],
    ['disabled', 'disabled'], ['checked', 'checked'], ['selected', 'selected'], ['required', 'required'],
    ['multiple', 'multiple'], ['readOnly', 'readonly'], ['autofocus', 'autofocus']]) {
    reflect(p, function () { return this.hasAttribute(attr); }, function (v) { this.toggleAttribute(attr, !!v); });
  }

  const tags = {
    a: 'HTMLAnchorElement', body: 'HTMLBodyElement', button: 'HTMLButtonElement', canvas: 'HTMLCanvasElement',
    div: 'HTMLDivElement', form: 'HTMLFormElement', head: 'HTMLHeadElement', html: 'HTMLHtmlElement',
    iframe: 'HTMLIFrameElement', img: 'HTMLImageElement', input: 'HTMLInputElement', label: 'HTMLLabelElement',
    li: 'HTMLLIElement', link: 'HTMLLinkElement', meta: 'HTMLMetaElement', p: 'HTMLParagraphElement',
    script: 'HTMLScriptElement', select: 'HTMLSelectElement', span: 'HTMLSpanElement', style: 'HTMLStyleElement',
    template: 'HTMLTemplateElement', textarea: 'HTMLTextAreaElement', title: 'HTMLTitleElement',
    ul: 'HTMLUListElement', video: 'HTMLVideoElement',
  };
  for (const [tag, name] of Object.entries(tags)) {
    const C = { [name]: class extends HTMLElement {} }[name];
    tagClass[tag] = g[name] = C;
  }

  class Document extends Node {
    get documentElement() { return this.children[0] || null; }
    get head() { return this.querySelector('head'); }
    get body() { return this.querySelector('body'); }
    get title() { const t = this.querySelector('title'); return t ? t.textContent.trim() : ''; }
    set title(v) {
      let t = this.querySelector('title');
      if (!t) this.head.appendChild((t = this.createElement('title')));
      t.textContent = v;
    }
    createElement(t) { return W(N.create(String(t).toLowerCase(), '')); }
    createElementNS(ns, t) { return W(N.create(String(t), ns === 'http://www.w3.org/2000/svg' ? 'svg' : '')); }
    createTextNode(s) { return W(N.createText(String(s), 3)); }
    createComment(s) { return W(N.createText(String(s), 8)); }
    createDocumentFragment() { return W(N.createFrag()); }
    getElementById(i) { return W(N.byId(String(i))); }
    get currentScript() { return W(N.currentScript()); }
    get readyState() { return N.readyState(); }
    get defaultView() { return g; }
    get location() { return g.location; }
    get URL() { return g.location.href; }
    get referrer() { return ''; }
    get hidden() { return false; }
    get visibilityState() { return 'visible'; }
    get compatMode() { return 'CSS1Compat'; }
    get characterSet() { return 'UTF-8'; }
    get activeElement() { return this.body; }
  }
  mixin(Document, parentNode);

  // Report reads of properties nothing in the chain defines, so an error
  // like "has no member 'x'" can be traced to a DOM API goat lacks.
  Object.setPrototypeOf(EventTarget.prototype, new Proxy(Object.prototype, {
    get(t, k, r) {
      if (typeof k === 'string' && !(k in t) && !k.startsWith('on')) N.missing(r && r.constructor ? r.constructor.name : '?', k);
      return Reflect.get(t, k, r);
    },
  }));

  // --- URLs, parsed by Go's net/url ---

  const enc = (s) => encodeURIComponent(s).replace(/%20/g, '+');
  const dec = (s) => decodeURIComponent(s.replace(/\+/g, ' '));
  class URLSearchParams {
    constructor(init, onChange) {
      this._l = [];
      this._onChange = onChange;
      if (typeof init === 'string') {
        for (const part of init.replace(/^\?/, '').split('&')) {
          if (!part) continue;
          const i = part.indexOf('=');
          this._l.push(i < 0 ? [dec(part), ''] : [dec(part.slice(0, i)), dec(part.slice(i + 1))]);
        }
      } else if (init && typeof init[Symbol.iterator] === 'function') {
        for (const [k, v] of init) this._l.push([String(k), String(v)]);
      } else if (init) {
        for (const k of Object.keys(init)) this._l.push([k, String(init[k])]);
      }
    }
    _changed() { if (this._onChange) this._onChange(this.toString()); }
    get size() { return this._l.length; }
    get(k) { const e = this._l.find((x) => x[0] === k); return e ? e[1] : null; }
    getAll(k) { return this._l.filter((x) => x[0] === k).map((x) => x[1]); }
    has(k) { return this._l.some((x) => x[0] === k); }
    append(k, v) { this._l.push([String(k), String(v)]); this._changed(); }
    set(k, v) {
      const i = this._l.findIndex((x) => x[0] === k);
      this._l = this._l.filter((x, j) => x[0] !== k || j === i);
      i < 0 ? this._l.push([String(k), String(v)]) : (this._l[i][1] = String(v));
      this._changed();
    }
    delete(k) { this._l = this._l.filter((x) => x[0] !== k); this._changed(); }
    sort() { this._l.sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0)); this._changed(); }
    forEach(f, self) { for (const [k, v] of this._l) f.call(self, v, k, this); }
    keys() { return this._l.map((x) => x[0])[Symbol.iterator](); }
    values() { return this._l.map((x) => x[1])[Symbol.iterator](); }
    entries() { return this._l.map((x) => [x[0], x[1]])[Symbol.iterator](); }
    [Symbol.iterator]() { return this.entries(); }
    toString() { return this._l.map(([k, v]) => enc(k) + '=' + enc(v)).join('&'); }
  }

  class URL {
    constructor(url, base) { this._set(N.parseURL(String(url), base === undefined ? '' : String(base))); }
    _set(p) {
      this._p = p;
      this._q = new URLSearchParams(p.search, (s) => { this.search = s; });
    }
    _with(k, v) { this._set(N.setURL(this._p.href, k, String(v))); }
    static canParse(url, base) { try { new URL(url, base); return true; } catch (e) { return false; } }
    get searchParams() { return this._q; }
    toString() { return this._p.href; }
    toJSON() { return this._p.href; }
  }
  for (const k of ['href', 'protocol', 'host', 'hostname', 'port', 'pathname', 'search', 'hash', 'username', 'password']) {
    Object.defineProperty(URL.prototype, k, { get() { return this._p[k]; }, set(v) { this._with(k, v); }, configurable: true });
  }
  Object.defineProperty(URL.prototype, 'origin', { get() { return this._p.origin; }, configurable: true });

  // --- window ---

  const document = W(N.doc());
  const loc = N.url();
  Object.assign(g, {
    window: g, self: g, top: g, parent: g, document,
    location: Object.freeze(Object.assign({ toString() { return loc.href; } }, loc)),
    navigator: { userAgent: 'Mozilla/5.0 (goat)', language: 'en-US', languages: ['en-US'], platform: 'Linux x86_64', onLine: true, cookieEnabled: false },
    performance: { now: () => N.now(), timeOrigin: Date.now() },
    queueMicrotask: (f) => { Promise.resolve().then(() => f()); },
    addEventListener: (t, f, o) => EventTarget.prototype.addEventListener.call(g, t, f, o),
    removeEventListener: (t, f, o) => EventTarget.prototype.removeEventListener.call(g, t, f, o),
    dispatchEvent: (e) => EventTarget.prototype.dispatchEvent.call(g, e),
    URL, URLSearchParams, EventTarget, Event, CustomEvent, UIEvent, MouseEvent, KeyboardEvent, DOMTokenList,
    Node, CharacterData, Text, Comment, DocumentType, DocumentFragment, Element, HTMLElement, SVGElement, Document,
  });

  // Hooks for Go.
  N.fire = (id, type, bubbles) => W(id).dispatchEvent(new Event(type, { bubbles }));
  N.fireWindow = (type) => g.dispatchEvent(new Event(type));
})(globalThis, __goat);
delete globalThis.__goat;
