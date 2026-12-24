import assert from 'node:assert/strict';
import test from 'node:test';
import {Net} from '../web/net.js';

const answer = (value, status = 200) => new Response(JSON.stringify(value), {status});
const net = (...answers) => {
  const asked = [];
  globalThis.fetch = async (path, options) => {
    asked.push([options.method, path, options.headers.Authorization]);
    const next = answers.length > 1 ? answers.shift() : answers[0];
    if (next instanceof Error) throw next;
    return next(path);
  };
  return Object.assign(new Net('tok', () => {}), {asked});
};
const lists = (devices, jobs) => path => answer(path.startsWith('/v1/devices') ? devices : jobs);

test('says why there is nothing new', async () => {
  for (const [said, want] of [
    [lists([{name: 'pc'}], null), 'connected'], [new TypeError('refused'), 'stopped'],
    [() => answer({code: 'session'}, 401), 'denied'],
    // The hub does not know this device any more; that is no reason to ask for a new address.
    [() => answer({code: 'unauthorized'}, 401), 'hub'], [() => new Response('<html>', {status: 502}), 'hub'],
  ]) {
    const n = net(said);
    await n.refresh();
    assert.equal(n.connection, want);
    assert.equal(n.asked[0][2], 'Bearer tok');
  }
});

test('what is known stays when the hub is away', async () => {
  const n = net(lists([{name: 'pc'}], [{id: 'j-1', state: 'running'}]));
  await n.refresh();
  globalThis.fetch = async () => answer({code: 'hub_unreachable'}, 502);
  await n.refresh();
  assert.deepEqual([n.connection, n.members.length, n.jobs.length], ['hub', 1, 1]);
});

test('events change devices in place and keep the outlook of a job', () => {
  const n = net(new Error());
  n.apply({device: {name: 'a'}});
  n.apply({device: {name: 'b'}});
  n.apply({device: {name: 'a', online: true}});
  assert.deepEqual(n.members.map(d => [d.name, d.online]), [['a', true], ['b', false]]);
  n.put({id: 'j-1', state: 'queued', created: 1, estimates: [{device: 'a'}], waiting: 'busy', waitingReason: {code: 'busy'}});
  n.apply({job: {id: 'j-1', state: 'queued', created: '2026-12-23T18:00:00Z'}});
  assert.deepEqual([n.jobs.length, n.jobs[0].estimates.length, n.jobs[0].waiting], [1, 1, 'busy']);
});

test('an event keeps the end of a job only for the same start', () => {
  const n = net(new Error()), job = {id: 'j-1', state: 'running', started: '2026-12-23T18:00:00Z'};
  const listed = {...job, estimates: [{device: 'pc'}], waiting_device: 'pc', ends: '2026-12-23T18:12:00Z', ends_late: '2026-12-23T18:20:00Z', uses: {cpus: 2}};
  n.apply({job: listed});
  n.apply({job});
  assert.deepEqual([n.jobs[0].ends, n.jobs[0].endsLate, n.jobs[0].needs.cpus], [Date.UTC(2026, 11, 23, 18, 12), Date.UTC(2026, 11, 23, 18, 20), 2]);
  n.apply({job: {...job, started: '2026-12-23T18:05:00Z'}});
  assert.deepEqual([n.jobs[0].ends, n.jobs[0].endsLate, n.jobs[0].needs.cpus], [null, null, 2]);
  n.apply({job: {id: 'j-2', state: 'queued', waiting: 'busy', waiting_reason: {code: 'busy'}, waiting_device: 'pc', estimates: [{device: 'pc'}]}});
  n.apply({job: {id: 'j-2', state: 'queued'}});
  assert.equal(n.jobs.find(j => j.id === 'j-2').waitingDevice, 'pc');
});

test('long lists come in pages', async () => {
  const all = Array.from({length: 2500}, (_, i) => ({id: 'j-' + i}));
  const n = net(path => {
    const query = new URL(path, 'http://x').searchParams, from = query.has('before') ? all.findIndex(j => j.id === query.get('before')) + 1 : 0;
    assert.equal(query.get('since'), '2026-12-01T00:00:00.000Z');
    return answer(all.slice(from, from + Number(query.get('limit'))));
  });
  const jobs = await n.everyJob(Date.UTC(2026, 11, 1), 10_000);
  assert.deepEqual([jobs.length, jobs.at(-1).id, n.asked.length], [2500, 'j-2499', 3]);
  assert.equal((await n.everyJob(Date.UTC(2026, 11, 1), 1500)).length, 1500);
});

test('an answer is asked for once, and again when it is outdated', async () => {
  const n = net(new Error());
  let asked = 0;
  const load = async () => { if (++asked === 2) throw new Error('away'); return asked; };
  const settled = () => new Promise(done => setImmediate(done));
  n.use('a', load);
  n.use('a', load);
  await settled();
  assert.deepEqual([asked, n.use('a', load).value], [1, 1]);
  n.retry();
  n.use('a', load);
  await settled();
  // The old value stays beside the problem.
  assert.deepEqual([asked, n.use('a', load).value, n.use('a', load).problem.message], [2, 1, 'away']);
});

test('a log arrives whole, wherever it is cut', async () => {
  const bytes = new TextEncoder().encode('grün ✓\n');
  const body = new ReadableStream({start(c) { for (const b of bytes) c.enqueue(Uint8Array.of(b)); c.close(); }});
  const n = net(() => new Response(body));
  let text = '';
  await n.log('j-1', undefined, piece => { text += piece; });
  assert.equal(text, 'grün ✓\n');
});

test('everything is counted year by year, back to one without a job', async () => {
  const year = (...totals) => () => answer({bucket: 'day', buckets: [], totals});
  const n = net(year({key: 'pc', jobs: 2, compute: '1m'}), year({key: 'pc', jobs: 1, compute: '30s'}), year());
  const all = await n.statsOf('all', Date.now());
  assert.deepEqual([all.totals[0].jobs, all.totals[0].compute, n.asked.length], [3, 90, 3]);
  const [from, to] = [0, 1].map(i => new URL(n.asked[i][1], 'http://hub').searchParams);
  assert.equal(from.get('from'), to.get('to'));
  await n.statsOf('week', Date.now());
  assert.equal(n.asked.length, 4);
});

test('an answer stays until the next one is there', async () => {
  const n = net(), ask = (key, value) => n.useNext('page', key, async () => value);
  ask('a', 1);
  await null;
  assert.equal(ask('a', 1).value, 1);
  assert.equal(ask('b', 2).value, 1);
  await null;
  assert.equal(ask('b', 2).value, 2);
});
