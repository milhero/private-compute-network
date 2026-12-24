// The page of one device: what it does, its load over time, what slows jobs on it, what they may use and
// its last jobs.
import {h} from './dom.js';
import {curveLegend, curvesOf} from './charts.js';
import {button, card, colorOfShow, colorOfState, dot, failure, figures, jobRow, line, pageOf, segments} from './parts.js';
import {colorOf, curves, curveValues, spans} from './model.js';
import {elapsed} from './read.js';
import {separator} from './format.js';

const colors = ['blue', 'purple', 'teal', 'green', 'orange', 'pink', 'indigo', 'yellow'];

export function devicePage(app) {
  const {f, net, state, now} = app, {device: name, span} = state;
  const shown = app.devices.find(d => d.device.name === name);
  if (!shown) return pageOf(name, null, net.connected && h('p', {class: 'soft'}, f.t('Load_NotFound')));
  const {device, show} = shown;
  const known = net.useNext('measured ' + name, `measured ${name} ${span}`, async () => ({span, ...await net.measured(name, spans[span].hours, curveValues)}));
  const recent = net.use('recent ' + name, () => net.jobList({device: name, limit: 6}));
  const model = known.value && curves({...known.value, device, now});
  const choices = [['hour', f.t('Device_SpanHour')], ['day', f.t('Device_SpanDay')], ['week', f.range(7)]];
  const hottest = Math.max(80, Math.ceil(Math.max(0, ...(model?.heat ?? []).flatMap(l => l.points)) / 20) * 20);
  return h('main', {key: 'device ' + name, class: 'page'},
    h('header', null, h('h1', {class: 'where'}, dot(colorOfShow[show]), line(name, 'mono')), segments(span, choices, span => app.set({span}), f.t('Device_Load'))),
    actions(app, device),
    device.online && figures(f.deviceFigures(device)),
    known.problem ? card('', h('h2', null, f.t('Device_Load')), failure(app, known.problem)) : model && [
      chart(f, f.t('Device_Load'), model, model.load, [0, 50, 100], 'cpu_percent'),
      model.heat.length > 0 && chart(f, f.t('Device_Temperature'), model, model.heat, Array.from({length: hottest / 20}, (_, i) => (i + 1) * 20), 'cpu_temp'),
    ],
    h('div', {class: 'columns even'},
      card('', h('h2', null, f.t('Device_Slows')), known.value ? f.deviceSlows(device, known.value).map(text => h('p', null, text)) : h('p', {class: 'soft'}, '–')),
      card('', h('h2', null, f.t('Device_Limits')), h('dl', null, f.deviceLimits(device).map(([title, value]) => [h('dt', null, title), h('dd', null, line(value))])))),
    recent.value && card('', h('div', {class: 'title'}, h('h2', null, f.t('Device_RecentJobs')), button(f.t('Device_AllJobs'), () => app.showRuns({device: name, range: 'week'}), 'quiet small')),
      recent.value.length === 0 && h('p', {class: 'soft'}, f.t('Kpi_NoJobs')),
      recent.value.map(job => {
        const ran = elapsed(job, now), ended = job.finished === null ? f.state(job.state) : f.moment(job.finished, now);
        return jobRow(app, job, colorOfState(job.state), job.project, [ran !== null && f.length(ran), ended].filter(Boolean).join(separator), app.openLog);
      })));
}

const chart = (f, title, model, lines, marks, unit) => card('',
  h('div', {class: 'title'}, h('h2', null, title), curveLegend(f, lines)),
  lines.length > 0 ? curvesOf(f, model, lines, marks, unit) : h('p', {class: 'soft'}, f.t('Device_NoHistory')));

function actions(app, device) {
  const {f, net, now} = app, path = `/v1/devices/${encodeURIComponent(device.name)}/`;
  const act = (method, what, body) => app.attempt(async () => {
    await net.send(method, path + what, body);
    await net.refresh();
  });
  const color = colorOf(net.members, device.name);
  return h('div', {class: 'acts'}, line(f.deviceStatus(device, net.jobs, now), 'second'),
    !device.online && device.wakeable && button(f.t('WakeDevice'), () => act('POST', 'wake'), 'small'),
    device.paused ? button(f.t('ResumeDevice'), () => act('POST', 'pause', {mode: ''}), 'small')
      : [h('span', {class: 'soft'}, f.t('PauseDevice')), button(f.t('PauseNow'), () => act('POST', 'pause', {mode: 'now'}), 'small'), button(f.t('PauseAfterJob'), () => act('POST', 'pause', {mode: 'after-job'}), 'small')],
    h('div', {class: 'colors', role: 'group', 'aria-label': f.t('DeviceColors')}, colors.map(c => h('button', {
      type: 'button', title: f.t('Color_' + c), 'aria-label': f.t('Color_' + c), 'aria-pressed': String(color === c), style: {background: `var(--device-${c})`},
      onclick: () => act('PUT', 'appearance', {color: c}),
    }))));
}
