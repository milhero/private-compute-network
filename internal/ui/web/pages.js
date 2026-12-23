// The four pages: overview, jobs, history and projects.
import {h} from './dom.js';
import {bars, day, legend} from './charts.js';
import {button, choice, colorOfState, details, dot, failure, icon, jobRow, line, pageOf, segments} from './parts.js';
import {colorOf, jobGroups, overview, periodRange, projectDays, projects, rangeStart, startOfDay, timeline} from './model.js';
import {elapsed, isActive, readStats} from './read.js';
import {separator} from './format.js';

const dayLength = 86_400_000;
const card = (kind, ...content) => h('section', {class: 'card ' + kind}, content);
const deviceColor = (app, name) => 'device-' + colorOf(app.net.members, name);
const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;

export function overviewPage(app) {
  const {f, net, state, now} = app, {period} = state;
  const range = periodRange(period, now);
  const stats = (key, from, to) => net.use(`stats ${key} ${range.from}`, async () =>
    readStats(await net.get('/v1/stats?' + new URLSearchParams({from: new Date(from).toISOString(), to: new Date(to).toISOString(), bucket: range.bucket, tz: zone, group: 'device'}))));
  const current = stats('now', range.from, range.to), previous = stats('before', range.previousFrom, range.previousTo);
  const today = startOfDay(now);
  // From a day earlier: a job that began before midnight and ran into today is on today's chart, too.
  const loaded = net.use('day ' + today, () => net.jobList({since: today - dayLength, limit: 1000}));
  const latest = net.use('latest', () => net.jobList({limit: 20}));
  const problem = current.problem ?? previous.problem ?? loaded.problem ?? latest.problem;
  const jobs = newest(loaded.value, latest.value, net.jobs);
  const model = overview({current: current.value, previous: previous.value, jobs, now});
  const chartTitle = {today: 'Chart_Today', week: 'Chart_Week', month: 'Chart_Month'}[period];
  const activity = timeline({jobs, devices: app.devices.map(d => d.device), from: today, to: startOfDay(now, 1), now});
  return pageOf(f.t('Nav_Overview'),
    segments(period, [['today', f.t('Period_Today')], ['week', f.t('Period_Week')], ['month', f.t('Period_Month')]], period => app.set({period}), f.t('Nav_Overview')),
    problem ? failure(app, problem) : h('div', {class: 'figures'}, figures(f, model, period, current.value).map(([title, value, detail, kind]) =>
      card('figure', h('h2', null, title), h('strong', null, value), line(detail, kind ?? 'soft')))),
    h('div', {class: 'columns even'},
      card('', runningNow(app, model)),
      card('', h('div', {class: 'title'}, h('h2', null, f.t(chartTitle)), legend(app, model.chart)), current.value ? bars(app, model.chart, period) : h('div', {class: 'chart'}))),
    h('div', {class: 'columns wide'},
      card('', h('div', {class: 'title'}, h('h2', null, f.t('Timeline_Today')), h('span', {class: 'soft'}, f.t('Timeline_Hint'))), dayChart(app, activity, app.showLog)),
      card('', h('h2', null, f.t('Recent')),
        model.recent.map(job => jobRow(app, job, colorOfState(job.state), job.project, f.moment(job.finished, now))),
        latest.value && model.recent.length === 0 && h('p', {class: 'soft'}, f.t('RecentNone')),
        latest.value && jobs.length === 0 && net.connected && h('p', {class: 'soft'}, f.t('Web_FirstJob')))));
}

// The lists may overlap; what came in last is the newest.
function newest(...lists) {
  const by = new Map();
  for (const list of lists) for (const job of list ?? []) by.set(job.id, job);
  return [...by.values()];
}

function figures(f, m, period, loaded) {
  const count = f.t({today: 'Kpi_JobsToday', week: 'Kpi_JobsWeek', month: 'Kpi_JobsMonth'}[period]);
  if (!loaded) return [count, f.t('Kpi_Computed'), f.t('Kpi_Succeeded')].map(title => [title, '\u{a0}', '\u{a0}']);
  const idle = f.t(m.count > 0 ? 'Kpi_NoneFinished' : 'Kpi_NoJobs');
  const all = [
    [count, f.number(m.count), f.delta(m.delta, period)],
    m.compute > 0
      ? [f.t('Kpi_Computed'), f.length(m.compute), m.computeBy.map(d => d.device + ' ' + f.length(d.time)).join(separator)]
      : [f.t('Kpi_Computed'), '–', idle],
    m.counted > 0
      ? [f.t('Kpi_Succeeded'), f.t('Kpi_SucceededOf', f.number(m.succeeded), f.number(m.counted)), m.failed ? f.t('Kpi_Failed', f.number(m.failed)) : f.t('Kpi_NoneFailed'), m.failed ? 'bad' : 'soft']
      : [f.t('Kpi_Succeeded'), '–', idle],
  ];
  if (m.saved > 0) all.push([f.t('Kpi_Faster'), f.length(m.saved), f.t('Kpi_FasterDetail')]);
  return all;
}

function runningNow(app, model) {
  const {f, net, now} = app, [first, ...others] = model.running;
  const parts = [];
  if (first) {
    const {job, share, over} = first;
    parts.push(h('h2', null, f.t('RunningNow')),
      h('p', {class: 'where'}, dot(deviceColor(app, job.device)), line(job.device ?? '', 'mono soft')),
      h('p', {class: 'big name'}, h('b', {class: 'mono'}, job.title), job.project && h('span', {class: 'soft'}, f.t('ForProject', job.project))),
      h('div', {class: 'progress'},
        h('div', {class: share === null ? 'track open' : 'track', role: 'progressbar', 'aria-label': job.title, 'aria-valuemin': '0', 'aria-valuemax': '100', 'aria-valuenow': share === null ? null : String(Math.round(share * 100))},
          h('i', {style: {width: share === null ? null : share * 100 + '%'}})),
        h('span', null, share === null ? f.runningClock(job, now) : f.percent(share * 100))),
      h('p', {class: over ? 'late' : 'soft'}, f.runningDetail(job, now) || f.runningClock(job, now)),
      details(app, job),
      h('div', {class: 'actions'}, button([icon('log'), f.t('LiveLog')], () => app.showLog(job)), button(f.t('CancelJob'), () => app.set({cancelling: job}), 'quiet')),
      others.slice(0, 3).map(({job}) => jobRow(app, job, deviceColor(app, job.device), job.device ?? '', f.runningClock(job, now))),
      others.length > 3 && more(f, others.length - 3));
  } else if (!net.connected && net.connection !== 'starting') {
    parts.push(h('h2', {class: 'strong'}, app.trouble().title), h('p', {class: 'soft'}, app.trouble().detail));
  } else if (net.connected) {
    parts.push(h('h2', {class: 'strong'}, f.t('RunningNothing')), model.waiting === 0 && h('p', {class: 'soft'}, f.t('QueueEmpty')));
  }
  if (model.waiting > 0) {
    parts.push(h('h3', null, f.t('Next')),
      model.next.map(job => jobRow(app, job, 'waiting', job.project, f.waitingReason(job) || f.waitingFor(job, now))),
      model.waiting > model.next.length && more(f, model.waiting - model.next.length));
  }
  return parts;
}

const more = (f, count) => h('p', {class: 'soft'}, count === 1 ? f.t('OneMore') : f.t('More', count));

function dayChart(app, model, open) {
  if (model.rows.length) return day(app, model, open);
  return h('p', {class: 'soft'}, app.net.connected ? app.f.t('NoDevices') : app.net.connection === 'starting' ? '' : app.trouble().title);
}

export function jobsPage(app) {
  const {f, net, now} = app;
  const groups = jobGroups({jobs: net.jobs, devices: app.devices.map(d => d.device)});
  const nothing = net.connected ? f.t('NothingRunning') : net.connection === 'starting' ? '' : app.trouble().title + separator + app.trouble().detail;
  return pageOf(f.t('Jobs'), null,
    groups.length === 0 && h('p', {class: 'soft'}, nothing),
    groups.map(group => h('section', {class: 'card list', key: group.device ?? ''},
      h('div', {class: 'where'}, dot(group.device ? deviceColor(app, group.device) : 'waiting'),
        h('h2', {class: group.device ? 'strong mono' : 'strong'}, group.device ?? f.t('WaitingForDevice')), h('span', {class: 'soft'}, f.number(group.jobs.length))),
      group.jobs.map(job => {
        const waits = job.state === 'queued', estimates = f.estimates(job);
        return h('div', {class: 'job', key: job.id},
          h('div', null,
            h('p', {class: 'name'}, h('b', {class: 'mono'}, job.title), job.project && h('span', {class: 'soft'}, job.project)),
            line((waits ? f.waitingReason(job) : f.runningDetail(job, now)) || f.state(job.state), waits ? 'late' : 'second'),
            estimates && h('p', {class: 'soft', title: f.estimateReasons(job) || null}, estimates),
            details(app, job)),
          h('span', {class: 'second'}, waits ? f.waitingFor(job, now) : f.runningClock(job, now)),
          h('div', {class: 'actions'}, button([icon('log'), f.t('Log')], () => app.openLog(job), 'quiet'), button(f.t('CancelJob'), () => app.set({cancelling: job}), 'quiet')));
      }))));
}

const rowsPerPage = 50;

// The rows of the history: asked for a page at a time, and all again when the filter changes or a job has
// ended while the start of the list is in view.
export class History {
  constructor(app) {
    this.app = app;
    this.filter = {project: null, device: null, state: null, range: 'week'};
    this.projects = new Set();
    this.day = null;
    this.reset();
  }

  reset() { Object.assign(this, {rows: [], next: undefined, asking: null, problem: null, revision: this.app.net.revision}); }

  choose(filter) {
    Object.assign(this.filter, filter);
    this.reset();
    this.app.redraw();
  }

  load() {
    const {net, now} = this.app, {project, device, state, range} = this.filter;
    const asking = this.asking = net.jobList({project, device, state, since: rangeStart(range, now), before: this.next, limit: rowsPerPage}).then(jobs => {
      if (this.asking !== asking) return;
      for (const job of jobs) if (job.project) this.projects.add(job.project);
      Object.assign(this, {rows: this.started ? jobs : [...this.rows, ...jobs], started: false, next: jobs.length === rowsPerPage ? jobs.at(-1).id : null, problem: null});
    }, problem => {
      if (this.asking === asking) this.problem = problem;
    }).then(() => {
      if (this.asking === asking) this.asking = null;
      this.app.redraw();
    });
  }

  page() {
    const {app, filter} = this, {f, net, now} = app;
    // The old rows stay until the new ones are there.
    if (!this.asking && this.revision !== net.revision && app.scrolled < 40) {
      Object.assign(this, {revision: net.revision, next: undefined, started: true, problem: null});
    }
    if (!this.asking && !this.problem && this.next === undefined) this.load();
    const names = (seen, chosen) => [...new Set([...seen, ...(chosen ? [chosen] : [])])].sort((a, b) => a.localeCompare(b)).map(n => [n, n]);
    const devices = names(net.members.filter(d => d.roles.includes('agent')).map(d => d.name), filter.device);
    const known = names([...this.projects, ...net.jobs.map(j => j.project).filter(Boolean)], filter.project);
    const states = ['succeeded', 'failed', 'cancelled', 'timed_out', 'lost', 'running', 'queued'];
    return pageOf(f.t('Nav_History'), null,
      this.dayCard(),
      h('div', {class: 'filters'},
        choice(filter.project, [[null, f.t('Filter_AllProjects')], ...known], project => this.choose({project}), f.t('Column_Project')),
        choice(filter.device, [[null, f.t('Filter_AllDevices')], ...devices], device => this.choose({device}), f.t('Column_Device')),
        choice(filter.state, [[null, f.t('Filter_AllStates')], ...states.map(s => [s, f.state(s)])], state => this.choose({state}), f.t('Column_Status')),
        choice(filter.range, [['today', f.t('Range_Today')], ['week', f.t('Range_Week')], ['month', f.t('Range_Month')], ['all', f.t('Range_All')]], range => this.choose({range}), f.t('Column_Start'))),
      card('table', h('div', {role: 'table', 'aria-label': f.t('Nav_History')},
        h('div', {role: 'row', class: 'head'}, ['Job', 'Project', 'Device', 'Start', 'Duration', 'Status'].map(c => h('span', {role: 'columnheader'}, f.t('Column_' + c)))),
        this.rows.map(job => this.row(net.jobs.find(j => j.id === job.id) ?? job, now))),
      this.problem ? h('p', {class: 'failure', role: 'alert'}, h('span', null, f.t('LoadFailed', f.problem(this.problem))), button(f.t('Retry'), () => { this.problem = null; this.load(); }, 'quiet'))
        : this.rows.length === 0 && this.next === null && h('p', {class: 'soft'}, f.t('HistoryEmpty')),
      this.next && button(f.t('LoadMore'), () => this.more(), 'quiet more')));
  }

  more() {
    if (this.next && !this.asking && !this.problem) this.load();
  }

  row(job, now) {
    const {f} = this.app, ran = job.run ?? elapsed(job, now);
    const cell = (text, kind) => h('span', {role: 'cell'}, line(text, kind));
    return h('div', {role: 'row', key: job.id, class: this.app.state.log?.id === job.id ? 'open' : null},
      h('span', {role: 'cell'}, h('button', {type: 'button', class: 'mono', onclick: () => this.app.openLog(job)}, job.title)),
      cell(job.project, 'mono second'), cell(f.place(job), job.reused ? 'second' : 'mono second'),
      cell(job.started === null ? '–' : f.moment(job.started, now), 'second'),
      cell(ran === null ? '–' : isActive(job) ? f.clock(ran) : f.length(ran), 'second'),
      h('span', {role: 'cell', class: 'status'}, dot(colorOfState(job.state)), line(f.state(job.state))));
  }

  dayCard() {
    const {app} = this, {f, net, now} = app;
    const from = this.day ?? startOfDay(now), to = startOfDay(from, 1), today = from === startOfDay(now);
    const jobs = net.use('day ' + from, () => net.jobList({since: from - dayLength, until: today ? null : to, limit: 1000}));
    const two = n => String(n).padStart(2, '0');
    const field = at => { const d = new Date(at); return `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`; };
    const model = timeline({jobs: today ? newest(jobs.value, net.jobs) : jobs.value ?? [], devices: app.devices.map(d => d.device), from, to, now});
    return card('', h('div', {class: 'title'},
      h('h2', null, today ? f.t('Timeline_Today') : f.t('Timeline_Day', f.day(from))),
      h('span', {class: 'soft'}, f.t('Timeline_Hint')),
      h('input', {type: 'date', max: field(now), 'aria-label': f.t('Timeline_Date'), onchange: e => {
        const [y, m, d] = e.target.value.split('-').map(Number);
        // Typing 2026 passes the years 2, 20 and 202.
        if (y < 2000) return;
        const day = y ? new Date(y, m - 1, d).getTime() : startOfDay(now);
        this.day = day >= startOfDay(now) ? null : day;
        app.redraw();
      }, drawn: el => { if (document.activeElement !== el && el.value !== field(from)) el.value = field(from); }})),
    jobs.problem ? failure(app, jobs.problem) : dayChart(app, model, app.openLog));
  }
}

const mostJobs = 10_000;

export function projectsPage(app) {
  const {f, net, now} = app;
  const since = startOfDay(now, -projectDays);
  const jobs = net.use('projects ' + since, () => net.everyJob(since, mostJobs));
  const list = projects(jobs.value ?? []);
  return pageOf(f.t('Nav_Projects'), h('span', {class: 'soft'}, f.t('Projects_Period')),
    jobs.problem && failure(app, jobs.problem),
    jobs.value && list.length === 0 && h('p', {class: 'soft'}, f.t('ProjectsEmpty')),
    jobs.value?.length >= mostJobs && h('p', {class: 'soft'}, f.t('Projects_Newest', f.number(mostJobs))),
    list.map(p => {
      const longest = Math.max(...p.medians.map(m => m.time));
      return h('section', {class: 'card project', key: p.project},
        h('div', {class: 'title'}, h('h2', {class: 'strong mono'}, p.project),
          h('span', {class: 'second'}, p.share === null ? f.t('Kpi_NoJobs') : f.t('Projects_Success', f.percent(p.share * 100))),
          p.failed > 0 && h('span', {class: 'bad'}, f.t('Kpi_Failed', f.number(p.failed)))),
        h('div', {class: 'columns even'},
          h('div', null, h('h3', null, f.t('Projects_Median'), p.compared && h('span', {class: 'mono'}, p.compared)), p.medians.length === 0 && h('p', {class: 'soft'}, '–'),
            p.medians.map(m => h('div', {class: 'median', key: m.device}, line(m.device, 'mono second'),
              h('div', null, h('i', {style: {width: m.time / longest * 100 + '%', background: `var(--${deviceColor(app, m.device)})`}})),
              h('span', null, f.length(m.time), p.fastest === m.device && h('b', {class: 'good'}, f.t('Projects_Fastest')))))),
          h('div', null, h('h3', null, f.t('Projects_LastRuns')),
            p.runs.map(job => jobRow(app, job, colorOfState(job.state), f.place(job), f.moment(job.finished ?? job.created, now))))));
    }));
}
