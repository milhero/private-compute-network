import assert from 'node:assert/strict';
import test from 'node:test';
import {colorOf, curves, jobGroups, joined, median, overview, periodRange, projects, rangeStart, show, sidebar, sixDigits, startOfDay, statistics, tidyLog, timeline} from '../web/model.js';
import {readDevice, readJob, readMeasured} from '../web/read.js';

// Run with TZ=Europe/Berlin, where the clocks change on 28 March and 31 October 2027.
const at = text => Date.parse(text), hour = 3_600_000;
const now = at('2026-12-23T19:24:00+01:00');
let made = 0;

function job(state, device, {name = 'test', project = 'shop', started, finished, created, run, forecast} = {}) {
  const iso = minutes => minutes === undefined ? undefined : new Date(now + minutes * 60_000).toISOString();
  return readJob({
    id: 'j-' + ++made, state, device, spec: {name, project}, created: iso(created ?? started ?? -1), started: iso(started), finished: iso(finished),
    forecast: forecast && forecast + 'm', timings: run && {run: run + 'm'},
  });
}
const device = (name, more = {}) => readDevice({name, roles: ['agent'], online: true, last_seen: '2026-12-23T18:20:00Z', ...more});

test('today is compared with yesterday up to the same time', () => {
  const r = periodRange('today', now);
  assert.deepEqual([r.from, r.to, r.bucket], [at('2026-12-23T00:00+01:00'), at('2026-12-24T00:00+01:00'), 'hour']);
  assert.deepEqual([r.previousFrom, r.previousTo], [at('2026-12-22T00:00+01:00'), at('2026-12-22T19:24+01:00')]);
});

test('weeks start on Monday, also seen from a Sunday', () => {
  for (const day of ['2026-12-21', '2026-12-23', '2026-12-27']) {
    const r = periodRange('week', at(day + 'T12:00+01:00'));
    assert.deepEqual([r.from, r.to], [at('2026-12-21T00:00+01:00'), at('2026-12-28T00:00+01:00')], day);
  }
});

test('a month is compared no further than its start', () => {
  const r = periodRange('month', at('2027-03-31T12:00+02:00'));
  assert.equal(r.from, at('2027-03-01T00:00+01:00'));
  assert.deepEqual([r.previousFrom, r.previousTo], [at('2027-02-01T00:00+01:00'), r.from]);
});

test('days keep their length when the clocks change', () => {
  assert.equal(startOfDay(at('2027-03-28T12:00+02:00'), 1) - startOfDay(at('2027-03-28T12:00+02:00')), 23 * hour);
  assert.equal(startOfDay(at('2027-10-31T12:00+01:00'), 1) - startOfDay(at('2027-10-31T12:00+01:00')), 25 * hour);
});

test('the overview', () => {
  const stats = totals => ({bucket: 'hour', to: at('2026-12-24T00:00+01:00'), totals, saved: -5, buckets: [
    {start: now - hour, rows: [{key: 'pc', compute: 60}, {key: 'mac', compute: 0}]}, {start: now - 1000, rows: []}]});
  const m = overview({
    current: stats([{key: 'mac', jobs: 1, succeeded: 1, failed: 0, compute: 10}, {key: 'pc', jobs: 4, succeeded: 2, failed: 1, compute: 60}]),
    previous: stats([{key: 'pc', jobs: 7, succeeded: 7, failed: 0, compute: 1}]), now,
    jobs: [job('running', 'pc', {started: -3, forecast: 2}), job('running', 'mac', {started: -5}), job('queued', null, {created: -1}), job('queued', null, {created: -9}), job('succeeded', 'pc', {started: -30, finished: -20})],
  });
  assert.deepEqual([m.count, m.delta, m.counted, m.compute, m.saved, m.waiting], [5, -2, 4, 70, 0, 2]);
  assert.deepEqual(m.computeBy.map(d => d.device), ['pc', 'mac']);
  assert.deepEqual(m.running.map(r => [r.job.device, r.share, r.over]), [['mac', null, false], ['pc', 1, true]]);
  assert.ok(m.next[0].created < m.next[1].created);
  assert.deepEqual(m.chart.bars.map(b => [b.segments.length, b.total, b.now]), [[1, 60, false], [0, 0, true]]);
  assert.equal(m.recent.length, 1);
});

test('an overview of nothing', () => {
  const m = overview({current: undefined, previous: undefined, jobs: [], now});
  assert.deepEqual([m.count, m.delta, m.chart.max, m.running, m.recent], [0, 0, 0, [], []]);
});

test('this device comes first, those away last', () => {
  const devices = [device('new', {online: false, last_seen: null}), device('away', {online: false}), device('B'), device('a', {paused: 'after_job'}), device('mine', {blocked: 'gaming'}), device('shell', {roles: ['client']})];
  const rows = sidebar({devices, self: 'mine', load: {a: [{at: now - 90_000, cpu: 140}, {at: now - 2 * hour, cpu: 5}], new: [{at: now - 90_000, cpu: 1}]}, now});
  assert.deepEqual(rows.map(r => [r.device.name, r.show]), [['mine', 'blocked'], ['a', 'paused'], ['B', 'ready'], ['away', 'offline'], ['new', 'new']]);
  assert.deepEqual(rows[1].curve.filter(v => v !== null), [100]);
  assert.equal(rows[1].curve[58], 100);
  assert.deepEqual([rows[3].load, rows[4].curve.every(v => v === null)], [null, true]);
  assert.equal(show(device('x', {running: ['j-1'], paused: 'now'})), 'computing');
});

test('colors', () => {
  const devices = [device('pc', {color: 'pink'}), device('mac', {color: 'plaid'})];
  assert.equal(colorOf(devices, 'pc'), 'pink');
  assert.equal(colorOf(devices, 'mac'), colorOf([], 'mac'));
  assert.ok(colorOf([], null));
});

test('the day spans at least six hours and ends on a full one', () => {
  const from = startOfDay(now), to = startOfDay(now, 1);
  const m = timeline({jobs: [job('succeeded', 'pc', {started: -60, finished: -50}), job('running', 'pc', {started: -4, forecast: 60}), job('queued', null)], devices: [device('pc'), device('mac')], from, to, now});
  assert.deepEqual([m.start, m.end, m.now], [at('2026-12-23T15:00+01:00'), at('2026-12-23T21:00+01:00'), now]);
  assert.deepEqual(m.rows.map(r => [r.device, r.bars.length]), [['pc', 2], ['mac', 0]]);
  assert.deepEqual([m.rows[0].bars[0].due, m.rows[0].bars[1].due], [null, now + 56 * 60_000]);
  assert.equal(m.ticks.length, 7);
});

test('a job over midnight is cut at the day', () => {
  const from = startOfDay(now), to = startOfDay(now, 1);
  const m = timeline({jobs: [job('succeeded', 'gone', {started: -24 * 60, finished: -18 * 60})], devices: [], from, to, now});
  assert.deepEqual([m.rows[0].device, m.rows[0].bars[0].start, m.start], ['gone', from, from]);
});

test('the hour that comes twice has two marks', () => {
  const from = at('2027-10-31T00:00+02:00');
  const m = timeline({jobs: [], devices: [device('pc')], from, to: startOfDay(from, 1), now: at('2027-10-31T03:30+01:00')});
  assert.deepEqual([m.start, m.end, m.end - m.start], [from, at('2027-10-31T05:00+01:00'), 6 * hour]);
  assert.deepEqual(m.ticks.map(t => new Date(t).getHours()), [0, 1, 2, 2, 3, 4, 5]);
});

test('jobs by device, those waiting last', () => {
  const groups = jobGroups({jobs: [job('running', 'gone', {started: -1}), job('assigned', 'pc'), job('running', 'pc', {started: -2}), job('queued', null, {created: -2}), job('queued', null, {created: -5}), job('failed', 'pc')], devices: [device('mac'), device('pc')]});
  assert.deepEqual(groups.map(g => [g.device, g.jobs.map(j => j.state)]), [['pc', ['running', 'assigned']], ['gone', ['running']], [null, ['queued', 'queued']]]);
  assert.ok(groups[2].jobs[0].created < groups[2].jobs[1].created);
});

test('only runs of the same job are compared', () => {
  const ran = (device, name, run) => job('succeeded', device, {name, started: -100, finished: -90, run});
  const [p, other] = projects([
    ran('pc', 'test', 8), ran('pc', 'test', 12), ran('laptop', 'test', 20),
    ran('laptop', 'lint', 1), ran('laptop', 'lint', 1), ran('laptop', 'lint', 1), ran('laptop', 'lint', 1),
    job('failed', 'pc', {started: -5, finished: -4}), job('cancelled', 'pc', {started: -3, finished: -2}), job('queued', null, {project: 'api', created: -99}),
  ]);
  assert.deepEqual([p.project, p.compared, p.fastest, p.succeeded, p.failed], ['shop', 'test', 'pc', 7, 1]);
  assert.deepEqual(p.medians, [{device: 'pc', time: 600}, {device: 'laptop', time: 1200}]);
  assert.deepEqual([p.runs.length, p.runs[0].state], [5, 'cancelled']);
  assert.deepEqual([other.compared, other.medians, other.share, other.fastest], [null, [], null, null]);
});

const row = (key, jobs, compute, failed = 0) => ({key, jobs, compute, failed, succeeded: jobs - failed});
// An answer with a bucket for each day up to today; days maps how long ago one was to its rows.
function byDay(count, days) {
  const buckets = Array.from({length: count}, (_, i) => ({start: startOfDay(now, i + 1 - count), rows: days[count - 1 - i] ?? []}));
  return joined([{bucket: 'day', to: startOfDay(now, 1), buckets, totals: Object.values(days).flat(), saved: 0}]);
}
const counted = (range, stats, members = []) => statistics({range, devices: stats, projects: {totals: [], buckets: []}, members, now});

test('ranges have today in them', () => {
  assert.deepEqual(['today', 'threeDays', 'week', 'all'].map(r => rangeStart(r, now)), [startOfDay(now), startOfDay(now, -2), startOfDay(now, -6), null]);
});

test('the statistics', () => {
  const members = [device('pc'), device('mac'), device('idle'), device('shell', {roles: ['client']})];
  const m = counted('week', byDay(7, {0: [row('pc', 2, 60, 1)], 3: [row('pc', 1, 240), row('mac', 3, 100)], 5: [row('shell', 1, 0)]}), members);
  assert.deepEqual([m.count, m.compute, m.succeeded, m.failed, m.days, m.activeDays, m.since], [7, 400, 6, 1, 7, 3, null]);
  assert.deepEqual([m.busiest.start, m.busiest.total], [startOfDay(now, -3), 340]);
  assert.deepEqual(m.devices.map(d => [d.name, d.jobs, d.share, d.activeDays]), [['pc', 3, 0.75, 2], ['mac', 3, 0.25, 1], ['idle', 0, 0, 0]]);
  assert.deepEqual([m.chart.unit, m.chart.max, m.chart.bars.map(b => b.now)], ['weekday', 340, [false, false, false, false, false, false, true]]);
});

test('everything begins with the first job', () => {
  const m = counted('all', byDay(365, {9: [row('pc', 1, 60)], 0: [row('pc', 1, 60)]}));
  assert.deepEqual([m.days, m.activeDays, m.since, m.chart.unit, m.chart.bars.length], [10, 2, startOfDay(now, -9), 'day', 10]);
  const nothing = counted('all', byDay(365, {}));
  assert.deepEqual([nothing.days, nothing.since, nothing.busiest, nothing.chart.max, nothing.chart.bars], [0, null, null, 0, []]);
});

test('a long history is shown in weeks, a longer one in months', () => {
  // 23 December 2026 is a Wednesday.
  const weeks = counted('all', byDay(365, {40: [row('pc', 1, 5)], 2: [row('pc', 1, 60)], 1: [row('mac', 1, 10)], 0: [row('pc', 1, 7)]})).chart;
  assert.deepEqual([weeks.unit, weeks.bars.length, weeks.max], ['week', 7, 77]);
  assert.deepEqual([weeks.bars.at(-1).start, weeks.bars.at(-1).now, weeks.bars.at(-1).segments], [startOfDay(now, -2), true, [{device: 'mac', time: 10}, {device: 'pc', time: 67}]]);
  const months = counted('all', byDay(365, {300: [row('pc', 1, 5)], 0: [row('pc', 1, 7)]})).chart;
  assert.deepEqual([months.unit, months.bars.length, months.bars[1].start], ['month', 11, at('2026-03-01T00:00+01:00')]);
});

test('answers in a row are one', () => {
  const m = joined([{buckets: [1], totals: [row('pc', 1, 5)], saved: 3}, {buckets: [2], totals: [row('mac', 1, 1), row('pc', 2, 6, 1)], saved: -1, to: 9}]);
  assert.deepEqual(m, {buckets: [1, 2], totals: [row('pc', 3, 11, 1), row('mac', 1, 1)], saved: 2, to: 9});
});

test('the curves of a device', () => {
  const {points} = readMeasured({points: [
    {at: new Date(now - 5 * 60_000).toISOString(), values: {cpu_percent: [1, 10, 10], mem_free: [2, 25, 30]}},
    {at: new Date(now - 4 * 60_000).toISOString(), values: {cpu_percent: [3, 50, 90]}},
    {at: new Date(now - 26 * hour).toISOString(), values: {cpu_percent: [1, 99, 99], gpu_percent: [1, 99, 99]}},
  ]});
  const pc = device('pc', {load: {mem_total: 100, mem_free: 25}});
  const day = curves({points, device: pc, span: 'day', now});
  assert.deepEqual(day.load.map(l => [l.name, l.points.length, l.points.at(-1), l.points.at(-2)]), [['cpu_percent', 144, 50, 10], ['memory', 144, null, 75]]);
  assert.deepEqual([day.heat, day.end], [[], at('2026-12-23T19:30+01:00')]);
  assert.deepEqual(day.ticks.map(t => new Date(t).getHours()), [21, 0, 3, 6, 9, 12, 15, 18]);
  const first = curves({points, device: pc, span: 'hour', now});
  assert.deepEqual([first.load[0].points.slice(-6), first.ticks.length], [[10, 50, null, null, null, null], 6]);
  assert.equal(curves({points: [], device: pc, span: 'week', now}).ticks.length, 7);
});

test('median', () => assert.deepEqual([[], [3], [4, 1], [9, 1, 2]].map(median), [0, 3, 2.5, 2]));

test('logs lose colors and lines that were drawn over', () => {
  assert.equal(tidyLog('\x1b[32mok\x1b[0m\r\n10 %\r50 %\r100 %\ndone\x1b]0;title\x07', 99), 'ok\n100 %\ndone');
  assert.equal(tidyLog('working\r', 99), 'working\r');
  assert.equal(tidyLog('first line\nsecond\nthird', 13), 'second\nthird');
  assert.equal(tidyLog('x'.repeat(50), 13).length, 13);
});

test('the number a new device shows', () => {
  assert.deepEqual(['123 456', ' 123456\n', '12345', '1234567', '12a456', ''].map(sixDigits), ['123456', '123456', null, null, null, null]);
});
