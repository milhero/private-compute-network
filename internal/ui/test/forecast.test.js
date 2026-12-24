import assert from 'node:assert/strict';
import test from 'node:test';
import {assignment, isStuck, progress} from '../web/control.js';
import {Format} from '../web/format.js';
import {sidebar, timeline} from '../web/model.js';
import {readDevice, readJob} from '../web/read.js';
import {texts} from '../web/texts.js';
import {at, device, job, now, out} from './make.js';

// Run with TZ=Europe/Berlin.
const de = new Format(texts.de, 'de-DE'), en = new Format(texts.en, 'en-US');
const gb = 2 ** 30, later = minutes => new Date(now + minutes * 60_000).toISOString();
const factor = (code, extra, args) => ({code, extra, args});

// What the hub says of a device that is slower now, and of a job that runs there.
const slowed = (device, more = {}) => ({
  device, eligible: true, run: '12m', usual: '8m', finish: '12m',
  factors: [factor('other_programs', '4m12s', {percent: '60'}), factor('condition', '-12s', {sensor: 'cpu_temp'})], ...more,
});
const running = (estimate, more = {}) => job('running', 'pc', {id: 'r', started: -10, forecast: 8, estimates: [estimate], ends: later(6), ends_late: later(20), ...more});
const estimateOf = said => readJob({id: 'j', estimates: [said]}).estimates[0];

test('reads what the hub says', () => {
  const read = readJob({
    id: 'j-1', state: 'running', device: 'pc', started: '2026-12-24T10:00:00Z', waiting_device: 'pc', ends: '2026-12-24T10:12:00Z', ends_late: '2026-12-24T10:20:00Z',
    uses: {cpus: 1.7, memory: 2.5 * gb, asks_cpus: 4, asks_memory: 8 * gb},
    estimates: [{device: 'pc', eligible: true, run: '12m0s', usual: '8m0s', cpus: 2, memory: 4 * gb,
      factors: [factor('other_programs', '4m0s', {percent: '60'}), factor('condition', '-30s'), {extra: '1s'}]}],
  });
  assert.deepEqual([read.waitingDevice, read.ends, read.endsLate], ['pc', at('2026-12-24T10:12:00Z'), at('2026-12-24T10:20:00Z')]);
  assert.deepEqual(read.needs, {cpus: 1.7, memory: 2.5 * gb, asksCpus: 4, asksMemory: 8 * gb});
  const [e] = read.estimates;
  assert.deepEqual([e.usual, e.cpus, e.memory], [480, 2, 4 * gb]);
  assert.deepEqual(e.factors, [{code: 'other_programs', args: {percent: '60'}, extra: 240}, {code: 'condition', args: {}, extra: -30}]);
  assert.equal(readDevice({name: 'pc', busy_until: '2026-12-24T10:12:00Z'}).busyUntil, read.ends);
});

test('a running job goes by what the hub expects now', () => {
  const r = progress(running(slowed('pc')), now);
  assert.deepEqual([r.share, r.left, r.over], [0.625, 360, false]); // longer than the first forecast, yet no guess
  assert.equal(de.runningDone(r, now), 'fertig gegen 19:30 (+4 Min.)');
  assert.equal(de.runningNote(r.job, now), '10:00 · noch etwa 6 Min.\nSpätestens gegen 19:44\nÜblich 8 Min., +4 Min. durch andere Programme (60 %)');
  assert.equal(en.runningNote(r.job, now), `10:00 · about 6 min left\nBy ${en.timeOfDay(now + 20 * 60_000)} at the latest\nUsually 8 min, +4 min from other programs (60 %)`);
  const over = progress(running(slowed('pc'), {ends: later(-1)}), now);
  assert.deepEqual([over.share, over.left, over.over], [1, null, true]);
  // The day shows the same end.
  const bar = timeline({jobs: [r.job], devices: [device('pc')], from: at('2026-12-23T00:00+01:00'), to: at('2026-12-24T00:00+01:00'), now}).rows[0].bars[0];
  assert.equal(bar.due, now + 6 * 60_000);
});

test('what is usual needs no words', () => {
  const calm = {...slowed('pc'), run: '8m24s', factors: [factor('jobs_beside', '12s', {jobs: '1'})]};
  assert.equal(de.runningDone(progress(running(calm), now), now), 'fertig gegen 19:30');
  const said = more => de.runNote(estimateOf({...calm, ...more}));
  assert.equal(said(), 'üblich 8 Min.');
  assert.equal(said({factors: [factor('jobs_beside', '2m', {jobs: '1'})]}), 'üblich 8 Min., +2 Min. durch einen weiteren Job daneben');
  assert.equal(said({factors: [factor('jobs_beside', '-2m', {jobs: '2'})]}), 'üblich 8 Min., −2 Min. durch 2 weitere Jobs daneben');
  assert.equal(said({factors: [factor('condition', '2m', {sensor: 'cpu_temp'})]}), 'üblich 8 Min., +2 Min. durch den Zustand des Geräts (Prozessortemperatur)');
  assert.equal(said({factors: [factor('new_thing', '2m')]}), 'üblich 8 Min., +2 Min. durch new thing');
  assert.equal(said({usual: undefined}), '');
  assert.equal(said({basis_code: {code: 'no_history'}}), '');
});

test('a waiting job names the device', () => {
  const why = (more, f = de) => f.queueReason({stuck: false, job: job('queued', null, {waiting_device: 'pc', waiting_reason: {code: 'busy'}, estimates: [{device: 'pc', eligible: true, busy: true, wait: '11m12s'}], ...more})});
  assert.equal(why(), 'Wartet auf pc, dran in etwa 12 Min.');
  assert.equal(why({}, en), 'Waiting for pc, its turn in about 12 min');
  assert.equal(why({estimates: []}), 'Wartet auf pc');
  assert.equal(why({waiting_reason: {code: 'paused'}}), 'pc: Pausiert');
  assert.equal(why({waiting_reason: {code: 'waking', args: {device: 'pc'}}}), 'pc wird geweckt');
  assert.equal(why({waiting_device: undefined}), 'Alle Geräte ausgelastet');
  assert.equal(why({waiting_device: 'mac', waiting_reason: {code: 'no_toolbox', args: {toolbox: 'video'}}}), 'mac: Keine Umgebung „video“ für den Prozessor');
});

test('a device without the toolbox never takes the job', () => {
  assert.equal(isStuck(job('queued', null, {estimates: [out('pc', 'no_gpu'), out('mac', 'no_toolbox')]})), true);
});

test('the choice of a device says what the job gets there', () => {
  const waiting = job('queued', null, {spec: {project: 'shop', name: 'test', resources: {cpus: 4, memory: 6 * gb}}});
  const said = estimate => de.assignForecast(waiting, estimateOf(estimate));
  assert.equal(said({device: 'pc', eligible: true, run: '8m', usual: '8m'}), '');
  assert.equal(said(slowed('mac', {memory: 4 * gb, cpus: 2})),
    'Üblich 8 Min., +4 Min. durch andere Programme (60 %).\nBekommt dort 4 GB statt 6 GB Arbeitsspeicher. Bisherige Läufe brauchten weniger.\nBekommt dort 2 statt 4 Kerne.');
  assert.equal(said({device: 'vps', eligible: false, memory: 1}), '');
  assert.equal(de.assignForecast(waiting, null), '');
  const [slow] = assignment(job('queued', null, {estimates: [out('vps', 'too_slow')]}), sidebar({devices: [device('vps')], self: 'pc'})).options;
  assert.equal(slow.kind, 'blocked');
  assert.equal(de.assignHint(slow, null, false, ''), 'Auf vps liefe der Job wahrscheinlich in sein Zeitlimit.');
});

test('a full device says when it has room', () => {
  const full = device('pc', {running: ['r'], busy_until: later(11.5)}), jobs = [running(slowed('pc'))];
  assert.equal(de.deviceStatusWithRoom(full, jobs, now), 'test · shop · Platz für einen weiteren Job in etwa 12 Min.');
  assert.equal(de.deviceStatusWithRoom(device('pc', {running: ['r']}), jobs, now), de.deviceStatus(full, jobs, now));
});

test('the details compare needs and the usual time', () => {
  const of = uses => de.details(job('succeeded', 'pc', {started: -20, finished: -8, comparison: [slowed('pc')], uses}), null);
  const details = of({cpus: 1.7, memory: 2.5 * gb, asks_cpus: 4, asks_memory: 8 * gb});
  assert.equal(details.needs, '1,7 von 4 Kernen · 2,5 GB von 8 GB');
  assert.equal(details.lines[0].note, 'üblich 8 Min., +4 Min. durch andere Programme (60 %)');
  assert.equal(of({memory: 2.5 * gb, asks_cpus: 4, asks_memory: 8 * gb}).needs, '2,5 GB von 8 GB');
  assert.equal(of(undefined).needs, '');
});

test('says when no run succeeded', () => {
  assert.equal(de.reason({code: 'runs_here', args: {runs: '5', passed: '0'}}, ''), '5 Läufe hier, keiner erfolgreich');
  assert.equal(de.reason({code: 'runs_here', args: {runs: '5'}}, ''), '5 Läufe hier');
});

test('an older hub says none of it', () => {
  const old = job('running', 'pc', {started: -10, forecast: 16, estimates: [{device: 'pc', eligible: true, run: '16m', finish: '16m'}], comparison: [{device: 'pc', eligible: true, run: '16m'}]});
  assert.equal(de.runningDone(progress(old, now), now), 'fertig gegen 19:30');
  assert.equal(de.runningNote(old, now), '10:00 · noch etwa 6 Min.');
  assert.deepEqual(de.details(old, null), {usage: '', needs: '', lines: [{device: 'pc', own: true, time: 'erwartet 16 Min.', note: ''}]});
  assert.equal(de.queueReason({stuck: false, job: job('queued', null, {waiting: 'no free slot', waiting_reason: {code: 'busy'}})}), 'Alle Geräte ausgelastet');
});
