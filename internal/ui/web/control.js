// What the page Now says, where a waiting job can go and until when a device can keep computing, worked
// out without touching the page. The rules are those of the desktop apps (PCN.Core/Display).
import {hour, minute, startOfDay} from './model.js';
import {elapsed, isActive, isFailure, remaining} from './read.js';

const order = (a, b) => a === b ? 0 : a - b; // also for Infinity
const oldest = (a, b) => order(a.created ?? Infinity, b.created ?? Infinity);
const firstStarted = (a, b) => order(a.started ?? Infinity, b.started ?? Infinity) || oldest(a, b);

// Several lists as one; a job in two of them is taken from the later one.
export const merged = (...lists) => [...new Map(lists.flatMap(list => list ?? []).map(job => [job.id, job])).values()];

// Waiting jobs, next in line first: those a person put first, then the oldest.
const queueOf = jobs => jobs.filter(j => j.state === 'queued').sort((a, b) => Boolean(b.placement?.first) - Boolean(a.placement?.first) || oldest(a, b));

// How long a failed job stays on the page when nobody settles it.
const failuresFor = 24 * hour;

// jobs are those the hub lists now, earlier those of today and the day before; complete says whether these
// are all of them, and settled has the failed jobs somebody is done with.
export function overview({jobs, earlier, complete, devices, settled, updated, now}) {
  const all = merged(earlier, jobs), midnight = startOfDay(now);
  const running = jobs.filter(isActive).sort(firstStarted);
  const queue = queueOf(jobs).map((job, i) => {
    const finish = best(job)?.finish;
    return {job, number: i + 1, finish: finish === undefined ? null : (updated ?? now) + finish * 1000, stuck: isStuck(job)};
  });
  const failures = openFailures(all, settled, now), stuck = queue.filter(q => q.stuck).length;
  return {
    running: running.length, waiting: queue.length, failures, stuck, queue, situation: failures.length ? 'failed' : stuck ? 'stuck' : 'fine',
    done: complete ? all.filter(j => j.state === 'succeeded' && j.finished >= midnight).length : null,
    devices: devices.filter(d => d.show !== 'new').map(d => ({...d, jobs: running.filter(j => j.device === d.device.name).map(j => progress(j, now))})),
  };
}

// Of each job the last run, if it failed within a day and nobody settled it. A run that came after it and
// passed, or is under way, settles it, too.
function openFailures(jobs, settled, now) {
  const last = new Map();
  for (const job of jobs) {
    const key = job.project + '\n' + job.title;
    if (job.state !== 'cancelled' && !(last.get(key)?.created >= job.created)) last.set(key, job);
  }
  return [...last.values()].filter(j => isFailure(j) && j.finished !== null && now - j.finished < failuresFor && !settled.has(j.id))
    .sort((a, b) => b.finished - a.finished);
}

// How far a running job is: its share from 0 to 1, left in seconds; both null when nobody can tell. over says
// that it takes longer than that.
export function progress(job, now) {
  const left = remaining(job, now);
  if (!left) return {job, share: left === null ? null : 1, left: null, over: left === 0};
  const ran = elapsed(job, now);
  return {job, share: ran / (ran + left), left, over: false};
}

// The device that would be done with a job first; null when none can take it now.
export function best(job) {
  return job.estimates.filter(e => e.eligible && e.finish !== null).reduce((first, e) => first && first.finish <= e.finish ? first : e, null);
}

// Reasons that no amount of waiting changes.
const lasting = new Set(['wrong_project', 'avoided', 'arch', 'vps_only', 'away_from_home', 'not_isolated', 'no_gpu', 'agent_outdated', 'too_few_cpus', 'too_little_memory', 'no_toolbox', 'no_device']);
const isImpossible = e => !e.eligible && !e.canForce && lasting.has(e.reasonCode?.code);

// Somebody who bound a job to one device can free it again; only that device counts meanwhile.
export const countedFor = job => job.estimates.filter(e => !job.placement?.device || e.device === job.placement.device);

// Every device is ruled out for a reason that stays.
export function isStuck(job) {
  const counted = countedFor(job);
  return job.waitingReason?.code === 'no_device' || counted.length > 0 && counted.every(isImpossible);
}

// The devices a waiting job can be given to, in the order of the sidebar, and the one the hub has in front.
// later is how much later than there the job would be done, null when that is not worth a word.
export function assignment(job, devices) {
  const front = best(job);
  const options = devices.filter(d => d.show !== 'new').map(({device, show}) => {
    const estimate = job.estimates.find(e => e.device === device.name) ?? null, kind = kindOf(device, show, estimate);
    const later = front && estimate?.eligible && estimate.finish !== null ? estimate.finish - front.finish : 0;
    return {device: device.name, kind, estimate, later: later >= 60 ? later : null, canForce: Boolean(estimate?.canForce) && (kind === 'busy' || kind === 'blocked')};
  });
  return {best: front, options};
}

// Without a forecast here, as for a job bound to another device, what the device does now tells enough.
export const isBoundElsewhere = estimate => !estimate || estimate.reasonCode?.code === 'pinned_elsewhere';

// What giving the job to a device would do: it starts at once on a free one, once there is room on one that
// is busy, after waking one that is asleep, and later on one that is blocked: paused, in use or off.
function kindOf(device, show, estimate) {
  if (isBoundElsewhere(estimate)) {
    if (show === 'computing') return device.running.length >= device.limits.jobs ? 'busy' : 'free';
    return show === 'ready' ? 'free' : 'blocked';
  }
  if (isImpossible(estimate)) return 'impossible';
  if (!estimate.eligible) return 'blocked';
  return estimate.wake !== null ? 'asleep' : estimate.busy ? 'busy' : 'free';
}

// The exception a device computes through now, whatever would pause it.
export const extensionOf = (device, now) => device.extension?.until > now ? device.extension : null;

// Late, very late, and through the night. A time nearer than half an hour is not worth an exception.
const offered = [23, 1, 7], soonest = 30 * minute, morning = 5;

// The times a device can keep computing until, the nearest first. A time in the night that belongs to today
// is not called tomorrow.
export function extensionTimes(now) {
  return offered.map(h => nextTime(h, 0, now)).filter(t => t - now >= soonest).sort((a, b) => a - b)
    .map(until => ({until, tomorrow: startOfDay(until) > startOfDay(now) && new Date(until).getHours() >= morning}));
}

// The next time the clocks show this time of day.
export function nextTime(hours, minutes, now) {
  const d = new Date(now), on = day => new Date(d.getFullYear(), d.getMonth(), d.getDate() + day, hours, minutes).getTime();
  return on(0) > now ? on(0) : on(1);
}

// What this device may ask of the hub, by its roles there. One the hub does not list gets the hub's own
// answer.
export function allowed(self) {
  const has = (...roles) => !self?.roles.length || self.roles.some(role => roles.includes(role));
  return {devices: has('client', 'observer', 'operator'), assign: has('client', 'operator'), cancel: has('client', 'submit', 'operator')};
}
