// As much of a browser as the pages need, so that their tests run in Node without one.

export class Node {
  static TEXT_NODE = 3;
  childNodes = [];
  parentNode = null;

  get firstChild() { return this.childNodes[0] ?? null; }
  get nextSibling() { return this.parentNode?.childNodes[this.parentNode.childNodes.indexOf(this) + 1] ?? null; }

  insertBefore(node, at) {
    node.remove();
    this.childNodes.splice(at ? this.childNodes.indexOf(at) : this.childNodes.length, 0, node);
    node.parentNode = this;
  }

  append(...nodes) { for (const node of nodes) this.insertBefore(node, null); }

  remove() {
    this.parentNode?.childNodes.splice(this.parentNode.childNodes.indexOf(this), 1);
    this.parentNode = null;
  }

  // All elements below this one that match, in the order of the page.
  all(matches) { return this.childNodes.flatMap(n => [...(n instanceof Element && matches(n) ? [n] : []), ...n.all(matches)]); }
}

class Text extends Node {
  nodeType = Node.TEXT_NODE;
  constructor(data) { super(); this.data = data; }
  get textContent() { return this.data; }
}

export class Element extends Node {
  nodeType = 1;
  attributes = {};
  styles = {};
  style = {setProperty: (name, value) => { if (value === '') delete this.styles[name]; else this.styles[name] = value; }};

  constructor(name, namespace = 'http://www.w3.org/1999/xhtml') {
    super();
    this.localName = name;
    this.namespaceURI = namespace;
  }

  get textContent() { return this.childNodes.map(n => n.textContent).join(''); }
  set textContent(text) { this.childNodes = [new Text(text)]; }

  getAttribute(name) { return this.attributes[name] ?? null; }
  setAttribute(name, value) { this.attributes[name] = String(value); }
  removeAttribute(name) { delete this.attributes[name]; }
  addEventListener() {}

  querySelector(name) { return this.all(n => n.localName === name)[0] ?? null; }

  showModal() { this.open = true; }
  close() {
    this.open = false;
    this.onclose?.();
  }

  click() {
    if (this.disabled) throw new Error('disabled: ' + this.textContent);
    this.onclick({target: this});
  }
}

const createElement = name => new Element(name);
const createElementNS = (namespace, name) => new Element(name, namespace);
const createTextNode = data => new Text(data);

// install puts the globals in place that dom.js uses.
export function install() {
  Object.assign(globalThis, {Node, document: {createElement, createElementNS, createTextNode}});
}

// open does so for all of the pages, at an address.
export function open(address, language) {
  install();
  const url = new URL(address), kept = new Map(), listeners = {};
  const listen = (type, f) => (listeners[type] ??= []).push(f);
  const root = new Element('div'), body = new Element('body');
  body.append(root);
  let {hash} = url;
  const fetched = globalThis.fetch;
  Object.assign(document, {
    body, documentElement: new Element('html'), title: '', visibilityState: 'visible', activeElement: null,
    getElementById: () => root, addEventListener() {}, querySelector: name => body.querySelector(name),
  });
  Object.assign(globalThis, {
    addEventListener: listen,
    requestAnimationFrame: f => setTimeout(f, 1),
    sessionStorage: {getItem: k => kept.get(k) ?? null, setItem: (k, v) => kept.set(k, v)},
    history: {replaceState: (state, title, to) => { hash = to; }},
    location: {
      get hash() { return hash; },
      set hash(to) {
        hash = '#' + to;
        for (const f of listeners.hashchange ?? []) f();
      },
    },
    fetch: (path, options) => fetched(new URL(path, url.origin), options),
  });
  Object.defineProperty(globalThis, 'navigator', {value: {languages: [language]}, configurable: true});
  return {root, kept};
}
