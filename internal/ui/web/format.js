// Every sentence and number the pages show. The words come from texts.js, dates and numbers follow the
// language of the browser. The rules are those of the desktop apps (PCN.Core/Display).
import {elapsed, isActive, isEnded, remaining} from './read.js';
import {show, startOfDay} from './model.js';
import {countedFor, extensionOf, isBoundElsewhere} from './control.js';

export const separator = ' · ';

const stateKeys = {
  queued: 'State_Queued', assigned: 'State_Assigned', running: 'State_Running', succeeded: 'State_Succeeded',
  failed: 'State_Failed', cancelled: 'State_Cancelled', timed_out: 'State_TimedOut', lost: 'State_Lost',
};

const problemKeys = {
  hub_unreachable: 'Load_HubUnreachable', not_wakeable: 'Load_NotWakeable', forbidden: 'Web_Forbidden',
  not_found: 'Load_NotFound', conflict: 'Load_Conflict', name_taken: 'Load_NameTaken', busy: 'Load_Busy',
};

// What a factor must add at least to be named, and a delay to be shown without asking, in seconds.
const leastFactor = 15, leastDelay = 60;

// How much longer than usual a job takes on a device now, 0 when that is not worth a word.
function delayOf(e) {
  if (!e?.run || !e.usual) return 0;
  const delay = e.run - e.usual;
  return delay >= Math.max(leastDelay, e.usual / 10) ? delay : 0;
}

// The forecast for the device that runs a job, as things are there now.
const ownEstimate = job => job.estimates.find(e => e.device === job.device);

// A line without the detail in brackets at its end, for a place too narrow for both.
export const brief = text => text.replace(/(.) \([^(]*\)$/, '$1');

// Text that may take several lines, with each number kept beside its unit.
export const unbroken = text => text.replace(/(\d) /g, '$1\u{a0}');

export class Format {
  constructor(texts, locale) {
    this.texts = texts;
    this.locale = locale;
    this.dates = {};
  }

  t(key, ...args) {
    return (this.texts[key] ?? key).replace(/\{(\d+)\}/g, (whole, i) => args[i] ?? whole);
  }

  named(key, args) {
    return (this.texts[key] ?? key).replace(/\{([a-z_]+)\}/g, (whole, name) => args[name] ?? whole);
  }

  counted(count, one, many) { return count === 1 ? this.t(one) : this.t(many, this.number(count)); }

  // Numbers, lengths and times.

  number(value, options) { return value.toLocaleString(this.locale, options); }

  percent(value) { return this.t('Percent', Math.round(Math.min(Math.max(value, 0), 999))); }

  bytes(count) {
    const units = ['B', 'KB', 'MB', 'GB', 'TB'];
    let value = Math.max(0, count), unit = 0;
    while (value >= 1024 && unit < units.length - 1) [value, unit] = [value / 1024, unit + 1];
    return this.number(value, {maximumFractionDigits: unit === 0 || value >= 10 ? 0 : 1, useGrouping: false}) + ' ' + units[unit];
  }

  // A running clock: "4:12" or "1:04:12".
  clock(seconds) {
    const all = Math.max(0, Math.floor(seconds)), two = n => String(n).padStart(2, '0');
    const [h, m, s] = [Math.floor(all / 3600), Math.floor(all / 60) % 60, all % 60];
    return h > 0 ? `${h}:${two(m)}:${two(s)}` : `${m}:${two(s)}`;
  }

  minutes(count) {
    const h = Math.floor(count / 60), m = count % 60;
    if (h === 0) return this.t('Duration_Minutes', m);
    return m === 0 ? this.t('Duration_Hours', h) : this.t('Duration_HoursMinutes', h, m);
  }

  // "45 sec", "30 min", "1 hr 30 min".
  length(seconds) {
    return seconds < 60 ? this.t('Duration_Seconds', Math.floor(Math.max(0, seconds))) : this.minutes(Math.round(seconds / 60));
  }

  // An estimate in whole minutes, rounded up.
  minutesUp(seconds) { return this.minutes(Math.max(1, Math.ceil(seconds / 60))); }

  ago(then, now) {
    const seconds = (now - then) / 1000;
    if (seconds < 60) return this.t('Ago_JustNow');
    if (seconds < 3600) return this.t('Ago_Minutes', Math.floor(seconds / 60));
    if (seconds < 86_400) return this.t('Ago_Hours', Math.floor(seconds / 3600));
    if (seconds < 172_800) return this.t('Ago_Yesterday');
    return this.t('Ago_Days', Math.floor(seconds / 86_400));
  }

  date(at, name, options) {
    this.dates[name] ??= new Intl.DateTimeFormat(this.locale, options);
    return this.dates[name].format(at);
  }

  timeOfDay(at) { return this.date(at, 'time', {timeStyle: 'short'}); }

  day(at) { return this.date(at, 'day', {dateStyle: 'medium'}); }

  // A day and time for a list: without the year while it is the current one, "24.12. 14:51".
  dateAndTime(at, now) {
    if (new Date(at).getFullYear() !== new Date(now).getFullYear()) return this.day(at) + ' ' + this.timeOfDay(at);
    this.dates.short ??= new Intl.DateTimeFormat(this.locale, {dateStyle: 'short'});
    const day = this.dates.short.formatToParts(at).filter(p => p.type !== 'year').map(p => p.value).join('');
    return day.replace(/^[./\- ]+|[/\- ]+$/g, '') + ' ' + this.timeOfDay(at);
  }

  // When a job ended or will: the time for today, with the date for another day.
  moment(at, now) { return startOfDay(at) === startOfDay(now) ? this.timeOfDay(at) : this.dateAndTime(at, now); }

  // The label under a bar of a chart.
  barLabel(start, unit) {
    switch (unit) {
      case 'hour': return String(new Date(start).getHours());
      case 'weekday': return this.date(start, unit, {weekday: 'short'}).replace(/\.$/, '');
      case 'day': return String(new Date(start).getDate());
      case 'week': return this.date(start, unit, {day: 'numeric', month: 'numeric'});
    }
    return this.date(start, 'month', {month: 'short'});
  }

  // What a bar covers, for the pointer.
  barSpan(start, unit) {
    if (unit === 'week') return this.t('Stats_From', this.day(start));
    return unit === 'month' ? this.date(start, 'year', {month: 'long', year: 'numeric'}) : this.barLabel(start, unit);
  }

  // Jobs.

  state(state) { return this.t(stateKeys[state] ?? 'State_Unknown'); }

  jobName(job) { return job.project ? job.title + separator + job.project : job.title; }

  place(job) { return job.device ?? (job.reused ? this.t('Reused') : '–'); }

  runningClock(job, now) {
    const ran = elapsed(job, now);
    return ran === null ? this.t('Preparing') : this.clock(ran);
  }

  // "about 4 min left", "longer than expected", or the time limit without a forecast.
  runningDetail(job, now) {
    const left = remaining(job, now);
    if (left !== null) return left > 0 ? this.t('AboutLeft', this.length(left)) : this.t('LongerThanExpected');
    return job.timeout ? this.t('Limit', this.length(job.timeout)) : '';
  }

  waitingReason(job) { return job.waitingReason || job.waiting.trim() ? this.reason(job.waitingReason, job.waiting) : ''; }

  // When an open job would be done on each device: "pc 18 min (waits 9 min) · mac 25 min (wakes up)".
  estimates(job) {
    const shown = this.shownEstimates(job);
    const parts = shown.filter(e => e.eligible).map(e => {
      const text = e.finish === null ? e.device : e.device + ' ' + this.minutesUp(e.finish);
      if (e.wake !== null) return this.t('Estimate_WakesUp', text);
      return e.busy && e.wait !== null ? this.t('Estimate_Waits', text, this.minutesUp(e.wait)) : text;
    });
    const not = shown.filter(e => !e.eligible).map(e => e.device);
    if (not.length) parts.push(this.t('Estimate_NotOn', not.join(', ')));
    const text = parts.join(separator);
    return text && isActive(job) ? this.t('Estimate_Elsewhere', text) : text;
  }

  shownEstimates(job) {
    if (job.state === 'queued') return job.estimates;
    return isActive(job) ? job.estimates.filter(e => e.device !== job.device) : [];
  }

  // What a job uses, what earlier runs needed, and what every device would have taken; null when there is
  // nothing to say.
  details(job, device) {
    const used = isActive(job) ? device?.usage[job.id] : null;
    const own = job.comparison.filter(e => e.device === job.device).map(e => this.ownLine(job, e)), needs = this.needs(job);
    const lines = [...own, ...job.comparison.filter(e => e.device !== job.device).map(e => this.otherLine(e))];
    return used || needs || lines.length ? {usage: used ? this.usage(used) : '', needs, lines} : null;
  }

  usage(used) {
    const one = {minimumFractionDigits: 1, maximumFractionDigits: 1};
    const cores = used.cpu_limit > 0
      ? this.t('OfCores', this.number(used.cpus, one), this.number(used.cpu_limit, {maximumFractionDigits: 1}))
      : this.t('Details_Cores', this.number(used.cpus, one));
    return cores + separator + (used.memory_limit > 0 ? this.t('OfMemory', this.bytes(used.memory), this.bytes(used.memory_limit)) : this.bytes(used.memory));
  }

  // "1.7 of 4 cores · 2.5 GB of 8 GB": what the hub plans with of what the job asks for.
  needs({needs}) {
    return [needs?.cpus > 0 && this.t('OfCores', this.decimal(needs.cpus), this.decimal(needs.asksCpus)),
      needs?.memory > 0 && this.t('OfMemory', this.bytes(needs.memory), this.bytes(needs.asksMemory))].filter(Boolean).join(separator);
  }

  ownLine(job, estimate) {
    const took = isEnded(job) ? job.run ?? (job.finished === null ? null : elapsed(job, job.finished)) : null;
    const time = took !== null ? this.t('Details_Took', this.length(took))
      : job.forecast ? this.t('Details_Expected', this.length(job.forecast)) : this.t('Details_NoHistory');
    return {device: job.device, own: true, time, note: this.runNote(estimate)};
  }

  otherLine(e) {
    const known = e.run !== null && e.run > 0 && e.basisCode?.code !== 'no_history';
    const note = !e.eligible && (e.reason || e.reasonCode) ? this.reason(e.reasonCode, e.reason)
      : e.wake !== null ? this.t('Details_Asleep') : e.busy ? this.t('Details_Busy') : '';
    return {device: e.device, own: false, time: known ? this.t('Details_About', this.length(e.run)) : this.t('Details_NoHistory'), note};
  }

  // Why a run takes longer or shorter than usual.

  // "usually 8 min, +4 min from other programs (60 %)", nothing when the hub knows no usual time.
  runNote(e) {
    if (!(e?.usual > 0) || e.basisCode?.code === 'no_history') return '';
    const named = e.factors.filter(({extra}) => Math.abs(extra) >= Math.max(leastFactor, e.usual / 20));
    return [this.t('Run_Usual', this.length(e.usual)),
      ...named.map(f => this.t(f.extra > 0 ? 'Run_More' : 'Run_Less', this.length(Math.abs(f.extra)), this.factorName(f)))].join(', ');
  }

  factorName({code, args}) {
    const key = code === 'jobs_beside' && args.jobs === '1' ? 'Code_jobs_beside_one' : 'Code_' + code;
    // One from a newer hub has no words here.
    return key in this.texts ? this.named(key, args.sensor ? {...args, sensor: this.sensorName(args.sensor)} : args) : code.replaceAll('_', ' ');
  }

  // For the pointer on a running job: the clock and what is left, the latest end, and what is usual.
  runningNote(job, now) {
    const late = job.ends !== null && job.endsLate > now && job.endsLate - job.ends >= leastDelay * 1000;
    return [[this.runningClock(job, now), this.runningDetail(job, now)].filter(Boolean).join(separator),
      late && this.t('Run_Late', this.moment(job.endsLate, now)), this.runNote(ownEstimate(job))].filter(Boolean).map(l => this.capital(l)).join('\n');
  }

  // When a running job will be done, nothing when nobody can tell. What it takes longer than usual stands
  // behind it, as with a train: "done by 14:53 (+4 min)".
  runningDone({job, left}, now) {
    if (left === null) return '';
    const finish = now + left * 1000, delay = delayOf(ownEstimate(job));
    return delay ? this.t('DoneBy_Later', this.moment(finish, now), this.length(delay)) : this.doneBy(finish, now);
  }

  // "Waiting for pc, its turn in about 12 min" or "pc: Paused", nothing when the reason names the device itself or
  // holds for all.
  waitsFor({waitingDevice: device, waitingReason: reason, waiting, estimates}) {
    if (!device || !reason || reason.args?.device) return '';
    if (reason.code !== 'busy') return device + ': ' + this.reason(reason, waiting);
    const wait = estimates.find(e => e.device === device)?.wait;
    return wait > 0 ? this.t('Queue_WaitsForUntil', device, this.minutesUp(wait)) : this.t('Queue_WaitsFor', device);
  }

  // What to know about a run on the chosen device: what is usual, and where it gets less than it asks for.
  assignForecast(job, e) {
    if (!e?.eligible) return '';
    const usual = delayOf(e) && this.runNote(e);
    return [usual && this.capital(usual) + '.', e.memory > 0 && this.t('Assign_GetsMemory', this.bytes(e.memory), this.bytes(job.memory)),
      e.cpus > 0 && this.t('Assign_GetsCores', this.decimal(e.cpus), this.decimal(job.cpus))].filter(Boolean).join('\n');
  }

  // The page Now.

  // What is wrong, or that nothing is.
  headline({situation, failures, stuck}) {
    if (situation === 'failed') return this.counted(failures.length, 'Now_OneFailed', 'Now_Failed');
    return situation === 'stuck' ? this.counted(stuck, 'Now_OneStuck', 'Now_Stuck') : this.t('Now_Fine');
  }

  // "3 jobs are computing, 2 are waiting. 9 done today."
  summary({running, waiting, done}) {
    const parts = [];
    if (running > 0) parts.push(this.counted(running, 'Now_OneRuns', 'Now_Run') + (waiting > 0 ? ', ' + this.counted(waiting, 'Now_OneWaits', 'Now_Wait') : '.'));
    else parts.push(waiting > 0 ? this.counted(waiting, 'Now_OneJobWaits', 'Now_JobsWait') : this.t('Now_NothingRuns'));
    if (done > 0) parts.push(this.t('Now_DoneToday', this.number(done)));
    return parts.join(' ');
  }

  // "Failed on pc · 5 min ago · exit code 1".
  failureDetail(job, now) {
    const parts = [job.device ? this.t('JobOnDevice', this.state(job.state), job.device) : this.state(job.state)];
    if (job.finished !== null) parts.push(this.ago(job.finished, now));
    if (job.state === 'failed' && job.exitCode !== null) parts.push(this.exitText(job.exitCode));
    return parts.join(separator);
  }

  // What an exit code says: 137 is a program stopped by force, as happens when memory runs out.
  exitText(code) { return code === 137 ? this.t('ExitMemory') : this.t('ExitCode', code); }

  // "done by 14:53", nothing when nobody can tell.
  doneBy(finish, now) { return finish === null ? '' : this.t('DoneBy', this.moment(finish, now)); }

  // Why a waiting job has not started. When no device fits it that comes first, with the reason once if it
  // is the same everywhere, else per device.
  queueReason({job, stuck}) {
    if (!stuck) return this.waitsFor(job) || this.waitingReason(job) || this.state(job.state);
    const reasons = countedFor(job).filter(e => e.reason || e.reasonCode).map(e => [e.device, this.reason(e.reasonCode, e.reason)]);
    const same = new Set(reasons.map(([, text]) => text)).size === 1;
    const why = reasons.length === 0 ? this.waitingReason(job) : same ? reasons[0][1] : reasons.map(r => r.join(': ')).join(', ');
    return why ? this.t('Stuck_Because', why) : this.t('Stuck_NoReason');
  }

  // "by hand: vps · put first", nothing when the hub decides alone.
  placementNote({placement}) {
    return [placement?.device && this.t('Placed_ByHand', placement.device), placement?.first && this.t('Placed_First')].filter(Boolean).join(separator);
  }

  more(count) { return this.counted(count, 'OneMore', 'More'); }

  // Assigning. An option is one of assignment() in control.js, null for "automatic".

  automaticDetail({best}) { return best ? this.t('Assign_AutomaticDetail', best.device, this.minutesUp(best.finish)) : this.t('Assign_AutomaticNone'); }

  // "free in 3 min · done in 5 min", or what keeps the job off the device. status is what the device does.
  assignDetail({kind, estimate: e}, status) {
    if (isBoundElsewhere(e)) return status;
    if (kind === 'blocked' || kind === 'impossible') return this.reason(e.reasonCode, e.reason);
    const first = kind === 'asleep' ? this.t('Assign_Asleep') : kind === 'free' ? this.t('Assign_Free')
      : e.wait > 0 ? this.t('Assign_FreeIn', this.minutesUp(e.wait)) : this.t('Assign_Busy');
    return e.finish === null ? first : first + separator + this.t('Assign_DoneIn', this.minutesUp(e.finish));
  }

  // What the button does with the chosen device.
  assignButton(option, force) {
    if (!option) return this.t('Assign_LetHub');
    const key = {asleep: 'Assign_Wake', free: 'Assign_Start'}[option.kind] ?? (force && option.canForce ? 'Assign_Anyway' : 'Assign_Reserve');
    return this.t(key, option.device);
  }

  // What the choice costs, before it is made.
  assignHint(option, best, force, status) {
    if (!option) return '';
    const forced = force && option.canForce;
    if (option.estimate?.reasonCode?.code === 'too_slow') return this.t('Assign_TooSlow', option.device);
    if (option.kind === 'busy' && forced) return this.t('Assign_SlowsOthers', option.device);
    if (option.kind === 'blocked') return this.t(forced ? 'Assign_StartsAnyway' : 'Assign_WaitsFor', option.device, this.assignDetail(option, status));
    return option.later && best ? this.t('Assign_Later', this.minutesUp(option.later), best.device) : '';
  }

  // The exception a device computes through.

  extensionName({until, tomorrow}) { return tomorrow ? this.t('Extend_Tomorrow', this.timeOfDay(until)) : this.timeOfDay(until); }

  // What an exception does and what comes after it.
  extendEffect(device, now) {
    const then = {'after-job': 'Extend_ThenAfterJob', now: 'Extend_ThenPaused'}[(extensionOf(device, now)?.then ?? device.paused)] ?? 'Extend_ThenNormal';
    return this.t('Extend_Meanwhile', device.name) + ' ' + this.t(then, device.name);
  }

  // "Exception until 01:00, set on mac", nothing without one.
  extensionNote(device, now) {
    const e = extensionOf(device, now);
    return e?.by ? this.t('Extended_By', this.timeOfDay(e.until), e.by) : this.extensionShort(device, now);
  }

  extensionShort(device, now) { return this.untilText('Extended', device, now); }

  // Beside the name of the device: "until 01:00".
  extensionMark(device, now) { return this.untilText('Extended_Short', device, now); }

  untilText(key, device, now) {
    const e = extensionOf(device, now);
    return e ? this.t(key, this.timeOfDay(e.until)) : '';
  }

  // Devices.

  deviceStatus(device, jobs, now) {
    switch (show(device)) {
      case 'new': return this.t('Device_NotSetUp');
      case 'offline': return this.t('Device_OfflineSince', this.ago(device.lastSeen, now));
      case 'paused': return this.t('Device_Paused');
      case 'blocked': return this.reason(device.blockedReason, device.blocked);
      case 'ready': return this.t('Device_Ready');
    }
    const job = jobs.find(j => device.running.includes(j.id));
    if (!job) return this.t('Device_Computing');
    const more = device.running.length - 1, name = this.jobName(job);
    return more === 0 ? name : more === 1 ? this.t('AndOneMore', name) : this.t('AndMore', name, more);
  }

  // The same, and for a full device when it has room again.
  deviceStatusWithRoom(device, jobs, now) {
    const status = this.deviceStatus(device, jobs, now), full = device.busyUntil > now && device.running.length > 0;
    return full ? status + separator + this.t('Device_RoomIn', this.minutesUp((device.busyUntil - now) / 1000)) : status;
  }

  // The busiest part of a device: "CPU 24 %" or "GPU 100 %".
  loadLabel({cpu, gpu}) { return gpu > cpu ? this.t('Gpu', this.percent(gpu)) : this.t('Cpu', this.percent(cpu)); }

  // Both parts, for the pointer.
  loadDetail({cpu, gpu}) { return this.t('Cpu', this.percent(cpu)) + (gpu === null ? '' : separator + this.t('Gpu', this.percent(gpu))); }

  // What a device has and how much of it is in use now.
  deviceFigures({cpu, cores, sensors, memory, disk}) {
    const said = (...parts) => parts.filter(Boolean).join(separator);
    const measured = name => name in sensors ? this.measured(name, sensors[name]) : '';
    const list = [[this.t('Device_Processor'), this.percent(cpu), said(cores > 0 && this.t('Device_Cores', cores), measured('cpu_temp'))]];
    if ('gpu_percent' in sensors) list.push([this.t('Device_Graphics'), this.percent(sensors.gpu_percent), said(measured('gpu_temp'), measured('gpu_watts'))]);
    if (memory.total > 0) list.push([this.t('Device_MemoryFree'), this.bytes(memory.free), this.t('Device_Of', this.bytes(memory.total))]);
    if (disk.free > 0) list.push([this.t('Device_DiskFree'), this.bytes(disk.free), disk.cache > 0 ? this.t('Device_Cache', this.bytes(disk.cache)) : '']);
    return list;
  }

  // What jobs may use of a device.
  deviceLimits({limits, cores, projects}) {
    const count = this.decimal(limits.cpus);
    return [
      [this.t('Device_LimitCores'), cores > 0 ? this.t('Device_OfTotal', count, cores) : count],
      [this.t('Device_Memory'), this.bytes(limits.memory)],
      [this.t('Device_Graphics'), this.t(limits.gpu ? 'Device_Yes' : 'Device_No')],
      [this.t('Device_LimitJobs'), this.jobCount(limits.jobs)],
      [this.t('Device_Projects'), projects.length ? projects.join(', ') : this.t('Device_AllProjects')],
    ];
  }

  // What the hub found out about how long jobs take on a device, the strongest first.
  deviceSlows({limits}, {slowdown, influences, runs}) {
    // A number stays together with its unit.
    const whole = text => text.replaceAll(' ', '\u{a0}');
    const found = influences.filter(i => Math.abs(i.effect) >= 0.01).sort((a, b) => Math.abs(b.effect) - Math.abs(a.effect)).slice(0, 3)
      .map(({sensor, effect, mean, spread}) => this.t(effect > 0 ? 'Device_Longer' : 'Device_Shorter', this.sensorName(sensor),
        whole(this.measured(sensor, mean + spread)), whole(this.measured(sensor, mean)), whole(this.percent(100 * Math.abs(effect)))));
    // A device that takes one job at a time never has two side by side.
    if (limits.jobs !== 1 && runs > 0 && slowdown >= 0.05) found.unshift(this.t('Device_Beside', whole(this.percent(100 * slowdown))));
    return found.length ? found : [this.t('Device_NothingSlows', this.number(runs))];
  }

  // A measured value in words; one this version does not know keeps the hub's name.
  sensorName(sensor) { return this.texts['Sensor_' + sensor] ?? sensor.replaceAll('_', ' '); }

  // A measured value with the unit its name implies.
  measured(sensor, value) {
    const unit = {temp: 'Device_Celsius', mhz: 'Device_Megahertz', watts: 'Device_Watts'}[sensor.split('_').at(-1)];
    if (unit) return this.t(unit, this.number(value, {maximumFractionDigits: 0}));
    if (sensor === 'memory' || sensor.endsWith('_percent')) return this.percent(value);
    if (['disk_read', 'disk_write', 'net_in', 'net_out', 'swap_io'].includes(sensor)) return this.t('Device_PerSecond', this.bytes(value));
    if (['mem_free', 'mem_cached', 'host_mem_free', 'swap_used', 'disk_free', 'gpu_mem_used'].includes(sensor)) return this.bytes(value);
    return this.decimal(value);
  }

  decimal(value) { return this.number(value, {maximumFractionDigits: 1}); }

  curveName(name) { return name === 'memory' ? this.t('Device_Memory') : name.slice(0, 3).toUpperCase(); }

  // "14:20: CPU 24 % · GPU 100 %", null where nothing was measured.
  curveTip(span, at, lines, i) {
    const parts = lines.filter(l => l.points[i] !== null).map(l => this.curveName(l.name) + ' ' + this.measured(l.name, l.points[i]));
    if (parts.length === 0) return null;
    return (span === 'week' ? this.barLabel(at, 'weekday') + ' ' : '') + this.timeOfDay(at) + ': ' + parts.join(separator);
  }

  // The history and the statistics.

  // "21 to 40 of 147"; "of more than 1,000" while the hub has rows that were not asked for yet.
  pageRange(page, size, rows, more) {
    return this.t(more ? 'PageRangeMore' : 'PageRange', this.number((page - 1) * size + 1), this.number(Math.min(page * size, rows)), this.number(rows));
  }

  range(days) { return days === null ? this.t('Span_All') : days === 1 ? this.t('Period_Today') : this.t('Span_Days', days); }

  jobCount(count) { return this.counted(count, 'Stats_OneJob', 'Stats_JobCount'); }

  // "Compute time today", "… in the last 7 days" or "… since Dec 17, 2026".
  statisticsTitle({range, days, since}) {
    if (range === 'today') return this.t('Chart_Today');
    if (range !== 'all') return this.t('Stats_ChartDays', days);
    return since === null ? this.t('Kpi_Computed') : this.t('Stats_ChartSince', this.day(since));
  }

  // The day, or today the hour, that computed most.
  busiest({range, busiest}) {
    if (!busiest) return '';
    return range === 'today' ? this.t('Stats_BusiestHour', this.timeOfDay(busiest.start), this.length(busiest.total))
      : this.t('Stats_BusiestDay', this.day(busiest.start), this.length(busiest.total));
  }

  statisticsFigures(m) {
    const none = this.t('Kpi_NoJobs');
    const spread = m.range === 'today' ? this.t('Stats_DevicesUsed', m.devices.filter(d => d.jobs > 0).length, m.devices.length)
      : this.t('Stats_PerActiveDay', this.decimal(m.count / Math.max(1, m.activeDays)));
    const list = [
      [this.t('Jobs'), this.number(m.count), m.count > 0 ? spread : none],
      [this.t('Kpi_Computed'), m.compute > 0 ? this.length(m.compute) : '–', m.count > 0 ? this.t('Stats_PerJob', this.length(m.compute / m.count)) : none],
      m.counted === 0 ? [this.t('Kpi_Succeeded'), '–', none]
        : [this.t('Kpi_Succeeded'), this.percent(m.succeeded / m.counted * 100), m.failed ? this.t('Kpi_Failed', this.number(m.failed)) : this.t('Kpi_NoneFailed')],
    ];
    if (m.saved > 0) list.push([this.t('Kpi_Faster'), this.length(m.saved), this.t('Kpi_FasterDetail')]);
    return list;
  }

  // "on 5 of 7 days", "not used", or nothing for a single day.
  used({jobs, activeDays}, days) {
    if (jobs === 0) return this.t('Stats_Unused');
    return days > 1 ? this.t('Stats_ActiveDays', activeDays, days) : '';
  }

  // Why a device takes no job, or a job has no device. A code this version does not know shows the hub's
  // own words.
  reason(reason, text) {
    const plain = (text ?? '').trim(), words = this.capital(plain);
    if (!reason) return words;
    const args = {...reason.args ?? {}};
    if (reason.code === 'other') return this.reason(null, args.text ?? plain);
    if (reason.code === 'disk_low') for (const key of ['free', 'need']) args[key] = this.humanBytes(args[key]);
    const key = 'Code_' + reason.code;
    if (!(key in this.texts)) return words || reason.code;
    const said = this.named(args.runs === '1' && key + '_one' in this.texts ? key + '_one' : key, args);
    return args.runs && args.passed === '0' ? this.named('Code_none_passed', {text: said}) : said;
  }

  capital(text) { return text.charAt(0).toLocaleUpperCase(this.locale) + text.slice(1); }

  // A size the hub wrote as "4.0 GiB", in the number format of the browser.
  humanBytes(text) {
    const m = /^(\d+(?:\.\d+)?) (GiB|MiB|B)$/.exec(text ?? '');
    return m ? this.bytes(Number(m[1]) * {GiB: 2 ** 30, MiB: 2 ** 20, B: 1}[m[2]]) : text ?? '';
  }

  // Why something did not work.
  problem(error) {
    if (error.code === 'stopped') return this.t('Web_Stopped');
    // The hub's own refusals say what was wrong.
    if (error.code === 'not_possible' && error.reason) return this.reason(error.reason, '');
    const key = problemKeys[error.code];
    return key ? this.t(key) : this.t('Web_Error', error.status || error.code || '?');
  }
}
