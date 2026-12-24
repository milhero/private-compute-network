// Clicks through all pages of a running pcn demo, whose address is in PCN_UI.
import assert from 'node:assert/strict';
import test from 'node:test';
import {open} from './browser.js';

const {root} = open(process.env.PCN_UI, process.env.PCN_UI_LANGUAGE);
const {texts} = await import('../web/texts.js');
await import('../web/main.js');
const t = (key, ...args) => texts[process.env.PCN_UI_LANGUAGE.slice(0, 2)][key].replace(/\{(\d)\}/g, (_, i) => args[i]);

const text = () => root.textContent;
const having = (name, value) => root.all(n => (n.getAttribute(name) ?? '').split(' ').includes(value));
const buttons = name => root.all(n => n.localName === 'button' && (n.textContent.trim() === name || n.getAttribute('aria-label') === name));
const click = name => {
  assert.ok(buttons(name).length > 0, `no button ${name} in: ${text()}`);
  buttons(name).at(-1).click(); // the last is the one of a dialog
};
async function until(what, true_) {
  for (const end = Date.now() + 15_000; !true_(); await new Promise(done => setTimeout(done, 20))) {
    if (Date.now() > end) assert.fail(`${what}: ${text()}`);
  }
  // Nothing a person should never read.
  assert.doesNotMatch(text() + JSON.stringify(root.all(() => true).map(n => n.attributes)), /undefined|\bNaN\b|\bnull\b|Invalid Date|\[object|\{\w+\}(?!")/);
}
// The title of the page Now says how things are, so any will do there: null.
const loaded = (title, more = () => true) => until(title ?? 'now', () => {
  const [h1] = root.querySelectorAll('h1');
  return h1 && (title === null ? h1.textContent !== t('Header_Connecting') : h1.textContent === title) && having('role', 'alert').length === 0 && more();
});
const rows = () => having('role', 'row').slice(1); // without the head
const go = place => { location.hash = place; };

test('now', async () => {
  await loaded(null, () => having('class', 'lane').length === 4 && having('class', 'running').length > 0 && having('class', 'track').length === 4);
  assert.equal(location.hash, '#now', 'the key stays in the address');
  assert.match(sessionStorage.kept.get('token'), /^[0-9a-f]{64}$/);
  assert.ok(text().includes(t('Queue')) && text().includes(t('Period_Today')));
  const failed = () => having('class', 'failures').flatMap(card => card.all(n => n.getAttribute('class') === 'name'));
  // Which jobs fail in the demo is left to chance.
  if (failed().length === 0) return;
  click(failed().length > 1 ? t('Now_SettleAll') : t('Now_Settle'));
  await loaded(null, () => failed().length === 0);
  assert.ok(JSON.parse(localStorage.kept.get('settled')).length > 0);
});

test('give a waiting job to a device', async () => {
  await loaded(null, () => buttons(t('Assign')).length > 0);
  const [button] = buttons(t('Assign')).slice(-1);
  button.click();
  await loaded(null, () => root.querySelector('dialog')?.open);
  root.querySelector('dialog').on('cancel'); // Escape
  await loaded(null, () => !root.querySelector('dialog'));
  assert.equal(document.activeElement, button, 'the focus is back on the button');

  button.click();
  await loaded(null, () => root.querySelector('dialog'));
  const inputs = type => root.querySelector('dialog').all(n => n.getAttribute('type') === type);
  assert.equal(inputs('radio').length, 5, 'automatic and the devices');
  const [first] = inputs('checkbox');
  first.checked = true;
  first.on('change');
  const desktop = () => root.querySelector('dialog').all(n => n.getAttribute('class') === 'option' && n.textContent.startsWith('desktop'))[0].querySelector('input');
  desktop().on('change');
  await loaded(null, () => desktop().checked);
  inputs('submit')[0].click();
  await loaded(null, () => !root.querySelector('dialog') && text().includes(t('Placed_ByHand', 'desktop') + ' · ' + t('Placed_First')));
});

test('cancel a job', async () => {
  buttons(t('Assign_More'))[0].click();
  await loaded(null, () => buttons(t('CancelJob')).length === 1);
  click(t('CancelJob'));
  await loaded(null, () => buttons(t('CancelJob_Keep')).length === 1);
  click(t('CancelJob_Keep'));
  await loaded(null, () => !root.querySelector('dialog'));
  buttons(t('Assign_More'))[0].click();
  await loaded(null, () => buttons(t('CancelJob')).length === 1);
  click(t('CancelJob'));
  await loaded(null, () => buttons(t('CancelJob_Confirm')).length === 1);
  click(t('CancelJob_Confirm'));
  go('history');
  await loaded(t('Nav_History'), () => rows().some(n => n.textContent.includes(t('State_Cancelled'))));
});

test('history', async () => {
  await loaded(t('Nav_History'), () => rows().length === 15);
  const [newest] = rows();
  click(t('PageNumber', 2));
  await loaded(t('Nav_History'), () => buttons(t('PageNumber', 2))[0].getAttribute('aria-current') === 'page');
  assert.ok(rows().length > 0 && !rows().includes(newest));
  const outcome = root.querySelectorAll('select').at(-1);
  outcome.on('change', {target: {value: '2'}}); // failed
  await loaded(t('Nav_History'), () => rows().length > 0 && rows().every(n => n.all(m => m.getAttribute('class') === 'mark failed').length === 1));
  root.querySelector('input').on('change', {target: {value: '2020-02-29'}});
  await loaded(t('Nav_History'), () => root.querySelector('h2').textContent.includes('2020'));
});

test('statistics, and the runs behind a number', async () => {
  go('statistics');
  const used = name => having('class', 'usage').filter(n => n.textContent.startsWith(name));
  await loaded(t('Nav_Statistics'), () => used('desktop').length > 0);
  assert.ok(having('class', 'bucket').length === 7 && having('class', 'figures')[0].querySelectorAll('dt').length >= 3);
  for (const [range, title] of [[t('Period_Today'), t('Chart_Today')], [t('Span_All'), t('Stats_ChartSince', '')], [t('Span_Days', 30), t('Stats_ChartDays', 30)]]) {
    click(range);
    await loaded(t('Nav_Statistics'), () => text().includes(title));
  }
  assert.ok(text().includes(t('Stats_Unused')), 'old-laptop did nothing');
  used('desktop')[0].click();
  await loaded(t('Nav_History'), () => rows().length === 15);
  assert.ok(rows().every(n => n.textContent.includes('desktop')));
});

test('projects', async () => {
  go('statistics');
  const project = name => having('class', 'project').find(n => n.textContent.startsWith(name));
  await loaded(t('Nav_Statistics'), () => project('shop'));
  project('shop').querySelector('button').click();
  await loaded(t('Nav_Statistics'), () => having('class', 'median').length > 1);
  assert.ok(having('class', 'median')[0].textContent.startsWith('desktop'), project('shop').textContent);
  click(t('Stats_ShowRuns'));
  await loaded(t('Nav_History'), () => rows().length > 5 && rows().every(n => n.textContent.includes('shop')));
});

test('a device', async () => {
  go('device/desktop');
  await loaded('desktop', () => text().includes(t('Device_Temperature')) && root.all(n => n.localName === 'path' && n.getAttribute('d')?.includes('L')).length >= 5);
  assert.ok(text().includes(t('Device_Graphics')) && text().includes(t('Device_LimitCores')));
  click(t('PauseDevice'));
  await loaded('desktop', () => buttons(t('PauseAfterJob')).length > 0);
  click(t('PauseAfterJob'));
  await loaded('desktop', () => !root.querySelector('dialog') && buttons(t('ResumeDevice')).length > 0);
  click(t('ResumeDevice'));
  await loaded('desktop', () => buttons(t('PauseDevice')).length > 0);
  click(t('Device_AllJobs'));
  await loaded(t('Nav_History'), () => rows().length > 5);
  go('device/nobody');
  await loaded('nobody', () => text().includes(t('Load_NotFound')));
});

test('an exception', async () => {
  go('device/desktop');
  await loaded('desktop', () => buttons(t('Extend')).length > 0);
  click(t('Extend'));
  await loaded('desktop', () => root.querySelector('dialog'));
  click(t('Extend_Other'));
  await loaded('desktop', () => having('type', 'time').length === 1);
  const [clock] = having('type', 'time');
  clock.value = '03:15';
  clock.on('input');
  await loaded('desktop', () => /3:15/.test(having('type', 'submit')[0].textContent));
  having('type', 'submit')[0].click();
  await loaded('desktop', () => !root.querySelector('dialog') && buttons(t('Extended_End')).length > 0);
  assert.match(having('class', 'exception')[0].textContent, /3:15.*laptop/);
  assert.equal(buttons(t('Extend')).length, 0);
  click(t('Extended_End'));
  await loaded('desktop', () => buttons(t('Extend')).length > 0 && having('class', 'exception').length === 0);
});

test('a log beside the page', async () => {
  await loaded('desktop', () => having('class', 'run').length > 0);
  const [run] = having('class', 'run').slice(-1);
  run.click();
  await loaded('desktop', () => (root.querySelector('pre')?.textContent ?? '').startsWith('$ '));
  assert.match(location.hash, /^#device\/desktop\/j-/);
  assert.equal(document.activeElement, root.querySelector('aside'));
  if (buttons(t('Details')).length > 0) {
    click(t('Details'));
    await loaded('desktop', () => text().includes(t('Details_Compared')) || text().includes(t('Details_Usage')));
  }
  click(t('Close'));
  await loaded('desktop', () => !root.querySelector('pre'));
  assert.equal(document.activeElement, run);
});

test('invite a device and take it back', async () => {
  const open = more => loaded('desktop', more);
  click(t('ManageDevices') + ' …');
  await open(() => buttons(t('AddDevice')).length > 0);
  click(t('AddDevice'));
  await open(() => buttons(t('Invite_Next')).length > 0);
  click(t('Invite_Next'));
  await open(() => /pcn setup [A-Z0-9-]{19} --hub https:\/\/127/.test(text()));
  click(t('Cancel'));
  await open(() => !root.querySelector('code'));
});
