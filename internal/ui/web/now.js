// The first page: in one sentence whether all is well, what failed, what each device does, what waits and
// where to, and the day so far.
import {h} from './dom.js';
import {day} from './charts.js';
import {button, empty, failure, heading, iconButton, line, mark, nameLine, pageOf, section} from './parts.js';
import {merged, overview} from './control.js';
import {markOf, startOfDay, timeline} from './model.js';
import {AssignPanel, Menu} from './panels.js';

const mostJobs = 1000, failuresShown = 3, queueShown = 8;
// From this many waiting jobs on, the queue is read by project.
const groupFrom = 10;

export function nowPage(app) {
  const {f, net, now} = app, today = startOfDay(now);
  // From a day earlier: a job started before midnight can end today, and a failure stays open for a day.
  const loaded = net.use('day ' + today, () => net.jobList({since: startOfDay(today, -1), limit: mostJobs}));
  const complete = !loaded.problem && loaded.value?.length < mostJobs;
  const model = overview({jobs: net.jobs, earlier: loaded.value, complete, devices: app.devices, settled: app.settled, updated: net.updated, now});
  if (net.connection === 'starting') return pageOf('now', heading(f.t('Header_Connecting')));
  const [title, summary] = net.connected ? [f.headline(model), f.summary(model)] : [app.trouble().title, app.trouble().detail];
  const activity = timeline({jobs: merged(loaded.value, net.jobs), devices: app.devices.map(d => d.device), from: today, to: startOfDay(now, 1), now});
  return pageOf('now', heading(title, summary && h('p', {class: 'soft'}, summary)), null,
    model.failures.length > 0 && failures(app, model.failures),
    section(f.t('Devices'), null, model.devices.length > 0 ? h('div', {class: 'lanes'}, model.devices.map(d => lane(app, d)))
      : empty(f.t(net.connected ? 'NoDevices' : 'Devices_WithoutHub'))),
    // Without the hub nobody knows what waits.
    (net.connected || model.waiting > 0) && queue(app, model.queue),
    (net.connected || activity.rows.length > 0) && section(f.t('Period_Today'), null,
      loaded.problem && net.connected ? failure(app, loaded.problem) : activity.rows.length > 0 ? day(app, activity) : empty(f.t('RecentNone'))));
}

function failures(app, list) {
  const {f, now} = app, hidden = list.length - failuresShown;
  return h('div', {class: 'card failures', key: 'failures'}, list.slice(0, failuresShown).map(job => h('div', {key: job.id},
    mark('failed'), h('p', {class: 'name'}, line(job.title, 'mono strong'), line(f.failureDetail(job, now), 'soft')),
    button(f.t('Now_ViewLog'), () => app.openLog(job)), button(f.t('Now_Settle'), () => app.settle([job.id]), 'quiet', {title: f.t('Now_Settle_Detail')}))),
  list.length > 1 && h('div', {key: 'all'}, h('p', {class: 'soft'}, hidden > 0 && f.more(hidden)),
    button(f.t('Now_SettleAll'), () => app.settle(list.map(job => job.id)), 'quiet')));
}

// A device and what it computes, or why it does not.
function lane(app, {device, show, jobs}) {
  const {f, net, now} = app, until = f.extensionMark(device, now);
  return h('div', {class: 'lane', key: device.name},
    h('div', null, h('a', {class: 'who', href: '#device/' + encodeURIComponent(device.name)}, mark(markOf(show)), line(device.name, 'mono strong'),
      until && [mark('special'), line(until, 'special', f.extensionNote(device, now))])),
    h('div', null, jobs.map(running => runningRow(app, running)), jobs.length === 0 && h('p', {class: 'soft'}, line(f.deviceStatus(device, net.jobs, now)))));
}

function runningRow(app, running) {
  const {f, now} = app, {job, share, over} = running;
  const time = over ? f.t('LongerThanExpected') : f.runningDone(running, now) || f.runningClock(job, now);
  return row(app, job, 'running', [
    nameLine(job.title, job.project),
    h('span', {class: share === null ? 'progress open' : 'progress', 'aria-hidden': 'true'}, h('i', {style: {width: share === null ? null : share * 100 + '%'}})),
    line(time, over ? 'special' : 'soft', f.runningNote(job, now)),
  ]);
}

function queue(app, waiting) {
  const {f, net, state} = app;
  if (waiting.length === 0) {
    return section(f.t('Queue'), null, empty(f.t('QueueEmpty')), net.jobs.length === 0 && empty(f.t('Web_FirstJob')));
  }
  const shown = state.allQueued ? waiting : waiting.slice(0, queueShown);
  const rows = (list, withProject) => h('div', {class: 'rows'}, list.map(q => waitingRow(app, q, withProject)));
  const groups = waiting.length < groupFrom ? null : Map.groupBy(shown, q => q.job.project);
  return section(f.t('Queue'), h('span', {class: 'soft'}, f.number(waiting.length)),
    groups ? [...groups].map(([project, list]) => h('div', {class: 'group', key: 'project ' + project},
      h('h3', null, line(project, 'mono strong'), h('span', {class: 'soft'}, f.number(waiting.filter(q => q.job.project === project).length))), rows(list, false))) : rows(shown, true),
    waiting.length > queueShown && button(state.allQueued ? f.t('Queue_ShowLess') : f.t('Queue_ShowMore', waiting.length - queueShown),
      () => app.set({allQueued: !state.allQueued}), 'quiet outdented'));
}

function waitingRow(app, q, withProject) {
  const {f, now} = app, {job, stuck} = q, note = f.placementNote(job), placed = job.placement;
  const why = f.queueReason(q), by = placed?.by ? f.t('Placed_By', placed.by) : undefined;
  return row(app, job, 'waiting', [
    h('span', {class: 'soft'}, f.number(q.number)), nameLine(job.title, withProject && job.project),
    h('span', {class: 'why'}, (note || stuck) && mark('special'), note && line(note, 'special', by), line(why, stuck ? 'special' : 'soft')),
    h('span', {class: 'soft finish', title: f.estimates(job) || null}, f.doneBy(q.finish, now)),
  ], app.can.assign && button(f.t('Assign'), e => app.show(new AssignPanel(app, e.currentTarget, job)), '', {'aria-haspopup': 'dialog'}),
  app.can.assign && [
    [f.t(placed?.first ? 'Place_NotFirst' : 'Place_First'), () => place(app, job, {device: placed?.device ?? undefined, force: placed?.force || undefined, first: !placed?.first || undefined})],
    placed && [f.t('Place_Automatic'), () => place(app, job, {})],
  ]);
}

const place = (app, job, body) => app.attempt(() => app.net.send('PUT', `/v1/jobs/${encodeURIComponent(job.id)}/placement`, body), problem => app.f.t('Assign_Refused', problem));

// A job's row: a click on it opens the log; its button and a menu stand at the end.
function row(app, job, kind, content, action, offers) {
  const {f} = app;
  const items = () => [[f.t('Now_ViewLog'), () => app.openLog(job)], ...(offers || []).filter(Boolean),
    ...(app.can.cancel ? [null, [f.t('CancelJob'), () => app.cancel(job)]] : [])];
  return h('div', {class: 'job ' + kind, key: job.id, 'data-open': app.state.log?.id === job.id},
    h('button', {type: 'button', class: 'row', onclick: () => app.openLog(job)}, content), action,
    iconButton('more', f.t('Assign_More'), e => app.show(new Menu(app, e.currentTarget, f.jobName(job), items())), {'aria-haspopup': 'menu'}));
}
