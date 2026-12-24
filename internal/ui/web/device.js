// The page of one device: what it does, until when it computes whatever pauses it, its load over time, what
// jobs may use of it, what slows them, and its last ones.
import {h} from './dom.js';
import {curveLegend, curvesOf} from './charts.js';
import {button, empty, failure, figures, heading, icon, jobRow, line, mark, pageOf, section, segments} from './parts.js';
import {extensionOf} from './control.js';
import {curves, curveValues, markOf, spans} from './model.js';
import {ExtendPanel, Menu} from './panels.js';
import {elapsed} from './read.js';
import {separator} from './format.js';

const recentJobs = 6;

export function devicePage(app) {
  const {f, net, state, now} = app, {device: name, span} = state, key = 'device ' + name;
  const title = h('span', {class: 'mono'}, name), shown = app.devices.find(d => d.device.name === name);
  if (!shown) return pageOf(key, heading(title), null, net.connection !== 'starting' && empty(f.t(net.connected ? 'Load_NotFound' : 'Devices_WithoutHub')));
  const {device, show} = shown, limits = f.deviceLimits(device);
  const known = net.useNext('measured ' + name, `measured ${name} ${span}`, async () => ({span, ...await net.measured(name, spans[span].hours, curveValues)}));
  const recent = net.use('recent ' + name, () => net.jobList({device: name, limit: recentJobs}));
  const choices = [['hour', f.t('Device_SpanHour')], ['day', f.t('Device_SpanDay')], ['week', f.range(7)]];
  return pageOf(key, h('div', {class: 'heading device'}, h('h1', null, title), h('p', {class: 'soft'}, mark(markOf(show)), line(f.deviceStatusWithRoom(device, net.jobs, now)))),
    app.can.devices && actions(app, device),
    extensionOf(device, now) && exception(app, device),
    device.online && figures(f.deviceFigures(device)),
    section(f.t('Device_Load'), segments(span, choices, span => app.set({span}), f.t('Device_Load')),
      known.problem ? failure(app, known.problem) : known.value && charts(f, curves({...known.value, device, now}))),
    h('div', {class: 'columns wide'},
      section(f.t('Device_Limits'), null, h('dl', null, limits.map(([title, value]) => h('div', null, h('dt', null, title), h('dd', null, line(value)))))),
      known.value?.runs > 0 && section(f.t('Device_Slows'), null, f.deviceSlows(device, known.value).map(text => h('p', null, text)))),
    recent.value && section(f.t('Device_RecentJobs'), button(f.t('Device_AllJobs'), () => app.showRuns({device: name, range: 'week'}), 'quiet'),
      recent.value.length === 0 && empty(f.t('Kpi_NoJobs')),
      recent.value.map(job => {
        const ran = job.run ?? elapsed(job, now), ended = job.finished === null ? f.state(job.state) : f.moment(job.finished, now);
        return jobRow(app, job, job.project, [ran !== null && f.length(ran), ended].filter(Boolean).join(separator));
      })));
}

function charts(f, model) {
  // Up to 80 °C, and further only when it got hotter.
  const steps = Math.max(4, Math.ceil(Math.max(0, ...model.heat.flatMap(l => l.points)) / 20));
  return [
    model.load.length > 0 ? [curveLegend(f, model.load), curvesOf(f, model, model.load, [0, 50, 100], 'cpu_percent')] : empty(f.t('Device_NoHistory')),
    model.heat.length > 0 && [curveLegend(f, model.heat, f.t('Device_Temperature')), curvesOf(f, model, model.heat, Array.from({length: steps}, (_, i) => (i + 1) * 20), 'cpu_temp')],
  ];
}

const send = (app, device, method, what, body, say) =>
  app.attempt(() => app.net.send(method, `/v1/devices/${encodeURIComponent(device.name)}/${what}`, body), say);

function actions(app, device) {
  const {f, now} = app, {name} = device, until = extensionOf(device, now)?.until;
  const pause = mode => send(app, device, 'POST', 'pause', {mode}, why => f.t(mode ? 'PauseDevice_Failed' : 'ResumeDevice_Failed', name, why));
  const act = (glyph, text, onclick, kind, props) => button([icon(glyph), text], onclick, kind, props);
  return [
    !device.online && device.wakeable && act('wake', f.t('WakeDevice'), () => send(app, device, 'POST', 'wake', undefined, why => f.t('Wake_Failed', name) + ' ' + why)),
    !until && act('clock', f.t('Extend'), e => app.show(new ExtendPanel(app, e.currentTarget, device)), '', {'aria-haspopup': 'dialog'}),
    device.paused ? act('play', f.t('ResumeDevice'), () => pause(''), 'main')
      : act('pause', f.t('PauseDevice'), e => app.show(new Menu(app, e.currentTarget, f.t('PauseDevice'), [
        [f.t('PauseNow'), () => pause('now'), until && f.t('Pause_EndsExtension', f.timeOfDay(until))], [f.t('PauseAfterJob'), () => pause('after-job')],
      ])), '', {'aria-haspopup': 'menu'}),
  ];
}

function exception(app, device) {
  const {f, now} = app;
  return h('div', {class: 'card exception', key: 'exception'}, mark('special'),
    h('p', null, f.extensionNote(device, now), h('small', null, f.extendEffect(device, now))),
    app.can.devices && [button(f.t('Extended_Change'), e => app.show(new ExtendPanel(app, e.currentTarget, device)), '', {'aria-haspopup': 'dialog'}),
      button(f.t('Extended_End'), () => send(app, device, 'DELETE', 'extension', undefined, why => f.t('Extend_Failed', why)), 'quiet')]);
}
