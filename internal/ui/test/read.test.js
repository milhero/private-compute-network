import assert from 'node:assert/strict';
import test from 'node:test';
import {elapsed, readDevice, readJob, readMeasured, runsJobs, seconds, time} from '../web/read.js';

test('durations as Go writes them', () => {
  for (const [text, want] of [['1h30m5.5s', 5405.5], ['250ms', 0.25], ['1.5µs', 1.5e-6], ['-2m', -120], ['0s', 0], [undefined, 0], [5, 0]]) {
    assert.ok(Math.abs(seconds(text) - want) < 1e-12, text);
  }
});

test('times', () => {
  assert.equal(time('2026-12-23T18:00:00.123456789Z'), Date.UTC(2026, 11, 23, 18, 0, 0, 123));
  assert.equal(time(undefined), null);
  assert.equal(time('soon'), null);
});

test('a job with next to nothing in it', () => {
  const job = readJob({id: 'j-1'});
  assert.equal(job.title, 'j-1');
  assert.deepEqual([job.device, job.started, job.run, job.forecast, job.estimates], [null, null, null, null, []]);
});

test('a job', () => {
  const job = readJob({
    id: 'j-1', state: 'running', device: 'pc', started: '2026-12-23T18:00:00Z', forecast: '2m',
    spec: {name: 'test', project: 'shop', shards: 3, shard: 2, timeout: '30m'},
    estimates: [{device: 'mac', eligible: true, finish: '4m', busy: true, wait: '1m'}],
  });
  assert.deepEqual([job.name, job.title, job.project, job.forecast, job.timeout], ['test', 'test 2/3', 'shop', 120, 1800]);
  assert.deepEqual([job.estimates[0].finish, job.estimates[0].wait, job.estimates[0].wake], [240, 60, null]);
  assert.equal(elapsed(job, job.started + 5000), 5);
  assert.equal(elapsed(job, job.started - 5000), 0);
});

test('a job that took an earlier result never ran', () => {
  const at = '2026-12-23T18:00:00Z';
  assert.equal(elapsed(readJob({id: 'j-1', state: 'succeeded', started: at, finished: at, reused: 'j-0'}), 0), null);
});

test('a device in WSL has the memory of Windows', () => {
  assert.deepEqual(readDevice({name: 'pc', load: {mem_free: 1, mem_total: 2, host_mem_free: 3, host_mem_total: 4}}).memory, {free: 3, total: 4, sensor: 'host_mem_free'});
  assert.deepEqual(readDevice({name: 'mac', load: {mem_free: 1, mem_total: 2}}).memory, {free: 1, total: 2, sensor: 'mem_free'});
  assert.deepEqual(readDevice({name: 'new'}).memory.total, 0);
});

test('measurements', () => {
  const m = readMeasured({points: [{at: '2026-12-23T18:00:00Z', values: {cpu_temp: [2, 41.5, 44]}}], influences: [{sensor: 'cpu_temp', effect: 0.2}]});
  assert.deepEqual(m.points[0].values.cpu_temp, {samples: 2, mean: 41.5});
  assert.deepEqual(m.influences, [{sensor: 'cpu_temp', effect: 0.2, mean: 0, spread: 0}]);
  assert.deepEqual(readMeasured({}), {points: [], slowdown: 0, runs: 0, influences: []});
});

test('only machines that run jobs are devices to look at', () => {
  assert.deepEqual([['agent', 'client'], ['client'], ['observer'], undefined].map(roles => runsJobs(readDevice({name: 'a', roles}))), [true, false, false, true]);
});
