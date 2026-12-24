// The statistics: how much the devices did today, in the last days or ever, over time and by device, and
// each project with how often it succeeds and where it runs fastest.
import {h} from './dom.js';
import {bars} from './charts.js';
import {button, empty, failure, figures, heading, icon, jobRow, line, pageOf, section, segments} from './parts.js';
import {projects, ranges, rangeStart, startOfDay, statistics} from './model.js';
import {separator} from './format.js';

const mostDevices = 8, mostJobs = 10_000;

export function statisticsPage(app) {
  const {f, net, state, now} = app, {range} = state;
  const known = net.useNext('statistics', `statistics ${range} ${startOfDay(now)}`, async () => {
    const [stats, jobs] = await Promise.all([net.statsOf(range, now), net.everyJob(rangeStart(range, now), mostJobs)]);
    return {range, stats, jobs};
  });
  const title = f.t('Nav_Statistics'), model = known.value && statistics({...known.value, members: net.members, now});
  return pageOf('statistics', heading(title), segments(range, Object.entries(ranges).map(([name, days]) => [name, f.range(days)]), range => app.set({range}), title),
    known.problem ? failure(app, known.problem) : model && [
      figures(f.statisticsFigures(model)),
      section(f.statisticsTitle(model), h('span', {class: 'soft'}, f.busiest(model)), bars(app, model.chart)),
      section(f.t('Stats_DeviceTime'), null, usage(app, model)),
      section(f.t('Device_Projects'), null, projectTable(app, known.value)),
    ]);
}

const bar = share => h('i', {class: 'bar', style: {width: Math.max(0.5, share * 100) + '%'}});

function usage(app, {range, days, devices}) {
  const {f} = app, most = Math.max(...devices.map(d => d.share)), more = devices.length - mostDevices;
  if (devices.length === 0) return empty(f.t('Kpi_NoJobs'));
  return h('div', {class: 'usages'}, devices.slice(0, mostDevices).map(d => {
    const said = d.jobs > 0 ? [f.length(d.compute), f.jobCount(d.jobs), f.percent(d.share * 100)].join(separator) : f.t('Stats_Unused');
    const content = [line(d.name, d.jobs > 0 ? 'mono' : 'mono soft'), h('span', null, d.share > 0 && bar(d.share / most)), h('span', {class: 'soft', title: d.jobs > 0 ? f.used(d, days) || null : null}, said)];
    // Without a run there is nothing in the history to show.
    return d.jobs === 0 ? h('div', {class: 'usage', key: d.name}, content)
      : h('button', {type: 'button', class: 'usage row', key: d.name, title: f.t('Stats_ShowRuns'), onclick: () => app.showRuns({device: d.name, range})}, content);
  }), more > 0 && h('p', {class: 'soft'}, f.more(more)));
}

function projectTable(app, {range, jobs}) {
  const {f, state, now} = app, list = projects(jobs);
  if (list.length === 0) return empty(f.t('Stats_ProjectsEmpty'));
  const toggle = name => {
    if (!state.projects.delete(name)) state.projects.add(name);
    app.redraw();
  };
  return h('div', {class: 'projects'},
    h('div', {class: 'head'}, h('span'), ['Column_Project', 'Stats_Runs', 'Stats_Success', 'Stats_Typical', 'Stats_Fastest', 'Stats_LastRun'].map(c => h('span', null, f.t(c)))),
    list.map(p => {
      const open = state.projects.has(p.project);
      return h('div', {class: 'project', key: p.project},
        h('button', {type: 'button', class: 'row', 'aria-expanded': String(open), onclick: () => toggle(p.project)},
          icon('right'), line(p.project, 'mono strong'), line(f.number(p.count), 'soft'),
          line(p.share === null ? '–' : f.percent(p.share * 100), 'soft', p.failed > 0 ? f.t('Kpi_Failed', f.number(p.failed)) : null),
          line(p.typical === null ? '–' : f.length(p.typical), 'soft', p.compared), line(p.fastest ?? '–', p.fastest ? 'mono soft' : 'soft'), line(f.dateAndTime(p.last, now), 'soft')),
        open && projectDetails(app, p, range));
    }),
    // More runs than are asked for: say that the figures come from the newest ones.
    jobs.length >= mostJobs && h('p', {class: 'soft'}, f.t('Projects_Newest', f.number(mostJobs))));
}

// Under an open project: how long its most compared job takes on each device, and its last runs.
function projectDetails(app, p, range) {
  const {f, now} = app, longest = Math.max(...p.medians.map(m => m.time));
  return h('div', {class: 'columns'},
    h('div', null, h('h3', null, f.t('Projects_Median'), p.compared && h('span', {class: 'mono'}, p.compared)), p.medians.length === 0 && h('p', {class: 'soft'}, '–'),
      p.medians.map(m => h('div', {class: 'median', key: m.device}, line(m.device, p.fastest === m.device ? 'mono strong' : 'mono'), h('span', null, bar(m.time / longest)), h('span', {class: 'soft'}, f.length(m.time))))),
    h('div', null, h('h3', null, f.t('Projects_LastRuns')),
      p.runs.map(job => jobRow(app, job, f.place(job), job.finished === null ? '' : f.dateAndTime(job.finished, now))),
      button(f.t('Stats_ShowRuns'), () => app.showRuns({project: p.project, range}), 'quiet outdented')));
}
