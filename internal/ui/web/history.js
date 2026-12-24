// The history: the jobs of one day as bars, and all that ended as a table with filters and pages.
import {h} from './dom.js';
import {day} from './charts.js';
import {button, choice, empty, failure, heading, icon, line, mark, pageOf, section} from './parts.js';
import {merged} from './control.js';
import {markOfJob, pageNumbers, rangeStart, startOfDay, statesOf, timeline} from './model.js';
import {elapsed} from './read.js';

const pageSize = 15, mostRows = 1000;

export class History {
  constructor(app) {
    this.app = app;
    this.filter = {project: null, device: null, outcome: null, range: 'week'};
    this.projects = new Set();
    this.day = null;
    this.reset();
  }

  // next is the job to go on from: undefined before the first answer, null once all are here.
  reset() { Object.assign(this, {rows: [], next: undefined, number: 1, asking: null, problem: null, revision: this.app.net.revision}); }

  choose(filter) {
    Object.assign(this.filter, filter);
    this.reset();
    this.app.redraw();
  }

  get count() { return Math.max(1, Math.ceil(this.rows.length / pageSize)); }

  // Asks for the newest rows, or with then for those after the last known one, to open that page of them.
  load(then = null) {
    const {net, now} = this.app, {project, device, outcome, range} = this.filter;
    const filter = {project, device, state: statesOf(outcome), since: rangeStart(range, now), before: then && this.next, limit: mostRows};
    const asking = this.asking = net.jobList(filter).then(jobs => {
      if (this.asking !== asking) return;
      for (const job of jobs) if (job.project) this.projects.add(job.project);
      Object.assign(this, {rows: then ? [...this.rows, ...jobs] : jobs, next: jobs.length === mostRows ? jobs.at(-1).id : null, problem: null});
      this.number = Math.min(then ?? this.number, this.count);
    }, problem => {
      if (this.asking === asking) this.problem = problem;
    }).then(() => {
      if (this.asking === asking) this.asking = null;
      this.app.redraw();
    });
  }

  // Turns to a page and back to the top of the table.
  open(number) {
    if (number > this.count && this.next) {
      if (!this.asking) this.load(number);
      return;
    }
    this.number = Math.min(Math.max(number, 1), this.count);
    this.app.redraw();
    document.getElementById('filters')?.scrollIntoView();
  }

  page() {
    const {app, filter} = this, {f, net} = app;
    // A job ended. The rows stay until the new ones are there, and while somebody reads further back.
    if (this.revision !== net.revision && this.number === 1 && !this.asking) {
      this.revision = net.revision;
      this.load();
    } else if (this.next === undefined && !this.asking && !this.problem) this.load();
    const names = (seen, chosen) => [...new Set([...seen, ...(chosen ? [chosen] : [])])].sort((a, b) => a.localeCompare(b)).map(n => [n, n]);
    const pick = (name, text, options) => choice(filter[name], options, value => this.choose({[name]: value}), f.t(text));
    return pageOf('history', heading(f.t('Nav_History')), null,
      this.dayView(),
      h('div', {class: 'history'},
        h('div', {class: 'filters', id: 'filters'},
          pick('range', 'Column_Start', [['today', f.t('Range_Today')], ['threeDays', f.t('Range_ThreeDays')], ['week', f.t('Range_Week')], ['month', f.t('Range_Month')], ['all', f.t('Range_All')]]),
          pick('project', 'Column_Project', [[null, f.t('Filter_AllProjects')], ...names([...this.projects, ...net.jobs.map(j => j.project).filter(Boolean)], filter.project)]),
          pick('device', 'Column_Device', [[null, f.t('Filter_AllDevices')], ...names(net.members.map(d => d.name), filter.device)]),
          pick('outcome', 'Column_Result', [[null, f.t('Filter_AllOutcomes')], ['succeeded', f.t('Filter_Succeeded')], ['failed', f.t('Filter_Failed')], ['cancelled', f.t('Filter_Cancelled')]])),
        this.problem ? failure(app, this.problem, () => { this.problem = null; this.load(); }) : this.rows.length > 0 ? this.table() : this.next === null && empty(f.t('HistoryEmpty'), 'middle')));
  }

  table() {
    const {f} = this.app, rows = this.rows.slice((this.number - 1) * pageSize, this.number * pageSize);
    return [
      h('div', {role: 'table', class: 'table', 'aria-label': f.t('Nav_History')},
        h('div', {role: 'row', class: 'head'}, ['Job', 'Project', 'Device', 'Start', 'Duration', 'Result'].map(c => h('span', {role: 'columnheader'}, f.t('Column_' + c)))),
        rows.map(job => this.row(job))),
      (this.count > 1 || this.next) && this.pager(),
    ];
  }

  row(job) {
    const {app} = this, {f, now} = app, ran = job.run ?? elapsed(job, now);
    const cell = (text, kind = '') => h('span', {role: 'cell'}, line(text, 'soft ' + kind));
    return h('div', {role: 'row', key: job.id, title: job.error || null, 'data-open': app.state.log?.id === job.id},
      h('span', {role: 'cell'}, h('button', {type: 'button', class: 'line mono strong', onclick: () => app.openLog(job)}, job.title)),
      cell(job.project, 'mono'), cell(f.place(job), job.device ? 'mono' : ''),
      cell(job.started === null ? '–' : f.dateAndTime(job.started, now)), cell(ran === null ? '–' : f.length(ran)),
      h('span', {role: 'cell'}, mark(markOfJob(job)), line(f.state(job.state), 'soft')));
  }

  pager() {
    const {f} = this.app, {number, count} = this;
    const turn = (to, name, text, possible) => button(icon(name), () => this.open(to), 'quiet square', {disabled: !possible, title: f.t(text), 'aria-label': f.t(text)});
    return h('nav', {class: 'pager', 'aria-label': f.t('PageNumber', number)},
      h('span', {class: 'soft'}, f.pageRange(number, pageSize, this.rows.length, this.next)),
      turn(number - 1, 'left', 'PagePrevious', number > 1),
      pageNumbers(number, count).map(n => n === null ? h('span', {class: 'soft gap'}, '…')
        : button(f.number(n), () => this.open(n), 'quiet square', {'aria-label': f.t('PageNumber', n), 'aria-current': n === number ? 'page' : null})),
      turn(number + 1, 'right', 'PageNext', number < count || this.next));
  }

  dayView() {
    const {app} = this, {f, net, now} = app;
    const from = this.day ?? startOfDay(now), to = startOfDay(from, 1), today = from === startOfDay(now);
    // From a day earlier: a job that began before midnight and ran on belongs to both days.
    const jobs = net.useNext('day', 'day ' + from, () => net.jobList({since: startOfDay(from, -1), until: today ? null : to, limit: mostRows}));
    const two = n => String(n).padStart(2, '0');
    const field = at => { const d = new Date(at); return `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`; };
    const model = timeline({jobs: today ? merged(jobs.value, net.jobs) : jobs.value ?? [], devices: app.devices.map(d => d.device), from, to, now});
    return section(today ? f.t('Timeline_Today') : f.t('Timeline_Day', f.day(from)),
      h('input', {type: 'date', max: field(now), 'aria-label': f.t('Timeline_Date'), onchange: e => {
        const [y, m, d] = e.target.value.split('-').map(Number);
        // Typing 2026 passes the years 2, 20 and 202.
        if (y < 2000) return;
        const day = y ? new Date(y, m - 1, d).getTime() : startOfDay(now);
        this.day = day >= startOfDay(now) ? null : day;
        app.redraw();
      }, drawn: el => { if (document.activeElement !== el && el.value !== field(from)) el.value = field(from); }}),
      jobs.problem ? failure(app, jobs.problem) : model.rows.length > 0 ? day(app, model) : empty(f.t('RecentNone')));
  }
}
