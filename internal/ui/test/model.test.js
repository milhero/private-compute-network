import assert from 'node:assert/strict';
import test from 'node:test';
import {colorOf, jobGroups, median, overview, periodRange, projects, show, sidebar, sixDigits, startOfDay, tidyLog, timeline} from '../web/model.js';
import {readDevice, readJob} from '../web/read.js';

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
