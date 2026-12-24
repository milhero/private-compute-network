// A job's log beside the page. A log that grows is followed; only the end of a very long one is kept.
import {h} from './dom.js';
import {details, iconButton, line} from './parts.js';
import {isEnded, readJob} from './read.js';
import {tidyLog} from './model.js';

const most = 200_000, drawEvery = 150;

export class Log {
  // job is null when only its id is known, from the address.
  constructor(app, id, job) {
    Object.assign(this, {app, id, job: job ?? readJob({id}), text: '', shown: '', live: !job || !isEnded(job), note: '', atEnd: true, copied: false});
    this.stop = new AbortController();
    if (!job) this.find();
    this.read();
  }

  async find() {
    this.job = readJob(await this.app.net.get('/v1/jobs/' + encodeURIComponent(this.id)).catch(() => ({id: this.id})));
    this.app.redraw();
  }

  close() { this.stop.abort(); }

  async read() {
    const {app} = this;
    try {
      await app.net.log(this.id, this.stop.signal, piece => {
        this.text += piece;
        if (this.text.length > 2 * most) this.text = tidyLog(this.text, most);
        // A long log arrives in thousands of pieces; drawing each would hold up the page.
        this.timer ??= setTimeout(() => this.show(), drawEvery);
      });
    } catch (error) {
      if (this.stop.signal.aborted) return;
      this.note = app.f.t('LoadFailed', app.f.problem(error));
    }
    this.live = false;
    this.show();
  }

  show() {
    clearTimeout(this.timer);
    this.timer = null;
    this.shown = tidyLog(this.text, most);
    this.app.redraw();
  }

  copy() {
    const {app} = this, done = copied => { this.copied = copied; app.redraw(); };
    navigator.clipboard.writeText(this.shown).then(() => {
      done(true);
      setTimeout(done, 2000, false);
    }, () => {});
  }

  view() {
    const {app} = this, {f} = app;
    this.job = app.net.jobs.find(j => j.id === this.id) ?? this.job;
    const note = this.note || (!this.live && this.shown === '' ? f.t('Log_Empty') : '');
    return h('aside', {class: 'log', key: this.id, tabindex: '-1', 'aria-label': f.t('Log_Title', this.job.title), drawn: el => { if (!this.focused) el.focus(); this.focused = true; }},
      h('header', null, h('h2', null, line(f.t('Log_Title', this.job.title), '', f.jobName(this.job))), this.live && h('span', {class: 'live'}, f.t('Log_Live')),
        iconButton(this.copied ? 'check' : 'copy', f.t(this.copied ? 'Log_Copied' : 'Log_Copy'), () => this.copy(), {disabled: this.shown === ''}),
        iconButton('close', f.t('Close'), () => app.closeLog())),
      details(app, this.job),
      h('pre', {tabindex: '0', class: note ? 'soft' : null,
        // It stays at the end while the reader is there, and keeps its place otherwise.
        onscroll: e => { this.atEnd = e.target.scrollTop + e.target.clientHeight >= e.target.scrollHeight - 24; },
        drawn: el => { if (this.atEnd) el.scrollTop = el.scrollHeight; }}, note || this.shown));
  }
}
