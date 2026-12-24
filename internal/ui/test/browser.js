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

  querySelectorAll(name) { return this.all(n => n.localName === name); }
  querySelector(name) { return this.querySelectorAll(name)[0] ?? null; }
  closest(name) { return this.localName === name ? this : this.parentNode?.closest?.(name) ?? null; }

  get isConnected() { return this === document.body || Boolean(this.parentNode?.isConnected); }
  focus() { document.activeElement = this; }
  scrollIntoView() {}

  // Nothing is laid out here.
  offsetWidth = 0;
  offsetHeight = 0;
  getBoundingClientRect() { return {left: 0, right: 0, top: 0, bottom: 0}; }

  // An open dialog takes the focus and gives it back once it closes.
  showModal() {
    this.open = true;
    this.before = document.activeElement;
    (this.all(n => n.attributes.autofocus !== undefined)[0] ?? this.all(n => n.localName === 'button')[0])?.focus();
  }

  close() {
    if (!this.open) return;
    this.open = false;
    if (this.before?.isConnected) this.before.focus();
    this.onclose?.();
  }

  // What a person does with it. A button of the kind submit sends its form.
  on(type, event = {}) { this['on' + type]?.({target: this, currentTarget: this, preventDefault() {}, ...event}); }

  click() {
    if (this.disabled) throw new Error('disabled: ' + this.textContent);
    this.focus();
    if (this.attributes.type === 'submit') this.closest('form').on('submit');
    else this.on('click');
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
  const url = new URL(address), listeners = {};
  const storage = () => {
    const kept = new Map();
    return {kept, getItem: k => kept.get(k) ?? null, setItem: (k, v) => kept.set(k, v)};
  };
  const listen = (type, f) => (listeners[type] ??= []).push(f);
  const root = new Element('div'), body = new Element('body');
  body.append(root);
  let {hash} = url;
  const fetched = globalThis.fetch;
  Object.assign(document, {
    body, documentElement: new Element('html'), title: '', visibilityState: 'visible', activeElement: null,
    getElementById: id => id === 'app' ? root : body.all(n => n.attributes.id === id)[0] ?? null,
    addEventListener() {}, querySelector: name => body.querySelector(name),
  });
  Object.assign(globalThis, {
    addEventListener: listen,
    requestAnimationFrame: f => setTimeout(f, 1),
    sessionStorage: storage(), localStorage: storage(), innerWidth: 1280, innerHeight: 820,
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
  return {root};
}
