// The charts, drawn with plain elements in the colors of the devices.
import {h} from './dom.js';
import {deviceColor, dot, line} from './parts.js';
import {isActive, isFailure} from './read.js';
import {separator} from './format.js';

// Compute time per hour, day, week or month, one segment per device.
export function bars(app, {unit, bars, max}) {
  const {f} = app;
  if (max <= 0) return h('div', {class: 'chart empty'}, h('p', {class: 'soft'}, f.t('Kpi_NoJobs')));
  const labels = bars.map(b => f.barLabel(b.start, unit));
  // Many bars have no room for a label each.
  const every = unit === 'hour' ? 3 : unit === 'weekday' ? 1 : Math.ceil(bars.length / 12);
  // The 30th would touch the 1st.
  const labeled = i => unit === 'day' ? bars.length <= 10 || labels[i] === '1' || labels[i] % 5 === 0 && labels[i] !== '30' : i % every === 0;
  return h('div', {class: bars.length > 24 ? 'chart narrow' : 'chart'}, bars.map((bar, i) => {
    const tip = f.barSpan(bar.start, unit) + ': ' + bar.segments.map(s => s.device + ' ' + f.length(s.time)).join(separator);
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

const curveColors = {cpu_percent: 'blue', cpu_temp: 'blue', gpu_percent: 'purple', gpu_temp: 'purple', memory: 'teal'};
export const curveLegend = (f, lines) => h('div', {class: 'legend'}, lines.map(l => h('span', null, dot('device-' + curveColors[l.name]), line(f.curveName(l.name), 'soft'))));

// Values of a device over time as lines between two marks. Where nothing was measured the lines have a gap.
export function curvesOf(f, {span, start, end, step, ticks}, lines, marks, unit) {
  const [low, high] = [marks[0], marks.at(-1)], count = (end - start) / step;
  const up = value => (Math.min(Math.max(value, low), high) - low) / (high - low) * 100;
  const path = points => points.map((value, i) => {
    if (value === null) return '';
    const at = `${i + 0.5} ${(100 - up(value)).toFixed(1)}`;
    return (points[i - 1] ?? null) === null ? `M${at}h0` : 'L' + at;
  }).join('');
  return h('div', {class: 'curves'},
    h('div', {class: 'marks'}, marks.map(m => h('span', {style: {bottom: up(m) + '%'}}, f.measured(unit, m)))),
    h('div', {class: 'area'},
      marks.map(m => h('hr', {style: {bottom: up(m) + '%'}})),
      h('svg', {viewBox: `0 0 ${count} 100`, preserveAspectRatio: 'none', 'aria-hidden': 'true'}, lines.map(l => h('path', {d: path(l.points), style: {stroke: `var(--device-${curveColors[l.name]})`}}))),
      h('div', {class: 'steps'}, Array.from({length: count}, (_, i) => h('i', {'data-tip': f.curveTip(span, start + i * step, lines, i)})))),
    h('div', {class: 'ticks'}, ticks.map(t => h('span', {style: {left: (t - start) / (end - start) * 100 + '%'}}, span === 'week' ? f.barLabel(t, 'weekday') : f.timeOfDay(t)))));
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
