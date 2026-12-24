// Starts the pages: trades the key in the address for a token, keeps what is open and draws it.
import {draw, h} from './dom.js';
import {texts} from './texts.js';
import {Format} from './format.js';
import {Net} from './net.js';
import {Log} from './log.js';
import {tips} from './charts.js';
import {button} from './parts.js';
import {History, jobsPage, overviewPage, projectsPage} from './pages.js';
import {statisticsPage} from './statistics.js';
import {devicePage} from './device.js';
import {devicesOf, sidebarView} from './devices.js';
import {isActive, isEnded} from './read.js';

const pages = {
  overview: ['Nav_Overview', overviewPage], jobs: ['Jobs', jobsPage],
  history: ['Nav_History', app => app.history.page()], projects: ['Nav_Projects', projectsPage],
  statistics: ['Nav_Statistics', statisticsPage], device: [null, devicePage],
};

const locale = navigator.languages.find(l => l.slice(0, 2) in texts) ?? 'en';
const f = new Format(texts[locale.slice(0, 2)], locale);
const root = document.getElementById('app');
const isKey = text => /^[0-9a-f]{64}$/.test(text);

class App {
  constructor(net, info) {
    Object.assign(this, {net, info, f, now: Date.now(), known: null, note: null});
    this.state = {page: 'overview', device: null, period: 'today', range: 'week', span: 'day', details: null, log: null, cancelling: null, managing: null};
    this.history = new History(this);
    this.showLog = job => this.open(isEnded(job) ? 'history' : 'jobs', job);
    this.openLog = job => this.open(this.place, job);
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

  open(place, job) {
    this.known = job;
    location.hash = place + '/' + encodeURIComponent(job.id);
  }

  closeLog() { location.hash = this.place; }

  // The history with nothing but the runs somebody asked for.
  showRuns(filter) {
    this.history.choose({project: null, device: null, state: null, ...filter});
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
    this.set({page: page in pages && (device || page !== 'device') ? page : 'overview', device, log});
  }

  get scrolled() { return root.querySelector('main')?.scrollTop ?? 0; }

  // Why the pages show nothing new.
  trouble() {
    const {connection, updated} = this.net;
    if (connection === 'stopped') return {title: f.t('Web_Stopped'), detail: f.t('Web_StoppedDetail')};
    return {title: f.t('Header_HubUnreachable'), detail: updated ? f.t('Subtitle_LastKnown', f.timeOfDay(updated)) : f.t('Devices_WithoutHub')};
  }

  // Runs what a click asked for, and says so when it did not work.
  async attempt(action) {
    try {
      await action();
    } catch (error) {
      clearTimeout(this.quiet);
      this.note = f.problem(error);
      this.quiet = setTimeout(() => {
        this.note = null;
        this.redraw();
      }, 8000);
    }
    this.redraw();
  }

  closeManaging() {
    this.state.managing.close();
    this.set({managing: null});
  }

  cancelView(asked) {
    const job = this.net.jobs.find(j => j.id === asked.id) ?? asked;
    const close = () => this.set({cancelling: null});
    if (isEnded(job)) this.state.cancelling = null;
    return !isEnded(job) && h('dialog', {key: 'cancelling', 'aria-labelledby': 'cancelling', drawn: el => { if (!el.open) el.showModal(); }, oncancel: e => { e.preventDefault(); close(); }},
      h('h2', {id: 'cancelling'}, f.t('CancelJob_Title', job.title)),
      isActive(job) && job.device && h('p', null, f.t('CancelJob_Body', job.device)),
      h('div', {class: 'actions end'}, button(f.t('CancelJob_Keep'), close, 'quiet'), button(f.t('CancelJob_Confirm'), () => {
        close();
        this.attempt(async () => {
          await this.net.send('POST', `/v1/jobs/${encodeURIComponent(job.id)}/cancel`);
          await this.net.refresh();
        });
      }, 'danger')));
  }

  draw() {
    const {state, net} = this;
    this.now = Date.now();
    if (net.connection === 'denied') return welcome(false);
    // In the order of the sidebar, wherever devices are listed.
    this.devices = devicesOf(this);
    const [title, page] = pages[state.page];
    document.title = (title ? f.t(title) : state.device) + ' – Private Compute Network';
    draw(root, [
      sidebarView(this), page(this), state.log?.view(),
      state.managing?.view(), state.cancelling && this.cancelView(state.cancelling),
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
    // The history grows as somebody reads on.
    root.addEventListener('scroll', e => {
      const {scrollTop, clientHeight, scrollHeight} = e.target;
      if (this.state.page === 'history' && e.target.localName === 'main' && scrollTop + clientHeight > scrollHeight - 400) this.history.more();
    }, true);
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
    history.replaceState(null, '', '#overview');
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
