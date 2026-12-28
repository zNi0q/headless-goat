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

})(globalThis, __goat);
delete globalThis.__goat;
