import assert from 'node:assert/strict';
import test from 'node:test';
import {allowed, assignment, extensionTimes, isStuck, nextTime, overview, progress} from '../web/control.js';
import {Format} from '../web/format.js';
import {sidebar} from '../web/model.js';
import {Problem} from '../web/net.js';
import {texts} from '../web/texts.js';
import {at, device, free, job, now, out} from './make.js';

// Run with TZ=Europe/Berlin.
const de = new Format(texts.de, 'de-DE'), en = new Format(texts.en, 'en-US');
const members = [device('vps'), device('mac'), device('pc')];
const listed = (devices = members) => sidebar({devices, self: 'pc'});
const page = (jobs, {earlier = [], complete = true, settled = []} = {}) =>
  overview({jobs, earlier, complete, devices: listed(), settled: new Set(settled), updated: now, now});

test('a quiet network is fine', () => {
  const m = page([]);
  assert.deepEqual([m.situation, m.running, m.waiting], ['fine', 0, 0]);
  assert.deepEqual([de.headline(m), de.summary(m)], ['Alles in Ordnung', 'Gerade rechnet nichts.']);
  assert.deepEqual(m.devices.map(d => d.device.name), ['pc', 'mac', 'vps']);
});

test('the summary counts what runs, waits and is done', () => {
  const jobs = [job('running', 'pc', {started: -3}), job('running', 'mac', {started: -2}), job('queued', null)];
  const earlier = [
    job('succeeded', 'pc', {started: -60, finished: -50}),
    // Started yesterday, done today; and one from yesterday.
    job('succeeded', 'pc', {started: -20 * 60, finished: -10 * 60}), job('succeeded', 'pc', {started: -30 * 60, finished: -25 * 60}),
  ];
  assert.equal(de.summary(page(jobs, {earlier})), '2 Jobs rechnen, 1 wartet. Heute 2 fertig.');
  assert.equal(en.summary(page(jobs, {earlier})), '2 jobs are computing, 1 is waiting. 2 done today.');
  // Without all of today's jobs the count would be wrong.
  assert.equal(de.summary(page(jobs, {earlier, complete: false})), '2 Jobs rechnen, 1 wartet.');
  assert.equal(de.summary(page([job('queued', null)])), '1 Job wartet.');
});

test('a failed job stays until it is settled', () => {
  const failed = job('failed', 'pc', {id: 'f', started: -30, finished: -20, exit_code: 2});
  const m = page([], {earlier: [failed]});
  assert.deepEqual([m.situation, de.headline(m)], ['failed', '1 Job ist fehlgeschlagen']);
  assert.equal(de.failureDetail(failed, now), 'Fehlgeschlagen auf pc · vor 20 Min. · Exit-Code 2');
  assert.equal(de.failureDetail({...failed, exitCode: 137}, now), 'Fehlgeschlagen auf pc · vor 20 Min. · vermutlich zu wenig Speicher'); // stopped by force
  assert.equal(page([], {earlier: [failed], settled: ['f']}).failures.length, 0);
  assert.equal(page([], {earlier: [job('failed', 'pc', {started: -26 * 60, finished: -25 * 60})]}).failures.length, 0);
});

test('a later run settles a failure', () => {
  const failed = job('failed', 'pc', {started: -30, finished: -20});
  for (const [state, open] of [['succeeded', 0], ['running', 0], ['queued', 0], ['cancelled', 1], ['failed', 1]]) {
    const ended = !['running', 'queued'].includes(state);
    assert.equal(page([failed, job(state, 'pc', {started: -10, finished: ended ? -5 : undefined})]).failures.length, open, state);
  }
  // Another job of the project says nothing about this one.
  assert.equal(page([failed, job('succeeded', 'pc', {name: 'lint', started: -10, finished: -5})]).failures.length, 1);
});

test('a running job shows its progress from the forecast', () => {
  const running = forecast => job('running', 'pc', {started: -10, forecast});
  const [r] = page([running(16)]).devices[0].jobs;
  assert.deepEqual([r.share, r.left, r.over], [0.625, 360, false]);
  assert.equal(de.doneBy(now + r.left * 1000, now), 'fertig gegen 19:30');
  const late = progress(running(5), now);
  assert.deepEqual([late.share, late.left, late.over], [1, null, true]);
  assert.equal(progress(running(), now).share, null);
});

test('the queue has the order of the hub', () => {
  const {queue} = page([
    job('queued', null, {id: 'late', created: -5}), job('queued', null, {id: 'early', created: -9, estimates: [free('pc', 12), free('mac', 5)]}),
    job('queued', null, {id: 'first', created: -1, placement: {first: true}}),
  ]);
  assert.deepEqual(queue.map(q => [q.job.id, q.number]), [['first', 1], ['early', 2], ['late', 3]]);
  assert.deepEqual([queue[1].finish, queue[2].finish], [now + 5 * 60_000, null]);
  assert.deepEqual([de.placementNote(queue[0].job), de.placementNote(queue[1].job), de.doneBy(queue[2].finish, now)], ['vorgezogen', '', '']);
});

test('a job that fits no device is stuck', () => {
  const waits = (estimates, more) => job('queued', null, {estimates, ...more});
  const m = page([waits([out('pc', 'no_gpu'), out('mac', 'no_gpu')])]);
  assert.deepEqual([m.situation, de.headline(m)], ['stuck', '1 Job kann nirgends laufen']);
  assert.equal(de.queueReason(m.queue[0]), 'Kann nirgends laufen: Keine Grafikkarte');
  const mixed = {stuck: true, job: waits([out('pc', 'no_gpu'), out('mac', 'arch')])};
  assert.match(de.queueReason(mixed), /^Kann nirgends laufen: pc: Keine Grafikkarte, mac: /);

  // A device that is only paused, or could be forced, will take it one day.
  assert.equal(isStuck(waits([out('pc', 'no_gpu'), out('mac', 'paused')])), false);
  assert.equal(isStuck(waits([out('pc', 'avoided', {can_force: true})])), false);
  assert.equal(isStuck(waits([])), false);
  assert.equal(isStuck(waits([], {waiting_reason: {code: 'no_device'}})), true);
  // Bound to one device, only that one counts.
  assert.equal(isStuck(waits([free('pc', 3), out('mac', 'no_gpu')], {placement: {device: 'mac'}})), true);
});

const assign = (...estimates) => assignment(job('queued', null, {estimates}), listed());
const status = option => de.deviceStatus(members.find(d => d.name === option.device), [], now);

test('each device tells when it would be done', () => {
  const m = assign(free('vps', 14), free('pc', 5, 3), out('mac', 'no_gpu'));
  assert.deepEqual(m.options.map(o => [o.device, o.kind, o.canForce]), [['pc', 'busy', true], ['mac', 'impossible', false], ['vps', 'free', false]]);
  assert.deepEqual(m.options.map(o => de.assignDetail(o, status(o))), ['frei in 3 Min. · fertig in 5 Min.', 'Keine Grafikkarte', 'frei · fertig in 14 Min.']);
  assert.equal(de.automaticDetail(m), 'zurzeit pc, fertig in 5 Min.');
});

test('the button says what happens, and a line below what it costs', () => {
  const m = assign(free('pc', 5, 3), {...free('mac', 6), wake: '1m'}, out('vps', 'paused', {can_force: true}));
  const [pc, mac, vps] = m.options;
  const said = [[null, false], [pc, false], [pc, true], [mac, false], [vps, false], [vps, true]].map(([o, force]) =>
    [de.assignButton(o, force), de.assignHint(o, m.best, force, o && status(o))]);
  assert.deepEqual(said, [
    ['Automatisch verteilen', ''],
    ['Für pc vormerken', ''],
    ['Trotzdem auf pc starten', 'pc ist belegt. Die laufenden Jobs dort werden langsamer.'],
    ['mac wecken und starten', 'Etwa 1 Min. später fertig als auf pc.'],
    ['Für vps vormerken', 'vps nimmt gerade keine Jobs an (Pausiert). Der Job wartet so lange.'],
    ['Trotzdem auf vps starten', 'vps nimmt gerade keine Jobs an (Pausiert). Dieser startet trotzdem.'],
  ]);
});

test('a job bound elsewhere shows what the device does', () => {
  const m = assign(free('pc', 5), out('mac', 'pinned_elsewhere'));
  assert.deepEqual(m.options.map(o => o.kind), ['free', 'free', 'free']);
  assert.deepEqual(m.options.slice(1).map(o => de.assignDetail(o, status(o))), ['Bereit', 'Bereit']);
  const busy = device('pc', {running: ['j-1'], limits: {jobs: 1}});
  assert.equal(assignment(job('queued', null), listed([busy])).options[0].kind, 'busy');
});

test('an exception is offered until the times ahead', () => {
  for (const [time, want] of [['19:24', '23:00|01:00|Morgen 07:00'], ['22:45', '01:00|Morgen 07:00'], ['00:10', '01:00|07:00|23:00'], ['06:50', '23:00|01:00']]) {
    const from = at(`2026-12-18T${time}:00+01:00`), offered = extensionTimes(from);
    assert.equal(offered.map(o => de.extensionName(o)).join('|'), want);
    assert.ok(offered.every(o => o.until - from >= 30 * 60_000 && o.until - from <= 24 * 3_600_000), time);
  }
  assert.equal(nextTime(23, 0, at('2026-12-18T19:00+01:00')), at('2026-12-18T23:00+01:00'));
  assert.equal(nextTime(1, 0, at('2026-12-18T19:00+01:00')), at('2026-12-19T01:00+01:00'));
  // The night the clocks change is an hour shorter.
  assert.equal(nextTime(7, 0, at('2027-03-27T23:00+01:00')), at('2027-03-28T07:00+02:00'));
});

test('an exception says who set it and what comes after', () => {
  const until = '2026-12-24T01:00:00+01:00', pc = device('pc', {extension: {until, by: 'mac', then: 'after-job'}});
  assert.equal(de.extensionNote(pc, now), 'Ausnahme bis 01:00, eingestellt auf mac');
  assert.equal(de.extensionMark(pc, now), 'bis 01:00');
  assert.equal(de.extendEffect(pc, now), 'Bis dahin hält keine Automation pc an. Danach macht pc den laufenden Job fertig und pausiert.');
  assert.match(de.extendEffect(device('pc', {paused: 'now'}), now), /Danach pausiert pc wieder\.$/);
  assert.equal(de.extensionNote(pc, at(until)), '');
});

test('what a device may ask of the hub', () => {
  const by = (...roles) => { const can = allowed(roles.length ? device('x', {roles}) : undefined); return [can.devices, can.assign, can.cancel]; };
  assert.deepEqual([by(), by('client'), by('operator'), by('observer'), by('submit'), by('agent')],
    [[true, true, true], [true, true, true], [true, true, true], [true, false, false], [false, false, true], [false, false, false]]);
});

test('the hub says why it refuses', () => {
  assert.equal(de.problem(new Problem('not_possible', 409, {code: 'no_gpu'})), 'Keine Grafikkarte');
  assert.notEqual(de.problem(new Problem('busy', 409)), de.problem(new Problem('', 500)));
});

test('what the table says about its rows', () => {
  assert.equal(de.pageRange(2, 20, 147, null), '21 bis 40 von 147');
  assert.equal(de.pageRange(50, 20, 1000, 'j-1'), '981 bis 1.000 von mehr als 1.000');
});
