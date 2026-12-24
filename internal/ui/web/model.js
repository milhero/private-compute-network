// What each page shows, worked out from the devices and jobs without touching the page. The rules are
// those of the desktop apps (PCNKit/Display, PCN.Core).
import {elapsed, isActive, isEnded, isFailure, remaining, runsJobs} from './read.js';

export const minute = 60_000, hour = 3_600_000;

// Days are counted in the time zone of the browser. Date works out the nights the clocks change.
export function startOfDay(at, days = 0) {
  const d = new Date(at);
  return new Date(d.getFullYear(), d.getMonth(), d.getDate() + days).getTime();
}

const byName = (a, b) => a.localeCompare(b, undefined, {sensitivity: 'base'});

const sum = (stats, key) => (stats?.totals ?? []).reduce((n, row) => n + row[key], 0);
const lengthOf = segments => segments.reduce((n, s) => n + s.time, 0);
const chartOf = (bars, unit) => ({unit, bars, max: Math.max(0, ...bars.map(b => b.total))});

// A bar for each hour or day, with a segment per device.
function barsOf({buckets, bucket, to}, now) {
  return buckets.map((b, i) => {
    const end = buckets[i + 1]?.start ?? to ?? b.start + (bucket === 'hour' ? hour : 24 * hour);
    const segments = b.rows.filter(r => r.compute > 0).map(r => ({device: r.key, time: r.compute}));
    return {start: b.start, segments, total: lengthOf(segments), now: b.start <= now && now < end};
  });
}

// How a device is shown: ready, computing, paused, blocked, offline, or new when it never was online.
export function show(d) {
  if (!d.online) return d.lastSeen === null ? 'new' : 'offline';
  if (d.running.length > 0) return 'computing';
  if (d.paused) return 'paused';
  return d.blocked ? 'blocked' : 'ready';
}

// This device first, then the others by name, whatever they do, so that each keeps its place. Only those
// that were never online come last. load is that of the busiest part, null while the device is away.
export function sidebar({devices, self}) {
  const rank = d => d.show === 'new' ? 2 : d.self ? 0 : 1;
  return devices.filter(runsJobs).map(device => {
    const state = show(device), away = state === 'offline' || state === 'new';
    return {device, show: state, self: device.name === self, load: away ? null : Math.max(device.cpu, device.gpu ?? 0)};
  }).sort((a, b) => rank(a) - rank(b) || byName(a.device.name, b.device.name));
}

// The sign in front of a device or a job. Each has a shape of its own, so that the state never hangs on
// the color alone: computing, failed, special, done, waiting, away or paused.
export const markOf = show => ({computing: 'computing', paused: 'paused', blocked: 'paused', offline: 'away', new: 'away'})[show] ?? 'waiting';

export function markOfJob(job) {
  if (isActive(job)) return 'computing';
  if (isFailure(job)) return 'failed';
  return {succeeded: 'done', cancelled: 'away'}[job.state] ?? 'waiting';
}

// The full hour at or before a time. It is worked out on the time itself, so in the hour that comes twice
// when the clocks go back each of the two is its own.
function floorHour(at) {
  const wall = at - new Date(at).getTimezoneOffset() * minute;
  return at - ((wall % hour) + hour) % hour;
}
const ceilHour = at => floorHour(at) === at ? at : floorHour(at) + hour;

// More bars than this above each other would be lines; further jobs share the last lane.
const leastSpan = 6 * hour, mostLanes = 3;

// A day's jobs as bars, one row per device, between two full hours.
export function timeline({jobs, devices, from, to, now}) {
  const bars = [];
  for (const job of jobs) {
    if (job.started === null || !job.device) continue;
    const end = job.finished ?? (isActive(job) ? now : job.started);
    if (job.started >= to || end < from) continue;
    const left = isActive(job) ? remaining(job, now) : null;
    bars.push({job, start: Math.max(job.started, from), end: Math.min(end, to), due: left ? now + left * 1000 : null});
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
    rows: names.map(device => ({device, bars: inLanes(bars.filter(b => b.job.device === device))})),
  };
}

// Puts each bar in the first lane that is free when it starts, lanes counting those beside it. Once all
// are free again, the next bar begins a group of its own and has the full height.
function inLanes(bars) {
  const free = [];
  let group = [];
  const close = () => {
    for (const bar of group) bar.lanes = free.length;
    group = [];
    free.length = 0;
  };
  bars.sort((a, b) => a.start - b.start || a.end - b.end);
  for (const bar of bars) {
    if (free.every(end => end <= bar.start)) close();
    const lane = free.findIndex(end => end <= bar.start);
    bar.lane = lane >= 0 ? lane : Math.min(free.length, mostLanes - 1);
    free[bar.lane] = Math.max(free[bar.lane] ?? 0, bar.due ?? bar.end);
    group.push(bar);
  }
  close();
  return bars;
}

// How far back the history and the statistics go: so many days, today included, or everything.
export const ranges = {today: 1, threeDays: 3, week: 7, month: 30, all: null};

// When the jobs of a range start to count; null for all of them.
export const rangeStart = (range, now) => ranges[range] ? startOfDay(now, 1 - ranges[range]) : null;

// How a job ended, as the history filters it. It holds only what is over; what runs or waits is on the
// page Now.
const outcomes = {succeeded: ['succeeded'], failed: ['failed', 'timed_out', 'lost'], cancelled: ['cancelled']};
export const statesOf = outcome => (outcome ? outcomes[outcome] : Object.values(outcomes).flat()).join(',');

// The numbers under a long table, null for a gap: the first, the last and those around the open page. With
// so many always, a number stays under the pointer while somebody turns the pages.
export function pageNumbers(page, count) {
  const run = (from, to) => Array.from({length: to - from + 1}, (_, i) => from + i);
  if (count <= 7) return run(1, count);
  if (page <= 4) return [...run(1, 5), null, count];
  return page >= count - 3 ? [1, null, ...run(count - 4, count)] : [1, null, ...run(page - 1, page + 1), null, count];
}

// Several answers in a row as one.
export function joined(parts) {
  const totals = new Map();
  for (const row of parts.flatMap(p => p.totals)) {
    const all = totals.get(row.key) ?? {key: row.key, jobs: 0, succeeded: 0, failed: 0, compute: 0};
    for (const key of ['jobs', 'succeeded', 'failed', 'compute']) all[key] += row[key];
    totals.set(row.key, all);
  }
  return {...parts.at(-1), buckets: parts.flatMap(p => p.buckets), totals: [...totals.values()], saved: parts.reduce((n, p) => n + p.saved, 0)};
}

export function statistics({range, stats, members, now}) {
  // Everything begins with the first job, not with the empty days before it.
  const first = range === 'all' ? stats.buckets.findIndex(b => b.rows.length > 0) : 0;
  const buckets = first < 0 ? [] : stats.buckets.slice(first);
  const bars = barsOf({...stats, buckets}, now);
  const member = name => members.find(d => d.name === name);
  // A command line can own a job that never got a device; it is no device to list.
  const used = stats.totals.filter(row => !member(row.key) || runsJobs(member(row.key)));
  const unused = members.filter(d => runsJobs(d) && !stats.totals.some(row => row.key === d.name)).map(d => ({key: d.name, jobs: 0, compute: 0}));
  const succeeded = sum(stats, 'succeeded'), failed = sum(stats, 'failed');
  return {
    range, count: sum(stats, 'jobs'), compute: sum(stats, 'compute'), succeeded, failed, counted: succeeded + failed, saved: Math.max(0, stats.saved),
    days: ranges[range] ?? buckets.length, activeDays: buckets.filter(b => b.rows.length > 0).length,
    since: range === 'all' ? buckets[0]?.start ?? null : null,
    busiest: bars.reduce((most, bar) => bar.total > (most?.total ?? 0) ? bar : most, null),
    devices: usage([...used, ...unused], stats.buckets), chart: grouped(bars, range),
  };
}

// How much of the compute time each device had, the busiest first.
function usage(rows, buckets) {
  const all = lengthOf(rows.map(r => ({time: r.compute})));
  return rows.map(r => ({
    name: r.key, jobs: r.jobs, compute: r.compute, share: all > 0 ? r.compute / all : 0,
    activeDays: buckets.filter(b => b.rows.some(row => row.key === r.key && row.jobs > 0)).length,
  })).sort((a, b) => b.compute - a.compute || b.jobs - a.jobs || byName(a.name, b.name));
}

// A long history has too many days for a bar each: weeks up to half a year, then months.
function grouped(bars, range) {
  if (range !== 'all' || bars.length <= 31) return chartOf(bars, {today: 'hour', threeDays: 'weekday', week: 'weekday'}[range] ?? 'day');
  const unit = bars.length <= 183 ? 'week' : 'month';
  const groups = new Map();
  for (const bar of bars) {
    const d = new Date(bar.start);
    // Weeks start on Monday.
    const key = unit === 'week' ? startOfDay(bar.start, -((d.getDay() + 6) % 7)) : new Date(d.getFullYear(), d.getMonth()).getTime();
    const group = groups.get(key) ?? groups.set(key, {start: bar.start, times: new Map(), now: false}).get(key);
    for (const s of bar.segments) group.times.set(s.device, (group.times.get(s.device) ?? 0) + s.time);
    group.now ||= bar.now;
  }
  return chartOf([...groups.values()].map(({start, times, now}) => {
    const segments = [...times].map(([device, time]) => ({device, time})).sort((a, b) => byName(a.device, b.device));
    return {start, segments, total: lengthOf(segments), now};
  }), unit);
}

// How far back the curves of a device go, in how many steps.
export const spans = {
  hour: {hours: 1, step: minute, count: 60}, day: {hours: 24, step: 10 * minute, count: 144}, week: {hours: 7 * 24, step: hour, count: 7 * 24},
};

// What the curves need from the hub.
export const curveValues = ['cpu_percent', 'gpu_percent', 'mem_free', 'host_mem_free', 'cpu_temp', 'gpu_temp'];

// The curves of a device: the mean of each step, null where nothing was measured. Those in load are in
// percent of what the device has.
export function curves({points, device, span, now}) {
  const {step, count} = spans[span];
  // The current step is the last one.
  const end = Math.floor(now / step) * step + step, start = end - step * count;
  const mean = (sensor, name = sensor, change = v => v) => {
    const sums = Array(count).fill(0), samples = Array(count).fill(0);
    for (const {at, values} of points) {
      const i = Math.floor((at - start) / step), value = values[sensor];
      if (i < 0 || i >= count || !value) continue;
      sums[i] += value.mean * value.samples;
      samples[i] += value.samples;
    }
    return {name, points: sums.map((sum, i) => samples[i] > 0 ? change(sum / samples[i]) : null)};
  };
  const measured = lines => lines.filter(l => l.points.some(p => p !== null));
  const {total, sensor} = device.memory;
  const ticks = [];
  for (let t = start; t <= end; t += span === 'hour' ? minute : 10 * minute) {
    const d = new Date(t), h = d.getHours(), m = d.getMinutes();
    if (span === 'hour' ? m % 10 === 0 : m === 0 && (span === 'day' ? h % 3 === 0 : h === 12)) ticks.push(t);
  }
  return {
    span, start, end, step, ticks,
    load: measured([mean('cpu_percent'), mean('gpu_percent'), ...(total > 0 ? [mean(sensor, 'memory', free => Math.min(Math.max(100 * (1 - free / total), 0), 100))] : [])]),
    heat: measured([mean('cpu_temp'), mean('gpu_temp')]),
  };
}

// Each project with how often it succeeds, how long it takes and where it runs fastest.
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
      typical: compared === null ? null : median([...runs.values()].flat()), fastest: medians.length > 1 ? medians[0].device : null,
      count: jobs.filter(isEnded).length, last: Math.max(...jobs.map(last)), runs: jobs.filter(isEnded).sort((a, b) => last(b) - last(a)).slice(0, 5),
    };
  }).filter(p => p.count > 0).sort((a, b) => b.last - a.last || byName(a.project, b.project));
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

// What a new device is for, with its roles. Home Assistant asks for the code itself, the others are set up
// with a command.
export const purposes = {
  both: {roles: ['agent', 'client'], manages: true},
  run: {roles: ['agent']},
  runApp: {roles: ['agent', 'operator']},
  send: {roles: ['client'], manages: true},
  homeAssistant: {roles: ['observer'], asks: true},
};

// The six digits in what somebody typed, or null while it is no number yet.
export function sixDigits(text) {
  const digits = text.replace(/\s/g, '');
  return /^[0-9]{6}$/.test(digits) ? digits : null;
}
