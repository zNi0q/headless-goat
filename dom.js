// goat's DOM for page JS. Nodes live in Go (the same HTML tree goat's own
// checks read); these classes are thin views over them, addressed by id
// through the native bridge N.
(function (g, N) {
  'use strict';
  const ID = Symbol('goat.node');
  const cache = new Map();
  const listeners = new WeakMap();
  const tagClass = {};

})(globalThis, __goat);
delete globalThis.__goat;
