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

})(globalThis, __goat);
delete globalThis.__goat;
