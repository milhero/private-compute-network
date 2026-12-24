// Turns the hub's answers into plain values: times in milliseconds, durations in seconds, and nothing
// missing. What the hub sends beyond that is ignored, so a newer hub works, too.

const units = {ns: 1e-9, us: 1e-6, 'µs': 1e-6, ms: 1e-3, s: 1, m: 60, h: 3600};

// Reads "1h30m5.5s".
export function seconds(text) {
  if (typeof text !== 'string') return 0;
  let sum = 0;
  for (const [, value, unit] of text.matchAll(/(\d+(?:\.\d+)?)(ns|us|µs|ms|s|m|h)/g)) sum += Number(value) * units[unit];
  return text.startsWith('-') ? -sum : sum;
}

export function time(text) {
  const at = Date.parse(text ?? '');
  return Number.isNaN(at) ? null : at;
}

const list = v => Array.isArray(v) ? v : [];

const active = new Set(['assigned', 'running']);
const failed = new Set(['failed', 'timed_out', 'lost']);
const ended = new Set(['succeeded', 'cancelled', ...failed]);
export const isActive = job => active.has(job.state);
export const isFailure = job => failed.has(job.state);
export const isEnded = job => ended.has(job.state);

function readEstimate(e) {
  return {
    device: e.device ?? '', eligible: Boolean(e.eligible), busy: Boolean(e.busy),
    finish: e.finish ? seconds(e.finish) : null, wait: e.wait ? seconds(e.wait) : null,
    wake: e.wake ? seconds(e.wake) : null, run: e.run ? seconds(e.run) : null,
    reason: e.reason ?? '', reasonCode: e.reason_code ?? null, basisCode: e.basis_code ?? null,
  };
}

export function readJob(j) {
  const spec = j.spec ?? {};
  const name = spec.name ?? '';
  return {
    id: j.id, project: spec.project ?? '', name,
    title: name === '' ? j.id : spec.shards > 1 && spec.shard > 0 ? `${name} ${spec.shard}/${spec.shards}` : name,
    timeout: seconds(spec.timeout) || null,
    state: j.state ?? '', device: j.device || null, reused: j.reused || null, exitCode: j.exit_code ?? null,
    waiting: j.waiting ?? '', waitingReason: j.waiting_reason ?? null,
    created: time(j.created), started: time(j.started), finished: time(j.finished),
    forecast: seconds(j.forecast) || null, run: j.timings?.run ? seconds(j.timings.run) : null,
    estimates: list(j.estimates).map(readEstimate), comparison: list(j.comparison).map(readEstimate),
  };
}

export function readDevice(d) {
  return {
    name: d.name, roles: list(d.roles), color: d.color || null, online: Boolean(d.online), paused: Boolean(d.paused),
    blocked: d.blocked || null, blockedReason: d.blocked_reason ?? null, running: list(d.running),
    lastSeen: time(d.last_seen), wakeable: Boolean(d.wake), projects: list(d.projects), ...readLimits(d.limits ?? {}), ...readNow(d.load ?? {}),
  };
}

const readLimits = l => ({limits: {cpus: l.cpus ?? 0, memory: l.memory ?? 0, gpu: Boolean(l.gpu), jobs: l.max_jobs ?? 0}});

function readNow(l) {
  // In WSL the memory of Windows around it counts.
  const host = l.host_mem_total > 0;
  return {
    cpu: l.cpu_percent ?? 0, usage: l.jobs ?? {}, cores: l.cores ?? 0, sensors: l.sensors ?? {},
    memory: {free: (host ? l.host_mem_free : l.mem_free) ?? 0, total: (host ? l.host_mem_total : l.mem_total) ?? 0, sensor: host ? 'host_mem_free' : 'mem_free'},
    disk: {free: l.disk_free ?? 0, cache: l.cache_used ?? 0},
  };
}

// A machine that runs jobs. Command lines and Home Assistant are members of the network, too, but no
// devices to look at.
export const runsJobs = device => device.roles.length === 0 || device.roles.includes('agent');

export function readStats(s) {
  const row = r => ({key: r.key, jobs: r.jobs ?? 0, succeeded: r.succeeded ?? 0, failed: r.failed ?? 0, compute: seconds(r.compute)});
  return {
    bucket: s.bucket, to: time(s.to), totals: list(s.totals).map(row),
    buckets: list(s.buckets).map(b => ({start: time(b.start), rows: list(b.rows).map(row)})),
    saved: s.saved ? seconds(s.saved.time) : 0,
  };
}

export function readLoad(l) {
  return Object.fromEntries(Object.entries(l.devices ?? {}).map(([name, points]) =>
    [name, list(points).map(p => ({at: time(p.at), cpu: p.cpu_percent ?? 0}))]));
}

// What a device measured over time, and what the hub learned from it.
export function readMeasured(m) {
  return {
    points: list(m.points).map(p => ({at: time(p.at), values: Object.fromEntries(Object.entries(p.values ?? {}).map(([name, [samples, mean]]) => [name, {samples, mean}]))})),
    slowdown: m.slowdown ?? 0, runs: m.runs ?? 0,
    influences: list(m.influences).map(i => ({sensor: i.sensor ?? '', effect: i.effect ?? 0, mean: i.mean ?? 0, spread: i.spread ?? 0})),
  };
}

// How long a job has been running, or ran. A job that took an earlier result never did.
export function elapsed(job, now) {
  if (job.started === null || job.reused) return null;
  return Math.max(0, ((job.finished ?? now) - job.started) / 1000);
}
