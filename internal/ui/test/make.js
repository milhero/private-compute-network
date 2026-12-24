// Jobs and devices for the tests, at a time that stands still.
import {readDevice, readJob} from '../web/read.js';

export const at = text => Date.parse(text);
export const now = at('2026-12-23T19:24:00+01:00');
let made = 0;

// started, finished and created are in minutes from now, run and forecast in minutes. more is as the hub
// writes it.
export function job(state, device, {id, name = 'test', project = 'shop', started, finished, created, run, forecast, ...more} = {}) {
  const iso = minutes => minutes === undefined ? undefined : new Date(now + minutes * 60_000).toISOString();
  return readJob({
    id: id ?? 'j-' + ++made, state, device, spec: {name, project}, created: iso(created ?? started ?? -1), started: iso(started), finished: iso(finished),
    forecast: forecast && forecast + 'm', timings: run && {run: run + 'm'}, ...more,
  });
}

export const device = (name, more = {}) => readDevice({name, roles: ['agent'], online: true, last_seen: '2026-12-23T18:20:00Z', ...more});

// What the hub says of a device a job could run on: it would be done in so many minutes, or cannot take it.
export const free = (device, finish, wait = 0) =>
  ({device, eligible: true, busy: wait > 0, can_force: wait > 0, finish: finish + 'm', ...(wait > 0 && {wait: wait + 'm'})});
export const out = (device, code, more = {}) => ({device, eligible: false, reason: code, reason_code: {code}, ...more});
