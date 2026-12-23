// Describes what the page should look like and changes only what differs from it, so focus, selected text
// and scroll positions stay where they are. Text always goes in as text.

const last = Symbol('props');

// h describes an element. Besides attributes, props takes: on… for events, style as an object, key to
// recognize an element that moves, and drawn, which is called with the element after each time it is drawn.
export function h(tag, props, ...children) {
  return {tag, props: props ?? {}, children: children.flat(Infinity).filter(c => c !== null && c !== undefined && c !== false && c !== '')};
}

export function draw(parent, children) {
  const keyed = new Map();
  for (const node of parent.childNodes) if (node[last]?.key !== undefined) keyed.set(node[last].key, node);
  let at = parent.firstChild;
  for (const child of children) {
    const node = fit(child, at, keyed) ?? create(child, parent);
    if (node === at) at = at.nextSibling;
    else parent.insertBefore(node, at);
    if (typeof child !== 'object') {
      if (node.data !== String(child)) node.data = String(child);
      continue;
    }
    change(node, child.props);
    draw(node, child.children);
    child.props.drawn?.(node);
  }
  while (at) {
    const next = at.nextSibling;
    // A dialog that goes away gives the focus back only when it is closed first.
    if (at.localName === 'dialog') {
      at.onclose = null;
      at.close();
    }
    at.remove();
    at = next;
  }
}

// The node that is there already, if it can become the wanted one.
function fit(child, at, keyed) {
  if (typeof child !== 'object') return at?.nodeType === Node.TEXT_NODE ? at : null;
  const {key} = child.props;
  const node = key === undefined ? at : keyed.get(key);
  return node?.localName === child.tag && node[last]?.key === key ? node : null;
}

function create(child, parent) {
  if (typeof child !== 'object') return document.createTextNode('');
  const svg = child.tag === 'svg' || parent.namespaceURI === 'http://www.w3.org/2000/svg';
  const node = svg ? document.createElementNS('http://www.w3.org/2000/svg', child.tag) : document.createElement(child.tag);
  node[last] = {};
  return node;
}

// What the person changes too is a property; an attribute would only set where it starts.
const properties = new Set(['value', 'checked', 'disabled']);

function change(node, props) {
  const before = node[last];
  for (const name of new Set([...Object.keys(before), ...Object.keys(props)])) {
    const [was, is] = [before[name], props[name]];
    if (name === 'key' || name === 'drawn') continue;
    if (name.startsWith('on')) node[name] = is ?? null;
    else if (properties.has(name)) {
      if (node[name] !== (is ?? '')) node[name] = is ?? '';
    } else if (name === 'style') {
      for (const p of new Set([...Object.keys(was ?? {}), ...Object.keys(is ?? {})])) {
        if (was?.[p] !== is?.[p]) node.style.setProperty(p, is?.[p] ?? '');
      }
    } else if (was !== is) {
      if (is === undefined || is === null || is === false) node.removeAttribute(name);
      else node.setAttribute(name, is === true ? '' : is);
    }
  }
  node[last] = props;
}
