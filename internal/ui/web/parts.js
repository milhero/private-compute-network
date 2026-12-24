// The small parts all pages are made of.
import {h} from './dom.js';
import {markOfJob} from './model.js';
import {unbroken} from './format.js';

const shapes = {
  now: 'M3 5.2l1.2 1.2 2.3-2.5M3 10.4l1.2 1.2 2.3-2.5M3 15.6l1.2 1.2 2.3-2.5M9.5 5.4H17M9.5 10.6H17M9.5 15.8H17',
  history: 'M4.2 7.4A6.6 6.6 0 1 1 3.4 10M4 3.8v3.7h3.7M10 6.4V10l2.6 1.7',
  statistics: 'M3 3.5v13h14M6 13.2l3.2-4 2.8 2.3 4.4-5.6',
  pause: 'M7 4.8v10.4M13 4.8v10.4',
  play: 'M6.6 4.6l8.6 5.4-8.6 5.4z',
  wake: 'M10 3.4v6.4M6.2 5.8a5.9 5.9 0 1 0 7.6 0',
  clock: 'M10 3.4a6.6 6.6 0 1 0 0 13.2 6.6 6.6 0 0 0 0-13.2M10 6.4V10l2.6 1.7',
  copy: 'M7.4 7.4h8.8v8.8H7.4zM4.9 12.6H3.8V3.8h8.8v1.1',
  check: 'M4.4 10.6l3.6 3.6 7.6-8',
  close: 'M5.5 5.5l9 9M14.5 5.5l-9 9',
  more: 'M5 10h.01M10 10h.01M15 10h.01',
  left: 'M12 5.5L7.5 10l4.5 4.5',
  right: 'M8 5.5l4.5 4.5L8 14.5',
};

export const icon = name => h('svg', {class: 'icon ' + name, viewBox: '0 0 20 20', 'aria-hidden': 'true'}, h('path', {d: shapes[name]}));

const signs = {
  computing: 'M5 1a4 4 0 1 0 0 8 4 4 0 0 0 0-8z', special: 'M5 0l5 5-5 5-5-5z', paused: 'M1.5.5H4v9H1.5zM6 .5h2.5v9H6z',
  failed: 'M1.5 1.5l7 7M8.5 1.5l-7 7', done: 'M1 5.5l2.8 2.8L9 2',
  waiting: 'M5 1.75a3.25 3.25 0 1 0 0 6.5 3.25 3.25 0 0 0 0-6.5z', away: 'M5 1.75a3.25 3.25 0 1 0 0 6.5 3.25 3.25 0 0 0 0-6.5z',
};

// The sign of a state, see markOf in model.js. Where no words beside it say the same, label does.
export const mark = (name, label) => h('svg', {class: 'mark ' + name, viewBox: '0 0 10 10', ...(label ? {role: 'img', 'aria-label': label} : {'aria-hidden': 'true'})}, h('path', {d: signs[name]}));

// A line of text that ends in an ellipsis when it does not fit, and then shows in full on hover.
export const line = (text, kind = '', title = text) => h('span', {class: 'line ' + kind, title: title || null}, text);

// A job and, quieter beside it, its project or where it ran.
export const nameLine = (name, detail) => h('span', {class: 'name'}, line(name, 'mono strong'), detail && line(detail, 'soft mono'));

export const button = (text, onclick, kind = '', props = {}) => h('button', {type: 'button', class: 'button ' + kind, onclick, ...props}, text);

export const iconButton = (name, label, onclick, props = {}) => button(icon(name), onclick, 'quiet square', {'aria-label': label, title: label, ...props});

export const failure = (app, problem, retry = () => app.net.retry()) => h('p', {class: 'failure', role: 'alert'},
  h('span', null, app.f.t('LoadFailed', app.f.problem(problem))), button(app.f.t('Retry'), retry));

// A page: its title with the controls at the end, and below them what it shows.
export const pageOf = (key, title, controls, ...content) => h('main', {key, class: 'page'},
  h('header', null, title, controls && h('div', {class: 'controls'}, controls)), content);

export const heading = (title, note) => h('div', {class: 'heading'}, h('h1', null, title), note);

// A part of a page: its title over a line, with something small at the end.
export const section = (title, end, ...content) => h('section', null, h('header', null, h('h2', null, title), end), content);

export const empty = (text, kind = '') => h('p', {class: 'soft empty ' + kind}, text);

// The big numbers at the top of a page: [title, value, detail].
export const figures = list => h('dl', {class: 'figures'}, list.map(([title, value, detail]) =>
  h('div', null, h('dt', null, title), h('dd', null, value), detail && h('dd', {class: 'soft'}, detail))));

export function choice(value, options, onchoose, label) {
  const chosen = String(options.findIndex(o => o[0] === value));
  // The value can only be set once the options are there.
  return h('select', {'aria-label': label, onchange: e => onchoose(options[e.target.value][0]), drawn: el => { if (el.value !== chosen) el.value = chosen; }},
    options.map(([, text], i) => h('option', {value: String(i)}, text)));
}

export function segments(value, options, onchoose, label) {
  return h('div', {class: 'segments', role: 'group', 'aria-label': label}, options.map(([v, text]) =>
    h('button', {type: 'button', 'aria-pressed': String(v === value), onclick: () => onchoose(v)}, text)));
}

// A job in one line; a click opens its log.
export const jobRow = (app, job, detail, note) => h('button', {type: 'button', class: 'row run', key: job.id, title: job.error || null, onclick: () => app.openLog(job)},
  mark(markOfJob(job), app.f.state(job.state)), nameLine(job.title, detail), h('span', {class: 'soft'}, note));

// The Details of a job: what it uses, what it needs by experience, and how long each device would take.
export function details(app, job) {
  const {f, state} = app;
  const said = f.details(job, app.net.members.find(d => d.name === job.device));
  if (!said) return null;
  const open = state.details === job.id;
  return h('div', {class: 'details'},
    h('button', {type: 'button', class: 'toggle', 'aria-expanded': String(open), onclick: () => app.set({details: open ? null : job.id})}, f.t('Details'), icon('right')),
    open && [['Details_Usage', said.usage], ['Details_Needs', said.needs]].map(([title, text]) => text && [h('h3', null, f.t(title)), h('p', null, text)]),
    open && said.lines.length > 0 && [h('h3', null, f.t('Details_Compared')), h('div', {class: 'compared'}, said.lines.map(l =>
      [line(l.device, l.own ? 'mono strong' : 'mono soft'), h('span', {class: l.own ? '' : 'soft'}, l.time), l.own ? h('span', {class: 'soft'}, unbroken(l.note)) : line(l.note, 'soft')]))]);
}
