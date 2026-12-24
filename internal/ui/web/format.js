// Every sentence and number the pages show. The words come from texts.js, dates and numbers follow the
// language of the browser. The rules are those of the desktop apps (PCNKit/Display/Texts.swift).
import {elapsed, isActive, isEnded} from './read.js';
import {show} from './model.js';

export const separator = ' · ';

const stateKeys = {
  queued: 'State_Queued', assigned: 'State_Assigned', running: 'State_Running', succeeded: 'State_Succeeded',
  failed: 'State_Failed', cancelled: 'State_Cancelled', timed_out: 'State_TimedOut', lost: 'State_Lost',
};

const problemKeys = {
  hub_unreachable: 'Load_HubUnreachable', not_wakeable: 'Load_NotWakeable', forbidden: 'Web_Forbidden',
  not_found: 'Load_NotFound', conflict: 'Load_Conflict', name_taken: 'Load_NameTaken',
};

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

  // A rough span in its largest unit.
  span(seconds) {
    seconds = Math.max(0, seconds);
    if (seconds < 60) return this.t('Duration_Seconds', Math.floor(seconds));
    if (seconds < 3600) return this.t('Duration_Minutes', Math.floor(seconds / 60));
    return this.t('Duration_Hours', Math.floor(seconds / 3600));
  }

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

  timeOfDay(at) { return this.date(at, 'time', {hour: 'numeric', minute: '2-digit'}); }

  day(at) { return this.date(at, 'day', {dateStyle: 'medium'}); }

  // When a job started or ended: the time for today, with the date for another day.
  moment(at, now) {
    if (new Date(at).toDateString() === new Date(now).toDateString()) return this.timeOfDay(at);
    return this.date(at, 'moment', {day: 'numeric', month: 'numeric', year: 'numeric', hour: 'numeric', minute: '2-digit'});
  }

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

  delta(count, period) {
    const signed = (count > 0 ? '+' : count < 0 ? '−' : '±') + Math.abs(count);
    return this.t({today: 'Delta_Today', week: 'Delta_Week', month: 'Delta_Month'}[period], signed);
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
    const ran = elapsed(job, now);
    if (job.forecast && ran !== null) return ran < job.forecast ? this.t('AboutLeft', this.length(job.forecast - ran)) : this.t('LongerThanExpected');
    return job.timeout ? this.t('Limit', this.length(job.timeout)) : '';
  }

  waitingFor(job, now) { return job.created === null ? '' : this.t('Waiting', this.span((now - job.created) / 1000)); }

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

  estimateReasons(job) {
    return this.shownEstimates(job).filter(e => !e.eligible && (e.reason || e.reasonCode))
      .map(e => e.device + ': ' + this.reason(e.reasonCode, e.reason)).join('\n');
  }

  shownEstimates(job) {
    if (job.state === 'queued') return job.estimates;
    return isActive(job) ? job.estimates.filter(e => e.device !== job.device) : [];
  }

  // What a job uses, and what every device would have taken; null when there is nothing to say.
  details(job, device) {
    const used = isActive(job) ? device?.usage[job.id] : null;
    const own = job.comparison.some(e => e.device === job.device) ? [this.ownLine(job)] : [];
    const lines = [...own, ...job.comparison.filter(e => e.device !== job.device).map(e => this.otherLine(e))];
    return used || lines.length ? {usage: used ? this.usage(used) : '', lines} : null;
  }

  usage(used) {
    const one = {minimumFractionDigits: 1, maximumFractionDigits: 1};
    const cores = used.cpu_limit > 0
      ? this.t('OfCores', this.number(used.cpus, one), this.number(used.cpu_limit, {maximumFractionDigits: 1}))
      : this.t('Details_Cores', this.number(used.cpus, one));
    return cores + separator + (used.memory_limit > 0 ? this.t('OfMemory', this.bytes(used.memory), this.bytes(used.memory_limit)) : this.bytes(used.memory));
  }

  ownLine(job) {
    const took = isEnded(job) ? job.run ?? (job.finished === null ? null : elapsed(job, job.finished)) : null;
    const time = took !== null ? this.t('Details_Took', this.length(took))
      : job.forecast ? this.t('Details_Expected', this.length(job.forecast)) : this.t('Details_NoHistory');
    return {device: job.device, own: true, time, note: ''};
  }

  otherLine(e) {
    const known = e.run !== null && e.run > 0 && e.basisCode?.code !== 'no_history';
    const note = !e.eligible && (e.reason || e.reasonCode) ? this.reason(e.reasonCode, e.reason)
      : e.wake !== null ? this.t('Details_Asleep') : e.busy ? this.t('Details_Busy') : '';
    return {device: e.device, own: false, time: known ? this.t('Details_About', this.length(e.run)) : this.t('Details_NoHistory'), note};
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

  // What a device has and how much of it is in use now.
  deviceFigures({cpu, cores, sensors, memory, disk}) {
    const said = (...parts) => parts.filter(Boolean).join(separator);
    const measured = name => name in sensors ? this.measured(name, sensors[name]) : '';
    const list = [[this.t('Device_Processor'), this.percent(cpu), said(cores > 0 && this.t('Device_Cores', cores), measured('cpu_temp'))]];
    if ('gpu_percent' in sensors) list.push([this.t('Device_Graphics'), this.percent(sensors.gpu_percent), said(measured('gpu_temp'), measured('gpu_watts'))]);
    if (memory.total > 0) list.push([this.t('Device_MemoryFree'), this.bytes(memory.free), this.t('Device_Of', this.bytes(memory.total))]);
    if (disk.free > 0) list.push([this.t('Device_DiskFree'), this.bytes(disk.free), disk.cache > 0 ? this.t('Device_Cache', this.bytes(disk.cache)) : '\u{a0}']);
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
      [this.t('Nav_Projects'), projects.length ? projects.join(', ') : this.t('Device_AllProjects')],
    ];
  }

  // What the hub found out about how long jobs take on a device, the strongest first.
  deviceSlows({limits}, {slowdown, influences, runs}) {
    // A number stays together with its unit.
    const whole = text => text.replaceAll(' ', '\u{a0}');
    const found = influences.filter(i => Math.abs(i.effect) >= 0.01).sort((a, b) => Math.abs(b.effect) - Math.abs(a.effect)).slice(0, 3)
      .map(({sensor, effect, mean, spread}) => this.t(effect > 0 ? 'Device_Longer' : 'Device_Shorter', this.texts['Sensor_' + sensor] ?? sensor.replaceAll('_', ' '),
        whole(this.measured(sensor, mean + spread)), whole(this.measured(sensor, mean)), whole(this.percent(100 * Math.abs(effect)))));
    // A device that takes one job at a time never has two side by side.
    if (limits.jobs !== 1 && runs > 0 && slowdown >= 0.05) found.unshift(this.t('Device_Beside', whole(this.percent(100 * slowdown))));
    return found.length ? found : [this.t('Device_NothingSlows', this.number(runs))];
  }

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

  // Statistics.

  range(days) { return days === null ? this.t('Span_All') : days === 1 ? this.t('Period_Today') : this.t('Span_Days', days); }

  jobCount(count) { return count === 1 ? this.t('Stats_OneJob') : this.t('Stats_JobCount', this.number(count)); }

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
        : [this.t('Kpi_Succeeded'), this.percent(m.succeeded / m.counted * 100), m.failed ? this.t('Kpi_Failed', this.number(m.failed)) : this.t('Kpi_NoneFailed'), m.failed ? 'bad' : 'soft'],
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
    const plain = (text ?? '').trim(), words = plain.charAt(0).toLocaleUpperCase(this.locale) + plain.slice(1);
    if (!reason) return words;
    const args = {...reason.args ?? {}};
    if (reason.code === 'other') return this.reason(null, args.text ?? plain);
    if (reason.code === 'disk_low') for (const key of ['free', 'need']) args[key] = this.humanBytes(args[key]);
    const key = 'Code_' + reason.code;
    if (!(key in this.texts)) return words || reason.code;
    return this.named(args.runs === '1' && key + '_one' in this.texts ? key + '_one' : key, args);
  }

  // A size the hub wrote as "4.0 GiB", in the number format of the browser.
  humanBytes(text) {
    const m = /^(\d+(?:\.\d+)?) (GiB|MiB|B)$/.exec(text ?? '');
    return m ? this.bytes(Number(m[1]) * {GiB: 2 ** 30, MiB: 2 ** 20, B: 1}[m[2]]) : text ?? '';
  }

  // Why something did not work.
  problem(error) {
    if (error.code === 'stopped') return this.t('Web_Stopped');
    const key = problemKeys[error.code];
    return key ? this.t(key) : this.t('Web_Error', error.status || error.code || '?');
  }
}
