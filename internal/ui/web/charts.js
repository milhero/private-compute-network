// The charts, drawn with plain elements.
import {h} from './dom.js';
import {line} from './parts.js';
import {markOfJob} from './model.js';
import {isActive} from './read.js';
import {separator} from './format.js';

// Compute time per hour, day, week or month. Which device had how much of it is said under the pointer.
export function bars(app, {unit, bars, max}) {
  const {f} = app, labels = bars.map(b => f.barLabel(b.start, unit));
  // Many bars have no room for a label each.
  const every = unit === 'hour' ? 3 : unit === 'weekday' ? 1 : Math.floor((bars.length - 1) / 12) + 1;
  // The 30th would touch the 1st.
  const labeled = i => unit === 'day' ? bars.length <= 10 || labels[i] === '1' || labels[i] % 5 === 0 && labels[i] !== '30' : i % every === 0;
  return h('div', {class: bars.length > 24 ? 'chart narrow' : 'chart'}, max <= 0 && h('p', {class: 'soft', key: 'none'}, f.t('Kpi_NoJobs')), bars.map((bar, i) => {
    const tip = f.barSpan(bar.start, unit) + ': ' + bar.segments.map(s => s.device + ' ' + f.length(s.time)).join(separator);
    return h('div', {class: bar.now ? 'bucket now' : 'bucket', key: bar.start, 'data-tip': bar.total > 0 ? tip : null},
      h('div', {class: 'stack', role: 'img', 'aria-label': bar.total > 0 ? tip : labels[i]}, bar.total > 0 && h('i', {style: {height: bar.total / max * 100 + '%'}})),
      h('span', null, labeled(i) && labels[i]));
  }));
}

// Graphics stand out from the rest, memory stays behind it.
const curveColors = {cpu_percent: 'accent', cpu_temp: 'accent', gpu_percent: 'text', gpu_temp: 'text', memory: 'done'};
const curveColor = ({name}) => `var(--${curveColors[name]})`;

export const curveLegend = (f, lines, title) => h('div', {class: 'legend'}, title && h('h3', null, title),
  lines.map(l => h('span', null, h('i', {style: {background: curveColor(l)}}), f.curveName(l.name))));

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
      h('svg', {viewBox: `0 0 ${count} 100`, preserveAspectRatio: 'none', 'aria-hidden': 'true'}, lines.map(l => h('path', {d: path(l.points), style: {stroke: curveColor(l)}}))),
      h('div', {class: 'steps'}, Array.from({length: count}, (_, i) => h('i', {'data-tip': f.curveTip(span, start + i * step, lines, i)})))),
    h('div', {class: 'ticks ' + span}, ticks.map(t => h('span', {style: {left: (t - start) / (end - start) * 100 + '%'}}, span === 'week' ? f.barLabel(t, 'weekday') : f.timeOfDay(t)))));
}

const rowHeight = 28, rowGap = 6, laneGap = 2, laneHeights = [0, 14, 7, 6];

// A day: one row per device, one bar per job, jobs side by side above each other, and a line for now.
export function day(app, model) {
  const {f} = app, span = model.end - model.start;
  const at = t => (t - model.start) / span * 100 + '%';
  return h('div', {class: 'day'},
    model.rows.map(row => [line(row.device, 'mono soft'), h('div', {class: 'track', key: row.device}, row.bars.map(bar => {
      const {job, lane, lanes} = bar, height = laneHeights[lanes], active = isActive(job);
      const place = {top: (rowHeight - lanes * height - (lanes - 1) * laneGap) / 2 + lane * (height + laneGap) + 'px', height: height + 'px'};
      const end = Math.max(bar.end, bar.start + span / 400);
      const tip = f.jobName(job) + '\n' + f.timeOfDay(bar.start) + ' – ' + (active ? '' : f.timeOfDay(bar.end) + separator) + f.state(job.state);
      return [
        // The rest of the forecast of a running job.
        bar.due !== null && bar.due > end && h('i', {class: 'due', key: 'due ' + job.id, style: {...place, left: at(end), width: (Math.min(bar.due, model.end) - end) / span * 100 + '%'}}),
        h('button', {type: 'button', key: job.id, class: job.state === 'cancelled' ? 'cancelled' : markOfJob(job), 'data-tip': tip, 'aria-label': tip, onclick: () => app.openLog(job), style: {...place, left: at(bar.start), width: (end - bar.start) / span * 100 + '%'}}),
      ];
    }))]),
    h('div', {class: 'times'},
      model.now !== null && h('div', {class: 'now', key: 'now', style: {left: at(model.now), height: model.rows.length * (rowHeight + rowGap) - rowGap + 'px'}}),
      model.ticks.map(t => h('span', {style: {left: `clamp(var(--half), ${at(t)}, 100% - var(--half))`}}, f.timeOfDay(t)))));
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
