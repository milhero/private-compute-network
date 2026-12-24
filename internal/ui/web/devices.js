// The sidebar with the pages and devices, and the dialog that lets devices in and removes them.
import {h} from './dom.js';
import {button, icon, line, mark} from './parts.js';
import {markOf, purposes, sixDigits} from './model.js';
import {brief} from './format.js';

export function sidebarView(app) {
  const {f, net, state, info, devices} = app;
  const waiting = net.jobs.filter(j => j.state === 'queued').length;
  const item = (page, text, note) => h('a', {href: '#' + page, 'aria-current': state.page === page ? 'page' : null}, icon(page), h('span', null, text), note && h('small', null, note));
  const lost = devices.length === 0 && net.connection === 'hub';
  return h('nav', {class: 'sidebar', key: 'sidebar'},
    h('div', {class: 'pages'}, item('now', f.t('Nav_Now'), waiting > 0 && f.t('Nav_Waiting', f.number(waiting))), item('history', f.t('Nav_History')), item('statistics', f.t('Nav_Statistics'))),
    h('div', {class: 'devices'}, h('h3', null, f.t('Devices')), devices.map(d => deviceRow(app, d)),
      devices.length === 0 && (net.connected || lost) && h('p', null, f.t(lost ? 'Devices_WithoutHub' : 'NoDevices')),
      net.connected && button(f.t('ManageDevices') + ' …', () => app.set({managing: new Managing(app)}), 'quiet')),
    h('footer', {title: info.hub}, mark(net.connected ? 'done' : net.connection === 'starting' ? 'away' : 'failed'),
      line(net.connected ? f.t(info.demo ? 'Web_Demo' : 'Footer_Connected') : net.connection === 'starting' ? f.t('Header_Connecting') : app.trouble().title, '', null)));
}

function deviceRow(app, {device, show, load}) {
  const {f, net, state, now} = app, {name} = device, status = f.deviceStatus(device, net.jobs, now);
  const until = f.extensionShort(device, now);
  const content = [mark(until && show !== 'computing' ? 'special' : markOf(show)), line(name, 'mono'), h('small', {title: load === null ? null : f.loadDetail(device)}, load === null ? '' : f.loadLabel(device)),
    until ? line(until, 'special', f.extensionNote(device, now) + '\n' + status) : line(brief(status), 'soft', status)];
  // One that never was here has nothing to show yet.
  if (show === 'new') return h('div', {class: 'device new', key: name}, content);
  return h('a', {class: 'device', key: name, href: '#device/' + encodeURIComponent(name), 'aria-current': state.page === 'device' && state.device === name ? 'page' : null}, content);
}

// Leads through letting one device in: what it is for, the command for it, the number it shows.
class Managing {
  constructor(app) {
    // The step is the name of the method that shows it.
    Object.assign(this, {app, step: 'list', purpose: 'both', admin: false, made: null, typed: '', busy: false, wrong: false, problem: null, removing: null, copied: false});
  }

  async run(action) {
    if (this.busy) return;
    Object.assign(this, {busy: true, wrong: false, problem: null});
    this.app.redraw();
    try {
      await action();
    } catch (error) {
      this.problem = error;
    }
    this.busy = false;
    this.app.redraw();
  }

  get waiting() { return this.step === 'code' || this.step === 'number'; }

  get path() { return '/v1/invitations/' + encodeURIComponent(this.made.id); }

  invite() {
    const {net} = this.app, {roles, manages} = purposes[this.purpose];
    return this.run(async () => {
      const made = await net.send('POST', '/v1/invitations', {roles: this.admin && manages ? [...roles, 'admin'] : roles});
      Object.assign(this, {made, step: 'code', typed: '', copied: false});
      if (this.closed) this.withdraw();
      else this.look();
    });
  }

  // Asks about once a second how far the new device is.
  async look() {
    const {id} = this.made;
    while (this.waiting && !this.closed && this.made.id === id) {
      await new Promise(done => setTimeout(done, 1000));
      if (!this.waiting || this.closed || this.busy) continue;
      try {
        const seen = await this.app.net.get(this.path);
        if (this.waiting && !this.busy) this.show(seen);
      } catch (error) {
        // While the hub is away for a moment the next look asks again.
        if (error.code === 'not_found' && this.waiting && !this.busy) this.step = 'expired';
      }
      this.app.redraw();
    }
  }

  show(seen) {
    if (seen.state === 'answered') Object.assign(this, {step: 'number', made: seen});
    if (seen.state === 'confirmed') Object.assign(this, {step: 'done', made: seen});
    if (seen.state === 'refused') this.step = 'refused';
  }

  confirm() {
    const {net} = this.app, number = sixDigits(this.typed);
    if (!number) return;
    this.typed = '';
    this.run(async () => {
      try {
        this.show(await net.send('POST', this.path + '/confirm', {number}));
        net.refresh();
      } catch (error) {
        if (error.code === 'not_found') this.step = 'expired';
        else if (error.code !== 'wrong_number') throw error;
        else {
          this.wrong = true;
          // The answer does not say how many tries are left.
          this.show(await net.get(this.path));
        }
      }
    });
  }

  withdraw() { this.app.net.request('DELETE', this.path, {keepalive: true}).catch(() => {}); }

  // An invitation nobody waits for any more is withdrawn.
  close() {
    this.closed = true;
    if (this.waiting) this.withdraw();
  }

  remove(name) {
    this.removing = null;
    this.run(async () => {
      await this.app.net.send('DELETE', '/v1/devices/' + encodeURIComponent(name));
      await this.app.net.refresh();
    });
  }

  view() {
    const {f} = this.app;
    return h('dialog', {key: 'managing', class: 'box wide', drawn: el => { if (!el.open) el.showModal(); }, oncancel: e => { e.preventDefault(); this.app.closeManaging(); }},
      h('h2', null, f.t(this.step === 'list' ? 'ManageDevices' : 'AddDevice')), this[this.step](),
      this.problem && h('p', {class: 'bad', role: 'alert'}, f.problem(this.problem)));
  }

  get closing() { return button(this.app.f.t(this.waiting || this.step === 'choose' ? 'Cancel' : 'Close'), () => this.app.closeManaging(), 'quiet'); }

  list() {
    const {f, net, info, now} = this.app;
    const self = net.members.find(d => d.name === info.device), allowed = self?.roles.includes('admin');
    if (!allowed) {
      const command = `pcn-hub grant ${info.device} ${self?.roles.includes('client') ? 'admin' : 'client,admin'}`;
      return [h('p', null, f.t('ManageDevices_NotAllowed', command)), h('div', {class: 'actions'}, this.closing)];
    }
    const others = net.members.filter(d => d.name !== info.device).sort((a, b) => a.name.localeCompare(b.name));
    return [
      others.length === 0 && h('p', {class: 'soft'}, f.t('RemoveDevice_None')),
      h('ul', {class: 'members'}, others.map(d => h('li', {key: d.name}, line(d.name, 'mono'),
        this.removing === d.name
          ? [h('p', null, f.t('RemoveDevice_Body')), button(f.t('RemoveDevice_Confirm'), () => this.remove(d.name), 'danger'), button(f.t('Cancel'), () => { this.removing = null; this.app.redraw(); }, 'quiet')]
          : [h('span', {class: 'soft'}, d.online ? f.t('Online') : d.lastSeen === null ? '' : f.ago(d.lastSeen, now)), button(f.t('RemoveDevice_Confirm'), () => { this.removing = d.name; this.app.redraw(); }, 'quiet', {disabled: this.busy})]))),
      h('div', {class: 'actions'}, this.closing, button(f.t('AddDevice'), () => { this.step = 'choose'; this.app.redraw(); }, 'main')),
    ];
  }

  // Which of the texts names a purpose, and which explains it.
  static texts = {
    both: ['Invite_Both', 'Invite_BothDetail'], run: ['Invite_Run', 'Invite_RunDetail'], runApp: ['Web_RunApp', 'Invite_RunAppDetail'],
    send: ['Invite_Send', 'Invite_SendDetail'], homeAssistant: ['Invite_HomeAssistant', 'Invite_HomeAssistantDetail'],
  };

  choose() {
    const {f} = this.app;
    return [
      h('fieldset', null, h('legend', null, f.t('Invite_Purpose')), Object.keys(purposes).map(p => h('label', null,
        h('input', {type: 'radio', name: 'purpose', checked: this.purpose === p, onchange: () => { this.purpose = p; this.app.redraw(); }}),
        h('span', null, f.t(Managing.texts[p][0]), this.purpose === p && h('small', null, f.t(Managing.texts[p][1])))))),
      purposes[this.purpose].manages && h('label', null, h('input', {type: 'checkbox', checked: this.admin, onchange: e => { this.admin = e.target.checked; this.app.redraw(); }}), h('span', null, f.t('Invite_Admin'))),
      h('div', {class: 'actions'}, this.closing, button(f.t('Invite_Next'), () => this.invite(), 'main', {disabled: this.busy})),
    ];
  }

  code() {
    const {f, info} = this.app, {asks} = purposes[this.purpose], {code} = this.made;
    const command = asks ? code : `pcn setup ${code}${info.hub_for_new ? ' --hub ' + info.hub_for_new : ''}`;
    return [
      h('p', null, f.t(asks ? 'Invite_HomeAssistantCode' : 'Invite_Command')),
      h('div', {class: 'command'}, h('code', null, command), button(f.t(this.copied ? 'Copied' : 'Copy'), async () => {
        await navigator.clipboard.writeText(command).then(() => { this.copied = true; }, () => {});
        this.app.redraw();
      })),
      asks && info.hub_for_new && h('p', null, f.t('Invite_HubAddress', info.hub_for_new)),
      h('p', {class: 'soft'}, f.t('Invite_Waiting', f.timeOfDay(Date.parse(this.made.expires)))),
      h('div', {class: 'actions'}, this.closing),
    ];
  }

  number() {
    const {f} = this.app, {device, system, replaces, tries_left: left} = this.made;
    return h('form', {onsubmit: e => { e.preventDefault(); this.confirm(); }},
      h('label', null, h('span', null, f.t('Invite_Number', device, system)),
        h('input', {type: 'text', class: 'number', inputmode: 'numeric', autocomplete: 'off', placeholder: '000 000', maxlength: '9', value: this.typed, oninput: e => { this.typed = e.target.value; this.app.redraw(); }, drawn: el => { if (!this.focused) el.focus(); this.focused = true; }})),
      replaces && h('p', {class: 'soft'}, f.t('Invite_Replaces', device)),
      this.wrong && h('p', {class: 'bad', role: 'alert'}, f.t('Invite_Wrong', device, left)),
      h('div', {class: 'actions'}, this.closing, h('button', {type: 'submit', class: 'button main', disabled: this.busy || !sixDigits(this.typed)}, f.t('Invite_LetIn'))));
  }

  done() { return [h('p', null, this.app.f.t('Invite_Done', this.made.device)), h('div', {class: 'actions'}, this.closing)]; }

  ended(text) {
    const {f} = this.app;
    return [h('p', null, f.t(text)), h('div', {class: 'actions'}, this.closing, button(f.t('Invite_Again'), () => this.invite(), 'main', {disabled: this.busy}))];
  }

  expired() { return this.ended('Invite_Expired'); }

  refused() { return this.ended('Invite_Refused'); }
}
