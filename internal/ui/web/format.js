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

  // The label under a bar of the chart: the hour, the day of the week or, for a month, the day.
  barLabel(start, bucket, month) {
    const d = new Date(start);
    if (bucket === 'hour') return String(d.getHours());
    return month ? String(d.getDate()) : this.date(start, 'weekday', {weekday: 'short'}).replace(/\.$/, '');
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
