import assert from 'node:assert/strict';
import test from 'node:test';
import {Element, install} from './browser.js';
import {draw, h} from '../web/dom.js';

install();
const page = () => new Element('div');

test('draws elements, text and attributes', () => {
  const root = page();
  draw(root, [h('p', {class: 'a', title: null, hidden: true}, 'one ', [2, null, false, '']), h('svg', null, h('path', {d: 'M0 0'}))]);
  const [p, svg] = root.childNodes;
  assert.equal(root.textContent, 'one 2');
  assert.deepEqual(p.attributes, {class: 'a', hidden: ''});
  assert.equal(svg.childNodes[0].namespaceURI, 'http://www.w3.org/2000/svg');
});

test('keeps what is there and changes the rest', () => {
  const root = page();
  draw(root, [h('p', {class: 'a', style: {width: '1px', color: 'red'}}, 'one')]);
  const [p] = root.childNodes, [text] = p.childNodes;
  draw(root, [h('p', {style: {width: '2px'}}, 'two')]);
  assert.equal(root.childNodes[0], p);
  assert.equal(p.childNodes[0], text);
  assert.equal(text.data, 'two');
  assert.deepEqual(p.attributes, {});
  assert.deepEqual(p.styles, {width: '2px'});
});

test('an element with a key moves with it', () => {
  const root = page(), rows = (...keys) => keys.map(key => h('p', {key}, key));
  draw(root, rows('a', 'b', 'c'));
  const [a, b, c] = root.childNodes;
  draw(root, rows('c', 'a', 'd'));
  assert.equal(root.childNodes.length, 3);
  assert.equal(root.childNodes[0], c);
  assert.equal(root.childNodes[1], a);
  assert.equal(root.textContent, 'cad');
  assert.equal(b.parentNode, null);
});

test('handlers go when they are no longer wanted', () => {
  const root = page();
  draw(root, [h('button', {onclick: () => {}})]);
  assert.equal(typeof root.childNodes[0].onclick, 'function');
  draw(root, [h('button')]);
  assert.equal(root.childNodes[0].onclick, null);
});

test('a dialog that goes away is closed, without asking its handler', () => {
  const root = page();
  let asked = 0;
  draw(root, [h('dialog', {drawn: el => el.showModal(), onclose: () => asked++})]);
  const [dialog] = root.childNodes;
  assert.equal(dialog.open, true);
  draw(root, []);
  assert.equal(dialog.open, false);
  assert.equal(asked, 0);
});

test('what somebody typed is only changed when it differs', () => {
  const root = page();
  draw(root, [h('input', {value: 'a', disabled: false})]);
  const [input] = root.childNodes;
  input.value = 'ab';
  draw(root, [h('input', {value: 'ab', disabled: true})]);
  assert.equal(input.value, 'ab');
  assert.equal(input.disabled, true);
});
