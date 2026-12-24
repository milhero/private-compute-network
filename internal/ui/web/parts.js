// The small parts all pages are made of.
import {h} from './dom.js';
import {colorOf} from './model.js';

const shapes = {
  overview: 'M3 9.8 10 3.8l7 6v6.4a1 1 0 0 1-1 1h-3.6v-4.7H7.6v4.7H4a1 1 0 0 1-1-1z',
  jobs: 'M10 3.2l7 3.4-7 3.4-7-3.4zM3 10l7 3.4 7-3.4M3 13.4l7 3.4 7-3.4',
  history: 'M4.2 7.4A6.6 6.6 0 1 1 3.4 10M4 3.8v3.7h3.7M10 6.4V10l2.6 1.7',
  projects: 'M3 6a1.4 1.4 0 0 1 1.4-1.4h3.4l1.8 1.8h6A1.4 1.4 0 0 1 17 7.8v6.4a1.4 1.4 0 0 1-1.4 1.4H4.4A1.4 1.4 0 0 1 3 14.2z',
  statistics: 'M4.5 16.5v-5M10 16.5v-13M15.5 16.5V8',
  log: 'M4 6h12M4 10h12M4 14h7',
  close: 'M5.5 5.5l9 9M14.5 5.5l-9 9',
  more: 'M8 5.5l4.5 4.5L8 14.5',
};

export const icon = name => h('svg', {class: 'icon', viewBox: '0 0 20 20', 'aria-hidden': 'true'}, h('path', {d: shapes[name]}));

// The name of a device's color.
export const deviceColor = (app, name) => 'device-' + colorOf(app.net.members, name);

export const dot = color => h('i', {class: 'dot', style: {background: `var(--${color})`}});

// A line of text that ends in an ellipsis when it does not fit, and then shows in full on hover.
export const line = (text, kind = '', title = text) => h('span', {class: 'line ' + kind, title}, text);

export const button = (text, onclick, kind = '', props = {}) => h('button', {type: 'button', class: 'button ' + kind, onclick, ...props}, text);

export const failure = (app, problem) => h('p', {class: 'failure', role: 'alert'},
  h('span', null, app.f.t('LoadFailed', app.f.problem(problem))), button(app.f.t('Retry'), () => app.net.retry(), 'quiet'));

export const pageOf = (title, controls, ...content) => h('main', {key: title, class: 'page'},
  h('header', null, h('h1', null, title), controls), content);

export const card = (kind, ...content) => h('section', {class: 'card ' + kind}, content);

// The big numbers at the top of a page: [title, value, detail, kind].
export const figures = list => h('div', {class: 'figures'}, list.map(([title, value, detail, kind]) =>
  card('figure', h('h2', null, title), h('strong', null, value), line(detail, kind ?? 'soft'))));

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
export const jobRow = (app, job, color, detail, note, open = app.showLog) => h('button', {type: 'button', class: 'row', key: job.id, title: app.f.state(job.state), onclick: () => open(job)},
  dot(color), h('span', {class: 'name'}, h('b', {class: 'mono'}, job.title), detail && h('span', {class: 'soft'}, detail)),
  h('span', {class: 'note', title: note}, note));

export const stateColor = {
  succeeded: 'success', failed: 'failure', timed_out: 'failure', lost: 'failure', queued: 'waiting', running: 'accent', assigned: 'accent',
};
export const colorOfState = state => stateColor[state] ?? 'paused';
export const colorOfShow = {computing: 'accent', ready: 'success', paused: 'paused', new: 'paused', blocked: 'waiting', offline: 'failure'};

// The Details of a job: what it uses and how long each device would take.
export function details(app, job) {
  const {f, state} = app;
  const said = f.details(job, app.net.members.find(d => d.name === job.device));
  if (!said) return null;
  const open = state.details === job.id;
  return h('div', {class: 'details'},
    h('button', {type: 'button', class: 'toggle', 'aria-expanded': String(open), onclick: () => app.set({details: open ? null : job.id})}, f.t('Details'), icon('more')),
    open && said.usage && [h('h3', null, f.t('Details_Usage')), h('p', null, said.usage)],
    open && said.lines.length > 0 && [h('h3', null, f.t('Details_Compared')), h('div', {class: 'compared'}, said.lines.map(l =>
      [h('span', {class: l.own ? 'mono own' : 'mono'}, l.device), h('span', {class: l.own ? 'own' : ''}, l.time), line(l.note, 'soft')]))]);
}
