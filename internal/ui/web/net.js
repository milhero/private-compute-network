// Asks the hub, through the server these pages come from, and keeps what is known of the network.
import {joined, ranges, startOfDay} from './model.js';
import {isEnded, readDevice, readJob, readMeasured, readStats} from './read.js';

const pollEvery = 5_000, fresh = 30_000, keep = 300_000, page = 1000;
const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
// The hub counts 366 days at once at most.
const year = 365, mostYears = 20;

export class Problem extends Error {
  // reason is what the hub gives as a code beside a refusal.
  constructor(code, status = 0, reason = null) {
    super(code || String(status));
    Object.assign(this, {code, status, reason});
  }
}

export class Net {
  // changed is called whenever there is something new to show.
  constructor(token, changed) {
    this.token = token;
    this.changed = changed;
    // starting, connected, hub (away), stopped (the server is gone) or denied
    this.connection = 'starting';
    this.members = [];
    this.jobs = [];
    this.updated = null;
    this.answers = new Map();
    this.shown = new Map();
    this.revision = 0;
  }

  get connected() { return this.connection === 'connected'; }

  async request(method, path, {body, signal, keepalive} = {}) {
    const headers = {Authorization: 'Bearer ' + this.token};
    if (body) headers['Content-Type'] = 'application/json';
    let answer;
    try {
      answer = await fetch(path, {method, headers, signal, keepalive, body: body && JSON.stringify(body), cache: 'no-store'});
    } catch (error) {
      if (error.name === 'AbortError') throw error;
      throw new Problem('stopped');
    }
    if (answer.ok) return answer;
    const said = await answer.json().catch(() => ({}));
    throw new Problem(said.code ?? '', answer.status, said.reason);
  }

  async get(path) { return (await this.request('GET', path)).json(); }

  async send(method, path, body) {
    const answer = await this.request(method, path, {body});
    return answer.status === 204 ? null : answer.json().catch(() => null);
  }

  start() {
    const poll = async () => {
      if (document.visibilityState === 'visible') await this.refresh();
      setTimeout(poll, pollEvery);
    };
    poll();
    this.follow();
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'visible') this.refresh();
      // A browser opens only a few connections to one server, for all its tabs together. A tab nobody
      // looks at gives its own back.
      else this.stream?.abort();
      this.seen?.();
    });
  }

  // Resolves once the tab is in view.
  visible() {
    return document.visibilityState === 'visible' ? null : new Promise(done => { this.seen = () => { if (document.visibilityState === 'visible') done(); }; });
  }

  async refresh() {
    try {
      const [members, jobs] = await Promise.all([this.get('/v1/devices'), this.get('/v1/jobs?limit=200')]);
      this.members = (members ?? []).map(readDevice);
      const before = new Map(this.jobs.map(j => [j.id, j]));
      this.jobs = (jobs ?? []).map(readJob);
      if (this.jobs.some(j => isEnded(j) && before.has(j.id) && !isEnded(before.get(j.id)))) this.outdated();
      this.updated = Date.now();
      this.connection = 'connected';
    } catch (error) {
      this.connection = error.code === 'stopped' ? 'stopped' : error.code === 'session' ? 'denied' : 'hub';
    }
    this.changed();
  }

  // Hears of changes as they happen. When the stream breaks off it is opened again, after a longer wait
  // each time it does so at once.
  async follow() {
    for (let wait = 1000; ; wait = Math.min(wait * 2, 60_000)) {
      await this.visible();
      let opened = 0;
      this.stream = new AbortController();
      try {
        const answer = await this.request('GET', '/v1/events', {signal: this.stream.signal});
        opened = Date.now();
        await this.refresh();
        await eachEvent(answer.body, event => this.apply(event));
      } catch {
        // refresh says what is wrong.
      }
      if (this.stream.signal.aborted) {
        wait = 500;
        continue;
      }
      if (opened && Date.now() - opened > 30_000) wait = 1000;
      await new Promise(done => setTimeout(done, wait * (0.8 + 0.4 * Math.random())));
    }
  }

  apply(event) {
    if (event.device) {
      const device = readDevice(event.device);
      const i = this.members.findIndex(d => d.name === device.name);
      if (i < 0) this.members.push(device);
      else this.members[i] = device;
    }
    if (event.job) this.put(readJob(event.job));
    this.changed();
  }

  put(job) {
    const before = this.jobs.find(j => j.id === job.id);
    // An event carries a job without its outlook; the last one stands until the next list.
    if (before && !isEnded(job) && job.estimates.length === 0) {
      job.estimates = before.estimates;
      job.needs ??= before.needs;
      // The end belongs to one start of the job.
      if (job.started === before.started) [job.ends, job.endsLate] = [job.ends ?? before.ends, job.endsLate ?? before.endsLate];
      if (job.state === 'queued' && !job.waiting) [job.waiting, job.waitingReason, job.waitingDevice] = [before.waiting, before.waitingReason, before.waitingDevice];
    }
    this.jobs = [job, ...this.jobs.filter(j => j.id !== job.id)].sort((a, b) => (b.created ?? 0) - (a.created ?? 0));
    if (before && isEnded(job) && !isEnded(before)) this.outdated();
  }

  // A job ended, so figures and lists are asked for again. Several often end together.
  outdated() {
    this.soon ??= setTimeout(() => {
      this.soon = null;
      this.revision++;
      this.changed();
    }, 2000);
  }

  retry() {
    this.revision++;
    this.changed();
  }

  // The answer to a question a page has, as far as it is known: {value, problem}. It is asked again when
  // it is old or a job has ended since.
  use(key, load) {
    const now = Date.now();
    let known = this.answers.get(key);
    if (!known) {
      this.answers.set(key, known = {at: 0, revision: -1});
      for (const [k, a] of this.answers) if (a !== known && now - a.used > keep) this.answers.delete(k);
    }
    known.used = now;
    if (!known.asking && (known.revision !== this.revision || now - known.at > fresh)) {
      known.asking = true;
      const revision = this.revision;
      load().then(value => Object.assign(known, {value, problem: null}), problem => Object.assign(known, {problem}))
        .then(() => {
          Object.assign(known, {asking: false, at: Date.now(), revision});
          this.changed();
        });
    }
    return known;
  }

  // The same for a page that is asked for something else, such as a longer time: until that is there, the
  // answer before it stays.
  useNext(place, key, load) {
    const known = this.use(key, load);
    if (known.value !== undefined || known.problem) this.shown.set(place, known);
    return this.shown.get(place) ?? known;
  }

  async stats({from, to, bucket}) {
    return readStats(await this.get('/v1/stats?' + new URLSearchParams({from: new Date(from).toISOString(), to: new Date(to).toISOString(), bucket, tz: zone, group: 'device'})));
  }

  // What each device did in a range of days. Everything is asked for year by year, back to one without a
  // job.
  async statsOf(range, now) {
    const parts = [], days = ranges[range] ?? year;
    let to = startOfDay(now, 1);
    do {
      const from = startOfDay(to, -days);
      parts.unshift(await this.stats({from, to, bucket: range === 'today' ? 'hour' : 'day'}));
      to = from;
    } while (range === 'all' && parts[0].totals.length > 0 && parts.length < mostYears);
    return joined(parts);
  }

  async measured(device, hours, values) {
    return readMeasured(await this.get(`/v1/devices/${encodeURIComponent(device)}/measurements?` + new URLSearchParams({hours, values})));
  }

  async jobList(filter) {
    const query = new URLSearchParams();
    for (const [name, value] of Object.entries(filter)) {
      if (value !== null && value !== undefined && value !== '') query.set(name, name === 'since' || name === 'until' ? new Date(value).toISOString() : value);
    }
    return ((await this.get('/v1/jobs?' + query)) ?? []).map(readJob);
  }

  async everyJob(since, most) {
    const all = [];
    for (let before; all.length < most;) {
      const jobs = await this.jobList({since, before, limit: page});
      all.push(...jobs);
      if (jobs.length < page) break;
      before = jobs.at(-1).id;
    }
    return all.slice(0, most);
  }

  // Reads a log as it is written; it ends with the job.
  async log(id, signal, take) {
    const answer = await this.request('GET', `/v1/jobs/${encodeURIComponent(id)}/logs?follow=1`, {signal});
    const reader = answer.body.getReader(), decoder = new TextDecoder();
    for (;;) {
      const {done, value} = await reader.read();
      if (done) return;
      take(decoder.decode(value, {stream: true}));
    }
  }
}

async function eachEvent(body, take) {
  const reader = body.getReader(), decoder = new TextDecoder();
  for (let rest = ''; ;) {
    const {done, value} = await reader.read();
    if (done) return;
    const blocks = (rest + decoder.decode(value, {stream: true})).split('\n\n');
    rest = blocks.pop();
    for (const block of blocks) {
      const data = block.split('\n').filter(l => l.startsWith('data:')).map(l => l.slice(5).trim()).join('\n');
      if (data) take(JSON.parse(data));
    }
  }
}
