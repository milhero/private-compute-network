// What each page shows, worked out from the devices and jobs without touching the page. The rules are
// those of the desktop apps (PCNKit/Display, PCN.Core).
import {elapsed, isActive, isEnded, isFailure, runsJobs} from './read.js';

const minute = 60_000, hour = 3_600_000;

// Days are counted in the time zone of the browser. Date works out the nights the clocks change.
export function startOfDay(at, days = 0) {
  const d = new Date(at);
  return new Date(d.getFullYear(), d.getMonth(), d.getDate() + days).getTime();
}

// A period and the same stretch of the one before: up to the same time of the clock, so that a morning is
// not measured against a whole day.
export function periodRange(period, now) {
  const d = new Date(now);
  const [y, m, day] = [d.getFullYear(), d.getMonth(), d.getDate()];
  const at = (y, m, day) => new Date(y, m, day).getTime();
  // Weeks start on Monday.
  const monday = day - (d.getDay() + 6) % 7;
  const [from, to, before, passed] = {
    today: [at(y, m, day), at(y, m, day + 1), [y, m, day - 1], 0],
    week: [at(y, m, monday), at(y, m, monday + 7), [y, m, monday - 7], day - monday],
    month: [at(y, m, 1), at(y, m + 1, 1), [y, m - 1, 1], day - 1],
  }[period];
  const same = new Date(before[0], before[1], before[2] + passed, d.getHours(), d.getMinutes(), d.getSeconds(), d.getMilliseconds()).getTime();
  return {from, to, previousFrom: at(...before), previousTo: Math.min(same, from), bucket: period === 'today' ? 'hour' : 'day'};
}

const byName = (a, b) => a.localeCompare(b, undefined, {sensitivity: 'base'});
const order = (a, b) => a === b ? 0 : a - b; // also for Infinity
const oldest = (a, b) => order(a.created ?? Infinity, b.created ?? Infinity);
const firstStarted = (a, b) => order(a.started ?? Infinity, b.started ?? Infinity) || oldest(a, b);

// Each device's color by its name. A device without one gets a color by its name, the same every time.
const colorNames = ['blue', 'purple', 'teal', 'green', 'orange', 'pink', 'indigo', 'yellow'];
export function colorOf(devices, name) {
  const color = devices.find(d => d.name === name)?.color;
  if (colorNames.includes(color)) return color;
  let sum = 0;
  for (const c of name ?? '') sum += c.codePointAt(0);
  return colorNames[sum % colorNames.length];
}

export function overview({current, previous, jobs, now}) {
  const sum = (stats, key) => (stats?.totals ?? []).reduce((n, row) => n + row[key], 0);
  const count = sum(current, 'jobs'), succeeded = sum(current, 'succeeded'), failed = sum(current, 'failed');
  const queued = jobs.filter(j => j.state === 'queued').sort(oldest);
  const buckets = current?.buckets ?? [];
  const bars = buckets.map((b, i) => {
    const end = buckets[i + 1]?.start ?? current.to ?? b.start + (current.bucket === 'hour' ? hour : 24 * hour);
    const segments = b.rows.filter(r => r.compute > 0).map(r => ({device: r.key, time: r.compute}));
    return {start: b.start, segments, total: segments.reduce((n, s) => n + s.time, 0), now: b.start <= now && now < end};
  });
  return {
    count, delta: count - sum(previous, 'jobs'), succeeded, failed, counted: succeeded + failed,
    compute: sum(current, 'compute'),
    computeBy: (current?.totals ?? []).filter(r => r.compute > 0).sort((a, b) => b.compute - a.compute).map(r => ({device: r.key, time: r.compute})),
    saved: Math.max(0, current?.saved ?? 0),
    running: jobs.filter(isActive).sort(firstStarted).map(job => progress(job, now)),
    next: queued.slice(0, 2), waiting: queued.length,
    chart: {bucket: current?.bucket ?? 'hour', bars, max: Math.max(0, ...bars.map(b => b.total))},
    recent: jobs.filter(j => isEnded(j) && j.finished !== null).sort((a, b) => b.finished - a.finished).slice(0, 4),
  };
}

function progress(job, now) {
  const ran = elapsed(job, now);
  if (!job.forecast || ran === null) return {job, share: null, over: false};
  return {job, share: Math.min(1, ran / job.forecast), over: ran >= job.forecast};
}

// How a device is shown: ready, computing, paused, blocked, offline, or new when it never was online.
export function show(d) {
  if (!d.online) return d.lastSeen === null ? 'new' : 'offline';
  if (d.running.length > 0) return 'computing';
  if (d.paused) return 'paused';
  return d.blocked ? 'blocked' : 'ready';
}

const curveMinutes = 60;

export function sidebar({devices, self, load, now}) {
  const rank = d => d.device.name === self ? 0 : d.show === 'new' ? 3 : d.show === 'offline' ? 2 : 1;
  return devices.filter(runsJobs).map(device => {
    const state = show(device);
    const curve = Array(curveMinutes).fill(null);
    for (const p of state === 'new' ? [] : load[device.name] ?? []) {
      const i = Math.floor((p.at - (now - curveMinutes * minute)) / minute);
      if (i >= 0 && i < curveMinutes) curve[i] = Math.min(Math.max(p.cpu, 0), 100);
    }
    return {device, show: state, load: state === 'offline' || state === 'new' ? null : device.cpu, curve};
  }).sort((a, b) => rank(a) - rank(b) || byName(a.device.name, b.device.name));
}

// The full hour at or before a time. It is worked out on the time itself, so in the hour that comes twice
// when the clocks go back each of the two is its own.
function floorHour(at) {
  const wall = at - new Date(at).getTimezoneOffset() * minute;
  return at - ((wall % hour) + hour) % hour;
}
const ceilHour = at => floorHour(at) === at ? at : floorHour(at) + hour;

const leastSpan = 6 * hour;

// A day's jobs as bars, one row per device, between two full hours.
export function timeline({jobs, devices, from, to, now}) {
  const bars = [];
  for (const job of jobs) {
    if (job.started === null || !job.device) continue;
    const end = job.finished ?? (isActive(job) ? now : job.started);
    if (job.started >= to || end < from) continue;
    const due = isActive(job) && job.forecast ? job.started + job.forecast * 1000 : 0;
    bars.push({job, start: Math.max(job.started, from), end: Math.min(end, to), due: due > now ? due : null});
  }
  const last = bars.length ? Math.max(...bars.map(b => b.due ?? b.end)) : null;
  const today = from <= now && now < to;
  let end = Math.min(ceilHour(today ? Math.max(now, last ?? now) : last ?? to), to);
  const first = bars.length ? floorHour(Math.min(...bars.map(b => b.start))) : end;
  const start = Math.max(Math.min(first, end - leastSpan), from);
  if (end - start < leastSpan) end = Math.min(start + leastSpan, to);
  const names = [...new Set([
    ...devices.filter(d => runsJobs(d) && (d.online || d.lastSeen !== null)).map(d => d.name),
    ...bars.map(b => b.job.device),
  ])];
  const hours = (end - start) / hour, step = hours <= 8 ? 1 : hours <= 16 ? 2 : 3;
  const ticks = [];
  for (let t = ceilHour(start); t <= end; t += hour) {
    const d = new Date(t);
    if (d.getMinutes() === 0 && d.getHours() % step === 0) ticks.push(t);
  }
  return {
    start, end, ticks, now: start <= now && now <= end ? now : null,
    rows: names.map(device => ({device, bars: bars.filter(b => b.job.device === device).sort((a, b) => a.start - b.start)})),
  };
}

// Running jobs by device, in the order of the devices, then everything that waits.
export function jobGroups({jobs, devices}) {
  const names = devices.map(d => d.name);
  const rank = name => names.includes(name) ? names.indexOf(name) : Infinity;
  const running = jobs.filter(j => isActive(j) && j.device);
  const groups = [...new Set(running.map(j => j.device))]
    .sort((a, b) => order(rank(a), rank(b)) || byName(a, b))
    .map(device => ({device, jobs: running.filter(j => j.device === device).sort(firstStarted)}));
  const waiting = jobs.filter(j => j.state === 'queued').sort(oldest);
  return waiting.length ? [...groups, {device: null, jobs: waiting}] : groups;
}

// When the jobs of the history start to count; null for all of them.
export function rangeStart(range, now) {
  return {today: startOfDay(now), week: startOfDay(now, -6), month: startOfDay(now, -29)}[range] ?? null;
}

export const projectDays = 30;

export function projects(jobs) {
  const by = new Map();
  for (const job of jobs) if (job.project) by.set(job.project, [...by.get(job.project) ?? [], job]);
  const last = j => j.finished ?? j.started ?? j.created ?? 0;
  return [...by].map(([project, jobs]) => {
    const byJob = new Map();
    for (const job of jobs) {
      const run = job.run ?? (job.finished === null ? null : elapsed(job, job.finished));
      if (job.state !== 'succeeded' || !job.device || run === null) continue;
      const runs = byJob.get(job.name) ?? byJob.set(job.name, new Map()).get(job.name);
      runs.set(job.device, [...runs.get(job.device) ?? [], run]);
    }
    // Only runs of the same job tell which device is faster: the job most devices ran, then the most frequent.
    const count = runs => [...runs.values()].flat().length;
    const [compared, runs] = [...byJob].sort(([a, x], [b, y]) => y.size - x.size || count(y) - count(x) || byName(a, b))[0] ?? [null, new Map()];
    const medians = [...runs].map(([device, times]) => ({device, time: median(times)})).sort((a, b) => a.time - b.time || byName(a.device, b.device));
    const succeeded = jobs.filter(j => j.state === 'succeeded').length, failed = jobs.filter(isFailure).length;
    return {
      project, succeeded, failed, compared, medians, share: succeeded + failed ? succeeded / (succeeded + failed) : null,
      fastest: medians.length > 1 ? medians[0].device : null, last: Math.max(...jobs.map(last)),
      runs: jobs.filter(isEnded).sort((a, b) => last(b) - last(a)).slice(0, 5),
    };
  }).sort((a, b) => b.last - a.last || byName(a.project, b.project));
}

export function median(values) {
  const v = [...values].sort((a, b) => a - b), mid = v.length >> 1;
  return v.length === 0 ? 0 : v.length % 2 ? v[mid] : (v[mid - 1] + v[mid]) / 2;
}

// The end of a log, from the start of a line where it can be. Colors and lines that were drawn over, such
// as progress bars, are left out.
export function tidyLog(text, limit) {
  text = text.replace(/\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])/g, '')
    .replace(/\r+\n/g, '\n').replace(/[^\n]*\r(?!$)/g, '');
  if (text.length <= limit) return text;
  const line = text.indexOf('\n', text.length - limit - 1);
  return text.slice(line >= 0 && line + 1 < text.length ? line + 1 : text.length - limit);
}

// What a new device is for, with its roles and the program that joins. Home Assistant asks for the code
// itself.
export const purposes = {
  both: {roles: ['agent', 'client'], program: 'pcn-agent', manages: true},
  run: {roles: ['agent'], program: 'pcn-agent'},
  runApp: {roles: ['agent', 'operator'], program: 'pcn-agent'},
  send: {roles: ['client'], program: 'pcn', manages: true},
  homeAssistant: {roles: ['observer']},
};

// The six digits in what somebody typed, or null while it is no number yet.
export function sixDigits(text) {
  const digits = text.replace(/\s/g, '');
  return /^[0-9]{6}$/.test(digits) ? digits : null;
}
