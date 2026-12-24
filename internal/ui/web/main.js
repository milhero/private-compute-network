// Starts the pages: trades the key in the address for a token, keeps what is open and draws it.
import {draw, h} from './dom.js';
import {texts} from './texts.js';
import {Format} from './format.js';
import {Net} from './net.js';
import {Log} from './log.js';
import {tips} from './charts.js';
import {button} from './parts.js';
import {nowPage} from './now.js';
import {History} from './history.js';
import {statisticsPage} from './statistics.js';
import {devicePage} from './device.js';
import {sidebarView} from './devices.js';
import {allowed} from './control.js';
import {sidebar} from './model.js';
import {isActive, isEnded} from './read.js';

const pages = {
  now: ['Nav_Now', nowPage], history: ['Nav_History', app => app.history.page()], statistics: ['Nav_Statistics', statisticsPage], device: [null, devicePage],
};

const locale = navigator.languages.find(l => l.slice(0, 2) in texts) ?? 'en';
const f = new Format(texts[locale.slice(0, 2)], locale);
const root = document.getElementById('app');
const isKey = text => /^[0-9a-f]{64}$/.test(text);

// The failed jobs somebody is done with, kept in this browser.
const settledKey = 'settled', mostSettled = 100;
function settledBefore() {
  try {
    return new Set(JSON.parse(localStorage.getItem(settledKey)) ?? []);
  } catch {
    return new Set();
  }
}

class App {
  constructor(net, info) {
    // over is the panel or menu that is open, see panels.js.
    Object.assign(this, {net, info, f, now: Date.now(), known: null, note: null, over: null, settled: settledBefore()});
    this.state = {page: 'now', device: null, range: 'week', span: 'day', details: null, log: null, allQueued: false, projects: new Set(), cancelling: null, managing: null};
    this.history = new History(this);
  }

  set(change) {
    Object.assign(this.state, change);
    this.redraw();
  }

  // Several changes at once are drawn once, and nothing is drawn while nobody looks.
  redraw() {
    this.due ??= requestAnimationFrame(() => {
      this.due = null;
      this.draw();
    });
  }

  // The page that is open, as the address has it.
  get place() { return this.state.page === 'device' ? 'device/' + encodeURIComponent(this.state.device) : this.state.page; }

  // The log beside the page that is open. The focus goes there and comes back once it closes.
  openLog(job) {
    this.known = job;
    if (!this.state.log) this.from = document.activeElement;
    location.hash = this.place + '/' + encodeURIComponent(job.id);
  }

  closeLog() {
    location.hash = this.place;
    if (this.from?.isConnected) this.from.focus();
  }

  show(panel) {
    this.over = panel;
    this.redraw();
  }

  settle(ids) {
    this.settled = new Set([...this.settled, ...ids].slice(-mostSettled));
    try {
      localStorage.setItem(settledKey, JSON.stringify([...this.settled]));
    } catch {
      // Without a place to keep them they are settled until the page closes.
    }
    this.redraw();
  }

  // The history with nothing but the runs somebody asked for.
  showRuns(filter) {
    this.history.choose({project: null, device: null, outcome: null, ...filter});
    location.hash = 'history';
  }

  // The address says which page and which log are open.
  follow() {
    const hash = location.hash.slice(1);
    if (isKey(hash)) return location.reload();
    const [page, ...rest] = hash.split('/').map(decodeURIComponent);
    const device = page === 'device' && rest.shift() || null, [id] = rest;
    let {log} = this.state;
    if (log?.id !== id) {
      log?.close();
      log = id ? new Log(this, id, [this.known, ...this.net.jobs].find(j => j?.id === id)) : null;
    }
    this.set({page: page in pages && (device || page !== 'device') ? page : 'now', device, log});
  }

  // Why the pages show nothing new.
  trouble() {
    const {connection, updated} = this.net;
    if (connection === 'stopped') return {title: f.t('Web_Stopped'), detail: f.t('Web_StoppedDetail')};
    return {title: f.t('Header_HubUnreachable'), detail: updated ? f.t('Subtitle_LastKnown', f.timeOfDay(updated)) : ''};
  }

  // Runs what a click asked for and shows what came of it. When it did not work, say puts the reason in words.
  async attempt(action, say = why => why) {
    try {
      await action();
    } catch (error) {
      clearTimeout(this.quiet);
      this.note = say(f.problem(error));
      this.quiet = setTimeout(() => {
        this.note = null;
        this.redraw();
      }, 8000);
    }
    await this.net.refresh();
  }

  cancel(job) { this.set({cancelling: job}); }

  closeManaging() {
    this.state.managing.close();
    this.set({managing: null});
  }

  cancelView(asked) {
    const job = this.net.jobs.find(j => j.id === asked.id) ?? asked;
    const close = () => this.set({cancelling: null});
    if (isEnded(job)) this.state.cancelling = null;
    return !isEnded(job) && h('dialog', {key: 'cancelling', class: 'box', 'aria-labelledby': 'cancelling', drawn: el => { if (!el.open) el.showModal(); }, oncancel: e => { e.preventDefault(); close(); }},
      h('h2', {id: 'cancelling'}, f.t('CancelJob_Title', job.title)),
      isActive(job) && job.device && h('p', null, f.t('CancelJob_Body', job.device)),
      h('div', {class: 'actions'}, button(f.t('CancelJob_Keep'), close, 'quiet'), button(f.t('CancelJob_Confirm'), () => {
        close();
        this.attempt(() => this.net.send('POST', `/v1/jobs/${encodeURIComponent(job.id)}/cancel`), why => f.t('CancelJob_Failed', why));
      }, 'danger')));
  }

  draw() {
    const {state, net} = this;
    this.now = Date.now();
    if (net.connection === 'denied') return welcome(false);
    // In the order of the sidebar, wherever devices are listed.
    this.devices = sidebar({devices: net.members, self: this.info.device});
    this.can = allowed(net.members.find(d => d.name === this.info.device));
    const [title, page] = pages[state.page];
    document.title = (title ? f.t(title) : state.device) + ' – Private Compute Network';
    draw(root, [
      sidebarView(this), page(this), state.log?.view(),
      state.managing?.view(), state.cancelling && this.cancelView(state.cancelling), this.over?.view(),
      this.note && h('p', {key: 'note', class: 'toast', role: 'alert'}, this.note),
    ].filter(Boolean));
  }

  start() {
    this.net.start();
    this.follow();
    addEventListener('hashchange', () => this.follow());
    addEventListener('keydown', e => {
      if (e.key === 'Escape' && this.state.log && !document.querySelector('dialog')) this.closeLog();
    });
    addEventListener('pagehide', () => this.state.managing?.close());
    // The clocks of running jobs, and "2 min ago".
    let last = 0;
    setInterval(() => {
      if (this.net.jobs.some(isActive) || Date.now() - last > 20_000) {
        last = Date.now();
        this.redraw();
      }
    }, 1000);
  }
}

// What stands here without a network to show: the address was used, or pcn ui is gone.
function welcome(stopped) {
  document.title = 'Private Compute Network';
  draw(root, [h('main', {key: 'welcome', class: 'welcome'}, h('img', {src: 'icon.svg', alt: ''}),
    h('h1', null, f.t(stopped ? 'Web_Stopped' : 'Web_Used')), h('p', null, f.t(stopped ? 'Web_StoppedDetail' : 'Web_UsedDetail')))]);
}

async function start() {
  document.documentElement.lang = locale;
  document.body.append(tips());
  let token = sessionStorage.getItem('token');
  const key = location.hash.slice(1);
  if (isKey(key)) {
    // The key works once. It does not stay in the address or the history of the browser.
    history.replaceState(null, '', '#now');
    const answer = await fetch('/session', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({key})}).catch(() => null);
    if (answer?.ok) {
      ({token} = await answer.json());
      sessionStorage.setItem('token', token);
    }
  }
  let app;
  const net = new Net(token, () => app?.redraw());
  try {
    app = new App(net, await net.get('/info'));
  } catch (error) {
    addEventListener('hashchange', () => isKey(location.hash.slice(1)) && location.reload());
    return welcome(error.code === 'stopped');
  }
  app.start();
}

start();
