// The charts, drawn with plain elements in the colors of the devices.
import {h} from './dom.js';
import {dot, line} from './parts.js';
import {colorOf} from './model.js';
import {isActive, isFailure} from './read.js';
import {separator} from './format.js';

const deviceColor = (app, name) => 'device-' + colorOf(app.net.members, name);

// Compute time per hour or day, one segment per device.
export function bars(app, {bucket, bars, max}, period) {
  const {f} = app, month = period === 'month';
  if (max <= 0) return h('div', {class: 'chart empty'}, h('p', {class: 'soft'}, f.t('Kpi_NoJobs')));
  const labels = bars.map(b => f.barLabel(b.start, bucket, month));
  // Not every bar of a month or a day has room for a label.
  const labeled = i => bucket === 'hour' ? i % 3 === 0 : !month || labels[i] === '1' || labels[i] % 5 === 0;
  return h('div', {class: month ? 'chart narrow' : 'chart'}, bars.map((bar, i) => {
    const tip = labels[i] + ': ' + bar.segments.map(s => s.device + ' ' + f.length(s.time)).join(separator);
    return h('div', {class: bar.now ? 'bucket now' : 'bucket', 'data-tip': bar.segments.length ? tip : null},
      h('div', {class: 'stack', role: 'img', 'aria-label': bar.segments.length ? tip : labels[i]},
        bar.segments.map(s => h('i', {style: {height: s.time / max * 100 + '%', background: `var(--${deviceColor(app, s.device)})`}}))),
      h('span', null, labeled(i) && labels[i]));
  }));
}

export const legend = (app, {bars}) => h('div', {class: 'legend'}, [...new Set(bars.flatMap(b => b.segments.map(s => s.device)))]
  .map(name => h('span', null, dot(deviceColor(app, name)), line(name, 'mono soft'))));

// The load of the last hour. Minutes without a sign of life stay empty.
export function curve(points, color) {
  const width = 56, height = 16;
  let path = '', drawing = false;
  points.forEach((value, i) => {
    if (value !== null) {
      const at = `${(i * width / (points.length - 1)).toFixed(1)} ${(1 + (height - 2) * (1 - value / 100)).toFixed(1)}`;
      // A single reading shows as a short dash.
      path += drawing ? 'L' + at : 'M' + at + 'h1.5M' + at;
    }
    drawing = value !== null;
  });
  return h('svg', {class: 'curve', viewBox: `0 0 ${width} ${height}`, 'aria-hidden': 'true'}, h('path', {d: path, style: {stroke: `var(--${color})`}}));
}

// A day: one row per device, one bar per job, and a line for now.
export function day(app, model, open) {
  const {f} = app, span = model.end - model.start;
  const at = t => (t - model.start) / span * 100 + '%';
  return h('div', {class: 'day'},
    h('div', {class: 'names'}, model.rows.map(r => line(r.device, 'mono soft'))),
    h('div', {class: 'plot'},
      model.rows.map(row => h('div', {class: 'lane', key: row.device}, row.bars.map(bar => {
        const color = `var(--${isFailure(bar.job) ? 'failure' : deviceColor(app, row.device)})`;
        const end = Math.max(bar.end, bar.start + span / 300);
        const until = isActive(bar.job) ? f.state(bar.job.state) : f.timeOfDay(bar.end);
        const tip = f.jobName(bar.job) + '\n' + f.timeOfDay(bar.start) + ' – ' + until + (isActive(bar.job) ? '' : separator + f.state(bar.job.state));
        return [
          bar.due !== null && bar.due > end && h('i', {class: 'due', key: 'due-' + bar.job.id, style: {left: at(end), width: (Math.min(bar.due, model.end) - end) / span * 100 + '%', background: color}}),
          h('button', {type: 'button', key: bar.job.id, 'data-tip': tip, 'aria-label': tip, onclick: () => open(bar.job), style: {left: at(bar.start), width: (end - bar.start) / span * 100 + '%', background: color}}),
        ];
      }))),
      model.now !== null && h('div', {class: 'now', key: 'now', style: {left: at(model.now)}}),
      h('div', {class: 'ticks', key: 'ticks'}, model.ticks.map(t => h('span', {class: t === model.end ? 'last' : null, style: {left: at(t)}}, f.timeOfDay(t))))));
}

// The label under the pointer, for everything with data-tip.
export function tips() {
  const tip = document.createElement('div');
  tip.className = 'tip';
  tip.hidden = true;
  document.addEventListener('pointermove', e => {
    const text = e.target.closest?.('[data-tip]')?.dataset.tip;
    tip.hidden = !text;
    if (!text) return;
    tip.textContent = text;
    tip.style.left = Math.max(8, Math.min(e.clientX - tip.offsetWidth / 2, innerWidth - tip.offsetWidth - 8)) + 'px';
    tip.style.top = Math.max(8, e.clientY - tip.offsetHeight - 12) + 'px';
  });
  document.documentElement.addEventListener('pointerleave', () => { tip.hidden = true; });
  return tip;
}
