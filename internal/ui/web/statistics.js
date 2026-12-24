// The statistics: how much the devices did today, in the last days or ever, over time and by device and
// project.
import {h} from './dom.js';
import {bars, legend} from './charts.js';
import {card, deviceColor, failure, figures, line, pageOf, segments} from './parts.js';
import {ranges, startOfDay, statistics} from './model.js';
import {separator} from './format.js';

export function statisticsPage(app) {
  const {f, net, state, now} = app, {range} = state;
  const known = net.useNext('statistics', `statistics ${range} ${startOfDay(now)}`, async () => {
    const [devices, projects] = await Promise.all(['device', 'project'].map(group => net.statsOf(range, group, now)));
    return {range, devices, projects};
  });
  const model = known.value && statistics({...known.value, members: net.members, now});
  const title = f.t('Nav_Statistics');
  return pageOf(title, segments(range, Object.entries(ranges).map(([name, days]) => [name, f.range(days)]), range => app.set({range}), title),
    known.problem ? failure(app, known.problem) : model && [
      figures(f.statisticsFigures(model)),
      card('', h('div', {class: 'title'}, h('h2', null, f.statisticsTitle(model)), line(f.busiest(model), 'soft'), legend(app, model.chart)), bars(app, model.chart)),
      h('div', {class: 'columns even'},
        card('', h('h2', null, f.t('Devices')), usage(app, model, model.devices, row => deviceColor(app, row.name), row => ({device: row.name}))),
        card('', h('h2', null, f.t('Nav_Projects')), usage(app, model, model.projects, () => 'text-secondary', row => ({project: row.name})))),
    ]);
}

const most = 8;

function usage(app, {range, days}, rows, color, filter) {
  const {f} = app;
  if (rows.length === 0) return h('p', {class: 'soft'}, f.t('Kpi_NoJobs'));
  const shown = rows.slice(0, most).map(row => {
    const content = [
      h('span', {class: 'name'}, h('b', {class: 'mono'}, row.name), line(f.used(row, days), 'soft')),
      h('span', null, row.jobs > 0 && f.jobCount(row.jobs) + separator + f.length(row.compute)),
      h('div', {class: 'track'}, h('i', {style: {width: row.share * 100 + '%', background: `var(--${color(row)})`}})),
      h('span', {class: 'soft'}, f.percent(row.share * 100)),
    ];
    // Without a run there is nothing in the history to show.
    if (row.jobs === 0) return h('div', {class: 'usage', key: row.name}, content);
    return h('button', {type: 'button', class: 'usage', key: row.name, title: f.t('Stats_ShowRuns'), onclick: () => app.showRuns({...filter(row), range})}, content);
  });
  const more = rows.length - most;
  return [shown, more > 0 && h('p', {class: 'soft'}, more === 1 ? f.t('OneMore') : f.t('More', more))];
}
