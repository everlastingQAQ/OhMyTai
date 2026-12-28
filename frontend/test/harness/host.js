// Made-up hosts for the browser checks (scripts/e2e): the page on a source
// whose clock, zone, days and answers a check moves through `window.z`,
// `move`, `free` and `start`. Nothing real is read.
import { snapshotFrom } from '/demo/synthetic.js';
import { civilDate, v2Day, zoneTime } from '/demo/v2.js';
import { startPage } from '/page.js';
import { hourAt, lightAt, shine } from '/ui/light.js';

/** `hold` and `fail`: true for every answer, or a list of the dates meant. `reads`: what was asked since the last move; `all`: ever. */
const z = window.z = { ms: 0, first: undefined, marker: 1, hold: null, fail: null, data: {}, queue: [], reads: [], all: [], calls: { today: 0, rules: 0 } };
const has = (list, what) => list === true || !!list?.includes(what);
const json = async (file) => (await fetch(`/fixtures/${file}`)).json();
const ahead = (ms, hours) => new Date(ms + hours * 36e5).toISOString().slice(0, 10);
const range = () => ({ first: z.first ?? '', today: z.today ? z.today(z.ms) : '9999' });

/** Every question is noted, and answered with what holds now: at once, or when it is let go. */
function ask(what, value, signal) {
  const { first, today } = range(), r = { what, zone: z.zone, offered: what >= first && what.slice(-10) <= today, aborted: false };
  z.reads.push(what);
  z.all.push(r);
  signal?.addEventListener('abort', () => { r.aborted = true; });
  return new Promise((ok, no) => {
    let v, broken = null;
    try { v = value(); } catch (e) { broken = e; }
    const go = (good = !has(z.fail, what)) => (good && !broken ? ok(v) : no(broken ?? new Error('secret words')));
    if (has(z.hold, what)) z.queue.push({ what, go }); else go();
  });
}

let source, light = null;
/** Mounts the page anew; `more` adds to the source or changes it. */
window.start = (more = {}) => {
  window.page?.destroy();
  shine(lightAt(light ? hourAt(z.ms, light) : 12, z.ms / 1000));
  // Not spread: what the source tells anew each time has to stay a getter.
  window.page = startPage(document.querySelector('#root'), { refreshMs: 0, clock: () => z.ms, source: Object.defineProperties({}, { ...Object.getOwnPropertyDescriptors(source), ...Object.getOwnPropertyDescriptors(more) }) });
  window.app = window.page.app;
};
window.refresh = () => document.dispatchEvent(new Event('visibilitychange'));
/** The host is another from now on, and is looked at again unless `quiet`. */
window.move = ({ iso, bump, days, ...rest }, quiet = false) => {
  if (iso) z.ms = Date.parse(iso);
  if (rest.zone || bump) z.marker++;
  Object.assign(z.data, days);
  Object.assign(z, rest, { reads: [], calls: { today: 0, rules: 0 } });
  if (!quiet) window.refresh();
};
/** Lets go of what is held back for one date, or of everything and holds nothing more. */
window.free = (what = null, good, which = 'all') => {
  if (what === null) z.hold = null;
  const mine = z.queue.filter((q) => what === null || q.what === what), go = which === 'first' ? mine.slice(0, 1) : which === 'last' ? mine.slice(-1) : mine;
  z.queue = z.queue.filter((q) => !go.includes(q));
  for (const q of go) q.go(good);
};
const base = (more) => Object.defineProperties({
  kind: 'host', get firstDate() { return z.first; },
  readDay: (d, signal) => ask(d, () => z.day(d), signal),
}, Object.getOwnPropertyDescriptors(more));
/** A host that tells of changes, as the desktop's background does. */
window.tells = { changes: (cb) => { window.announce = cb; return () => {}; } };
const begin = ({ iso, first, hold = null, fail = null }) => { z.ms = Date.parse(iso) || z.ms; Object.assign(z, { first, hold, fail }); window.start(); };

/** Day files by date; whose today it is, only with `hours`: so far ahead of UTC. */
export async function files({ files = { '2026-12-01': 'backend/2026-12-01.json', '2026-12-02': 'backend/2026-12-02.json' }, hours = null, ...rest }) {
  for (const [d, f] of Object.entries(files)) z.data[d] = await json(f);
  window.good = structuredClone(z.data);
  z.hours = hours;
  if (hours !== null) z.today = (n) => z.fixed ?? ahead(n, z.hours);
  z.day = (d) => z.data[d] ?? null;
  source = base(hours === null ? {} : { today: (n) => z.today(n) });
  begin(rest);
}

/** The same 35 minutes read by Go in two zones (fixtures/zone): 35 and 0 on 7 and 8 December in UTC, 5 and 30 at +08:00 (`east`). */
export async function zones({ zone = 'east', first = '2026-12-07', ...rest }) {
  for (const at of ['east', 'UTC']) for (const d of ['2026-12-07', '2026-12-08']) z.data[`${at} ${d}`] = await json(`zone/${at}-${d}.json`);
  z.zone = zone;
  z.today = (n) => ahead(n, z.zone === 'east' ? 8 : 0);
  z.day = (d) => z.data[`${z.zone} ${d}`] ?? null;
  // 8 December in UTC as the host has it at 00:15: ten minutes of work from 00:01.
  window.eighth = () => {
    const x = JSON.parse(JSON.stringify(z.data['east 2026-12-08']).replaceAll('+08:00', 'Z')), u = x.Unified, a = '2026-12-08T00:01:00Z', b = '2026-12-08T00:11:00Z';
    u.HourlySeconds[0] = u.CategorySeconds.work = u.TotalSeconds = u.Ranking[0].Seconds = x.AppsRanking[0].Seconds = 600;
    Object.assign(u.Timeline[0], { Start: a, End: b });
    x.Details = [{ Start: '2026-12-08T00:00:00Z', End: a, Reason: 11 }, { Start: a, End: b, Reason: 6 }, { Start: b, End: '2026-12-09T00:00:00Z', Reason: 11 }];
    return { 'UTC 2026-12-08': x };
  };
  source = base({ today: (n) => z.today(n) });
  begin({ first, ...rest });
}

/** Three hours of work from half past midnight and twenty minutes of study at nine, every day by the host's clock. */
const DAILY = [{ s: 30, e: 210, r: 6, t: { app: 'Inkbird Lab', cat: 'work' } }, { s: 540, e: 560, r: 6, t: { app: 'Blue Orbit', domain: 'learn.example', cat: 'study' } }];
/**
 * A version 2 host: today and every day by one zone's rule, and a marker that
 * moves with it. `wall` is the time there. `v1`: the same host as older ones
 * were, with neither version nor marker.
 */
export async function v2({ zone = 'America/New_York', wall, first = '2025-01-01', v1 = false, go = {}, ...rest }) {
  z.zone = zone;
  z.ms = zoneTime(zone, wall);
  z.today = (n) => civilDate(z.zone, n);
  for (const [d, f] of Object.entries(go)) z.data[d] = await json(f);
  z.day = (d) => { const x = d in z.data ? z.data[d] : v2Day(z.zone, d, DAILY, Math.floor(z.ms / 1000)); return v1 && x ? x.Snapshot : x; };
  const today = (n) => { z.calls.today++; return z.today(n); };
  source = base(v1 ? { today } : { today, version: 2, zoneRules: () => { z.calls.rules++; return z.marker; } });
  begin({ first, ...rest });
}

const minute = (t) => Number(t.slice(0, 2)) * 60 + Number(t.slice(3)), after = (d, n) => new Date(Date.parse(d) + n * 864e5).toISOString().slice(0, 10);
/** "09:00-11:00 Editor work [site]" lines of a day. */
const lines = (d) => (z.data[d] ?? []).map((x) => { const [time, app, cat, domain] = x.split(' '), [s, e] = time.split('-').map(minute); return { s, e, r: 6, t: { app: app.replaceAll('_', ' '), cat, ...(domain ? { domain } : {}) } }; });
const whole = new WeakMap();
/** A day added up minute by minute and by nothing of the page's own; one that is over only once. */
function added(d, end) {
  const own = z.data[d] ?? [], kept = end === 1440 && whole.get(own);
  if (kept) return kept;
  const list = lines(d), runs = [], uses = [];
  let quiet = Infinity;
  for (let m = 0; m < end; m++) {
    const x = list.find((x) => m >= x.s && m < x.e);
    if (!x) { quiet++; continue; }
    if (quiet >= 5) runs.push(m * 60, 0, 0);
    quiet = 0;
    runs[runs.length - 2] = m * 60 + 60;
    runs[runs.length - 1] += 60;
    const use = uses.find((u) => u.x === x && u.hour === Math.floor(m / 60));
    if (use) use.seconds += 60; else uses.push({ x, hour: Math.floor(m / 60), seconds: 60 });
  }
  const out = { runs, uses };
  if (end === 1440) whole.set(own, out);
  return out;
}
/** What the desktop's background would answer. */
function readSums(from, to) {
  const targets = [], categories = [], out = [], at = (list, x) => { const i = list.findIndex((y) => JSON.stringify(y) === JSON.stringify(x)); return i < 0 ? list.push(x) - 1 : i; };
  for (let d = to; d >= from; d = after(d, -1)) {
    const { runs, uses } = added(d, d === z.today(z.ms) ? (z.ms / 6e4 + 480) % 1440 : 1440), sums = new Map();
    for (const { x: { t }, hour, seconds } of uses) {
      const key = [at(targets, t.domain ? { Kind: 'site', Name: t.domain, App: t.app } : { Kind: 'app', Name: t.app }), at(categories, t.cat), hour].join();
      sums.set(key, (sums.get(key) ?? 0) + seconds);
    }
    if (runs.length) out.push({ date: d, runs, uses: [...sums].flatMap(([key, seconds]) => [...key.split(',').map(Number), seconds]) });
  }
  return { from, targets, categories, days: out };
}
/** A history written in lines, at +08:00. With `sums` it is also added up as the desktop's background does. */
export async function past({ days, sums = true, ...rest }) {
  Object.assign(z.data, days);
  light = 'Asia/Shanghai';
  z.today = (n) => ahead(n, 8);
  z.day = (d) => (z.data[d] ? snapshotFrom(d, lines(d), z.ms / 1000) : null);
  source = base({ today: (n) => z.today(n), ...window.tells, ...(sums ? { readSums: (from, to, signal) => ask(`${from} ${to}`, () => readSums(from, to), signal) } : {}) });
  begin(rest);
}
