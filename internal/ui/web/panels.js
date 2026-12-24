// The small panels and menus that hang on a button: where a waiting job goes, until when a device keeps
// computing, and what else can be done with a row.
import {h} from './dom.js';
import {button, segments} from './parts.js';
import {assignment, extensionOf, extensionTimes, nextTime} from './control.js';
import {unbroken} from './format.js';

const gap = 4, edge = 8;

// A panel is a modal dialog without a shade: the keyboard stays in it, Escape and a click beside it close
// it, and the focus goes back to the button.
class Panel {
  constructor(app, at, kind) { Object.assign(this, {app, at, kind, box: null, busy: false, refused: ''}); }

  view() {
    const close = () => this.app.show(null);
    return h('dialog', {
      key: 'panel', class: 'panel ' + this.kind, 'aria-label': this.title, drawn: el => this.place(el), oncancel: e => { e.preventDefault(); close(); },
      onclick: e => {
        const {left, right, top, bottom} = e.currentTarget.getBoundingClientRect();
        if (e.target === e.currentTarget && (e.clientX < left || e.clientX > right || e.clientY < top || e.clientY > bottom)) close();
      },
    }, this.content());
  }

  // Under the button with their right edges in line, above it where there is no room, always within the
  // window. It stays where it opened, also when the rows behind it move.
  place(el) {
    if (!el.open) el.showModal();
    this.box ??= this.at.getBoundingClientRect();
    const {box} = this, {offsetWidth: width, offsetHeight: height} = el, below = box.bottom + gap, above = box.top - gap - height;
    const top = below + height <= innerHeight - edge || above < edge ? Math.min(below, innerHeight - height - edge) : above;
    el.style.setProperty('left', Math.max(edge, Math.min(box.right - width, innerWidth - width - edge)) + 'px');
    el.style.setProperty('top', Math.max(edge, top) + 'px');
  }

  // Asks the hub, and closes when it agreed. Else the panel says why not.
  async ask(method, path, body, refusal) {
    const {app} = this;
    Object.assign(this, {busy: true, refused: ''});
    app.redraw();
    try {
      await app.net.send(method, path, body);
    } catch (error) {
      this.refused = app.f.t(refusal, app.f.problem(error));
    }
    await app.net.refresh();
    this.busy = false;
    if (!this.refused && app.over === this) app.show(null);
    app.redraw();
  }

  // What stands at the foot of a panel that asks something.
  foot(text, possible = true) {
    const {f} = this.app;
    return [this.refused && h('p', {class: 'bad', role: 'alert'}, this.refused),
      h('div', {class: 'actions'}, button(f.t('Close'), () => this.app.show(null), 'quiet'), h('button', {type: 'submit', class: 'button main', disabled: this.busy || !possible}, text))];
  }
}

export class AssignPanel extends Panel {
  constructor(app, at, job) {
    super(app, at, 'assign');
    const {device = null, first = false, force = false} = job.placement ?? {};
    Object.assign(this, {job, device, first, force, title: app.f.t('Assign_Title', job.title)});
  }

  content() {
    const {app, device} = this, {f, net, now} = app;
    const job = net.jobs.find(j => j.id === this.job.id) ?? this.job, model = assignment(job, app.devices);
    const chosen = model.options.find(o => o.device === device) ?? null, force = this.force && Boolean(chosen?.canForce);
    const status = option => f.deviceStatus(net.members.find(d => d.name === option.device), net.jobs, now);
    const change = what => { Object.assign(this, what, {refused: ''}); app.redraw(); };
    const option = (name, detail, value, possible = true) => h('label', {class: possible ? 'option' : 'option out', key: 'to ' + value},
      h('input', {type: 'radio', name: 'device', checked: (chosen?.device ?? null) === value, autofocus: (chosen?.device ?? null) === value, disabled: !possible, onchange: () => change({device: value})}),
      h('span', null, name, h('small', null, detail)));
    const check = (text, name) => h('label', {class: 'check', key: name}, h('input', {type: 'checkbox', checked: this[name], onchange: e => change({[name]: e.target.checked})}), text);
    // What the choice costs, then what to know about the run on that device.
    const note = [chosen && f.assignHint(chosen, model.best, force, status(chosen)), f.assignForecast(job, chosen ? chosen.estimate : model.best)].filter(Boolean).join('\n');
    return h('form', {onsubmit: e => {
      e.preventDefault();
      this.ask('PUT', `/v1/jobs/${encodeURIComponent(job.id)}/placement`, {device: chosen?.device, force: force || undefined, first: this.first || undefined}, 'Assign_Refused');
    }},
    h('h2', null, this.title),
    h('div', {role: 'radiogroup', 'aria-label': this.title}, option(f.t('Assign_Automatic'), f.automaticDetail(model), null),
      model.options.map(o => option(h('span', {class: 'mono'}, o.device), f.assignDetail(o, status(o)), o.device, o.kind !== 'impossible'))),
    h('hr'),
    check(f.t('Assign_First'), 'first'), chosen?.canForce && check(f.t('Assign_Force'), 'force'),
    note && h('p', {class: 'note', key: 'note'}, unbroken(note)),
    this.foot(f.assignButton(chosen, force)));
  }
}

export class ExtendPanel extends Panel {
  constructor(app, at, device) {
    super(app, at, 'extend');
    const offered = extensionTimes(app.now), current = extensionOf(device, app.now)?.until;
    const two = n => String(n).padStart(2, '0'), end = new Date(current ?? 0);
    // To change an exception, begin with the one there is.
    Object.assign(this, {
      device, offered, title: app.f.t('Extend_Title', device.name), clock: current ? `${two(end.getHours())}:${two(end.getMinutes())}` : '02:00',
      until: current ? offered.find(o => o.until === current)?.until ?? null : offered[0].until,
    });
  }

  content() {
    const {app, until} = this, {f, net, now} = app, device = net.members.find(d => d.name === this.device.name) ?? this.device;
    const [hours, minutes] = this.clock.split(':').map(Number), end = until ?? (this.clock ? nextTime(hours, minutes, now) : null);
    const change = what => { Object.assign(this, what, {refused: ''}); app.redraw(); };
    return h('form', {onsubmit: e => {
      e.preventDefault();
      this.ask('PUT', `/v1/devices/${encodeURIComponent(device.name)}/extension`, {until: new Date(end).toISOString()}, 'Extend_Failed');
    }},
    h('h2', null, this.title),
    segments(until, [...this.offered.map(o => [o.until, f.extensionName(o)]), [null, f.t('Extend_Other')]], until => change({until}), f.t('Extend_Until')),
    until === null && h('input', {key: 'clock', type: 'time', value: this.clock, 'aria-label': f.t('Extend_Until'), oninput: e => change({clock: e.target.value})}),
    h('p', {class: 'note', key: 'effect'}, f.extendEffect(device, now)),
    this.foot(f.t('Extend_Confirm', end === null ? '…' : f.timeOfDay(end)), end !== null));
  }
}

// items are [text, action, hint], null for a line between them.
export class Menu extends Panel {
  constructor(app, at, title, items) {
    super(app, at, 'menu');
    Object.assign(this, {title, items});
  }

  content() {
    return h('div', {role: 'menu', 'aria-label': this.title, onkeydown: e => this.move(e)}, this.items.map(item => item === null ? h('hr')
      : h('button', {type: 'button', role: 'menuitem', title: item[2] ?? null, onclick: e => this.run(e, item[1])}, item[0])));
  }

  // The menu closes first, so that the focus is back on its button before the choice opens something else.
  run(e, action) {
    e.currentTarget.closest('dialog').close();
    this.app.show(null);
    action();
  }

  move(e) {
    const all = [...e.currentTarget.querySelectorAll('button')], at = all.indexOf(document.activeElement);
    const to = {ArrowDown: at + 1, ArrowUp: at - 1, Home: 0, End: -1}[e.key];
    if (to === undefined) return;
    e.preventDefault();
    all.at(to % all.length).focus();
  }
}
