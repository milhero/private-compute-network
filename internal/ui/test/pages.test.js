// Clicks through all pages of a running pcn demo, whose address is in PCN_UI.
import assert from 'node:assert/strict';
import test from 'node:test';
import {open} from './browser.js';

const {root, kept} = open(process.env.PCN_UI, process.env.PCN_UI_LANGUAGE);
const {texts} = await import('../web/texts.js');
await import('../web/main.js');
const t = (key, ...args) => texts[process.env.PCN_UI_LANGUAGE.slice(0, 2)][key].replace(/\{(\d)\}/g, (_, i) => args[i]);

const text = () => root.textContent;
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
const loaded = (title, more) => until(title, () => root.querySelector('h1')?.textContent === title && root.all(n => n.getAttribute('role') === 'alert').length === 0 && more());

test('overview', async () => {
  await loaded(t('Nav_Overview'), () => text().includes(t('RunningNow')) && root.all(n => n.localName === 'section' && n.textContent.startsWith(t('Kpi_Computed')) && !n.textContent.includes('–')).length > 0);
  assert.equal(location.hash, '#overview', 'the key stays in the address');
  assert.match(kept.get('token'), /^[0-9a-f]{64}$/);
  for (const period of ['Period_Week', 'Period_Month']) {
    click(t(period));
    await loaded(t('Nav_Overview'), () => root.all(n => n.getAttribute('class')?.startsWith('bucket')).length >= 7);
  }
  assert.ok(root.all(n => n.localName === 'section').length >= 7);
});

test('jobs, their details and a log', async () => {
  location.hash = 'jobs';
  await loaded(t('Jobs'), () => buttons(t('Details')).length > 0);
  click(t('Details'));
  await loaded(t('Jobs'), () => text().includes(t('Details_Usage')));
  buttons(t('Log'))[0].click(); // of a running job; those that wait come last
  await loaded(t('Jobs'), () => (root.querySelector('pre')?.textContent ?? '').startsWith('$ '));
  click(t('Log_Close'));
  await loaded(t('Jobs'), () => !root.querySelector('pre'));
});

test('cancel a job', async () => {
  const cancel = buttons(t('CancelJob')).length;
  click(t('CancelJob'));
  await loaded(t('Jobs'), () => root.querySelector('dialog')?.open);
  click(t('CancelJob_Keep'));
  await loaded(t('Jobs'), () => !root.querySelector('dialog'));
  buttons(t('CancelJob'))[0].click();
  await loaded(t('Jobs'), () => root.querySelector('dialog'));
  click(t('CancelJob_Confirm'));
  location.hash = 'history';
  await loaded(t('Nav_History'), () => root.all(n => n.getAttribute('role') === 'row' && n.textContent.includes(t('State_Cancelled'))).length > 0);
  assert.ok(cancel > 0);
});

test('history', async () => {
  const rows = () => root.all(n => n.getAttribute('role') === 'row').length;
  await loaded(t('Nav_History'), () => rows() > 20);
  const [, , state] = root.all(n => n.localName === 'select');
  state.onchange({target: {value: '2'}}); // failed
  await loaded(t('Nav_History'), () => rows() > 1 && !text().includes(t('State_Succeeded') + t('State_Succeeded')) && root.all(n => n.getAttribute('class') === 'status').every(n => n.textContent === t('State_Failed')));
  root.querySelector('input').onchange({target: {value: '2020-02-29'}});
  await loaded(t('Nav_History'), () => text().includes('2020'));
});

test('projects', async () => {
  location.hash = 'projects';
  await loaded(t('Nav_Projects'), () => root.all(n => n.getAttribute('class') === 'median').length > 3);
  const [shop] = root.all(n => n.localName === 'section' && n.textContent.startsWith('shop'));
  const [fastest] = shop.all(n => n.getAttribute('class') === 'median');
  assert.ok(fastest.textContent.startsWith('desktop') && fastest.textContent.includes(t('Projects_Fastest')), shop.textContent);
});

test('statistics, and the runs behind a number', async () => {
  location.hash = 'statistics';
  const used = name => root.all(n => n.getAttribute('class') === 'usage' && n.textContent.startsWith(name));
  await loaded(t('Nav_Statistics'), () => used('desktop').length > 0 && used('trailer').length > 0);
  for (const range of [t('Period_Today'), t('Span_All'), t('Span_Days', 30)]) {
    click(range);
    await loaded(t('Nav_Statistics'), () => text().includes({[t('Period_Today')]: t('Chart_Today'), [t('Span_All')]: t('Stats_ChartSince', '')}[range] ?? t('Stats_ChartDays', 30)));
  }
  assert.ok(text().includes(t('Stats_Unused')), 'old-laptop did nothing');
  used('trailer')[0].click();
  await loaded(t('Nav_History'), () => root.all(n => n.getAttribute('role') === 'row').length > 5);
  assert.ok(root.all(n => n.getAttribute('role') === 'row').slice(1).every(n => n.textContent.includes('trailer')));
});

test('a device', async () => {
  location.hash = 'device/desktop';
  await loaded('desktop', () => text().includes(t('Device_Temperature')) && root.all(n => n.localName === 'path' && n.getAttribute('d')?.includes('L')).length >= 5);
  assert.ok(text().includes(t('Device_Graphics')) && text().includes(t('Device_LimitCores')));
  click(t('Color_pink'));
  await loaded('desktop', () => buttons(t('Color_pink'))[0].getAttribute('aria-pressed') === 'true');
  click(t('PauseNow'));
  await loaded('desktop', () => buttons(t('ResumeDevice')).length > 0);
  click(t('ResumeDevice'));
  await loaded('desktop', () => buttons(t('PauseNow')).length > 0);
  root.all(n => n.localName === 'button' && n.getAttribute('class') === 'row').at(-1).click();
  await loaded('desktop', () => root.querySelector('pre'));
  assert.match(location.hash, /^#device\/desktop\/j-/);
  click(t('Log_Close'));
  await loaded('desktop', () => !root.querySelector('pre'));
  click(t('Device_AllJobs'));
  await loaded(t('Nav_History'), () => root.all(n => n.getAttribute('role') === 'row').length > 5);
  location.hash = 'device/nobody';
  await loaded('nobody', () => text().includes(t('Load_NotFound')));
  location.hash = 'projects';
});

test('invite a device and take it back', async () => {
  click(t('ManageDevices') + ' …');
  await loaded(t('Nav_Projects'), () => buttons(t('AddDevice')).length > 0);
  click(t('AddDevice'));
  await loaded(t('Nav_Projects'), () => buttons(t('Invite_Next')).length > 0);
  click(t('Invite_Next'));
  await loaded(t('Nav_Projects'), () => /pcn setup [A-Z0-9-]{19} --hub https:\/\/127/.test(text()));
  click(t('Cancel'));
  await loaded(t('Nav_Projects'), () => !root.querySelector('code'));
});
