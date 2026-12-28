// Desktop adapter (src/desktop/host.ts) against a scripted transport: the
// unified resync order and replay rules (02-ipc §8, T-F8), the run table
// (T-F3), capture conflicts (T-F7), stale-result dropping and the key allow
// list of what the page sends (T-F6). No DOM, no Wails.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createBook } from '../src/desktop/book.ts';
import { createNames } from '../src/desktop/names.ts';
import { nameError } from '../src/desktop/catalog.ts';
import { Desktop, HostError, dateIn, disableWailsClientResize, type ConnInfo, type HostEvent, type Status, type Transport, type ZoneTable } from '../src/desktop/host.ts';
import { banners } from '../src/desktop/panel.ts';
import { Registry } from '../src/desktop/registry.ts';
import { formatAboutVersion, settingsPage, versionCopyText } from '../src/desktop/settings-view.ts';

// The 02-ipc §5.3 table: +08:00, 2026-12-18 10:00 = 1797559200.
const TABLE: ZoneTable = {
  zoneRev: 3, validFrom: 1797429600, validUntil: 1797688800,
  runs: [
    { start: 1797429600, end: 1797436800, date: '2026-12-16' },
    { start: 1797436800, end: 1797523200, date: '2026-12-17' },
    { start: 1797523200, end: 1797609600, date: '2026-12-18' },
    { start: 1797609600, end: 1797688800, date: '2026-12-19' },
  ],
};

const status = (rev: number, extra: Partial<Status> = {}): Status => ({
  statusRev: rev, settingsRev: 1, phase: 'recording', stop: null, captureRev: 6, paused: false, consent: true, apps: 1, tray: 'ok', ipc: 'ok', read: 'ok',
  settings: 'ok', zone: 'ok', sites: { enabled: false, available: false }, ui: { webview2: 'ok' },
  write: { state: 'ok', ok: true, lost: 0, unconfirmed: 0, pending: 0, committed: 0, full: false, near: false, delayed: false },
  firstDate: '2026-12-02', lastExit: null, unclean: false, storeGen: 1, ...extra,
});

/** Keys the page may send, per method (T-F6: no titles, URLs, paths or pids). */
const ALLOWED: Record<string, string[]> = {
  'status.get': [], 'zone.get': [], 'settings.get': [], 'apps.describe': ['rev', 'keys', 'cacheOnly'], 'ui.ready': [],
  'day.read': ['date', 'zoneRev'], 'days.read': ['from', 'to', 'zoneRev'], 'capture.setPaused': ['paused', 'baseRev', 'for'], 'consent.grant': ['statusRev', 'textVersion'],
  'settings.update': ['rev', 'patch'], 'phase.retry': ['statusRev'], 'notice.dismiss': ['kind', 'lost', 'unconfirmed'],
};

class Fake implements Transport {
  log: [string, unknown][] = [];
  handlers = new Map<string, (p: unknown) => unknown>();
  ev: ((e: HostEvent) => void) | null = null;
  /** Called after each request is recorded, before it answers (to inject events). */
  during: ((m: string) => void) | null = null;
  async call(method: string, params?: unknown): Promise<unknown> {
    this.log.push([method, params]);
    const keys = Object.keys((params ?? {}) as object);
    assert.ok(ALLOWED[method], `unexpected method ${method}`);
    for (const k of keys) assert.ok(ALLOWED[method]!.includes(k), `${method} sends ${k}`);
    this.during?.(method);
    const f = this.handlers.get(method);
    if (!f) throw new HostError({ code: 'internal' });
    return f(params);
  }
  onEvent(cb: (e: HostEvent) => void) { this.ev = cb; }
  onConn(_cb: (c: ConnInfo) => void) {}
  async connection(): Promise<ConnInfo> { return { generation: 0, epoch: '', state: 'connected', sinceMs: 0, canStart: false, stopping: false }; }
  async pickApp() { return null; }
  async listApps() { return []; }
  async startBackground() { return false; }
  async reconnect() {}
  send(n: string, p: unknown) { this.ev!({ n, p, epoch: '', generation: 0 }); }
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => { resolve = done; });
  return { promise, resolve };
}

function rig() {
  const f = new Fake();
  let st = status(10);
  f.handlers.set('status.get', () => st);
  f.handlers.set('zone.get', () => TABLE);
  const d = new Desktop(f);
  const seen: (readonly string[] | 'all')[] = [];
  d.source().changes!((x) => seen.push(x));
  return { f, d, seen, setStatus: (s: Status) => { st = s; } };
}

test('T-F3: today comes from the run table and throws outside it', () => {
  assert.equal(dateIn(TABLE, 1797559200 * 1000), '2026-12-18');
  assert.equal(dateIn(TABLE, 1797523200 * 1000), '2026-12-18', 'midnight belongs to the new day');
  assert.equal(dateIn(TABLE, (1797523200 - 1) * 1000), '2026-12-17');
  assert.throws(() => dateIn(TABLE, 1797688800 * 1000), /outside/);
  assert.throws(() => dateIn(TABLE, (1797429600 - 1) * 1000), /outside/);
  assert.throws(() => dateIn(null, 0));
});

test('T-F8: resync is status.get, zone.get, changes(all), then replay with stale events dropped', async () => {
  const { f, d, seen } = rig();
  f.during = (m) => {
    if (m === 'status.get') {
      f.send('status.changed', status(9, { paused: true })); // older than what status.get returns
      f.send('day.changed', { dataRev: 5, storeGen: 1, zoneRev: 3, dates: ['2026-12-18'] });
      f.send('zone.changed', { ...TABLE, zoneRev: 2 }); // older
      f.send('status.changed', status(11, { paused: true })); // newer
    }
    if (m === 'zone.get') f.send('day.changed', { dataRev: 6, storeGen: 1, zoneRev: 2, dates: ['2026-12-17'] }); // other zoneRev
  };
  await d.resync();
  assert.deepEqual(f.log.map(([m]) => m), ['status.get', 'zone.get']);
  assert.deepEqual(seen, ['all', ['2026-12-18'], 'all']);
  assert.equal(d.status!.statusRev, 11);
  assert.equal(d.status!.paused, true);
  assert.equal(d.table!.zoneRev, 3, 'older zone table dropped');
  // after the resync events apply at once
  f.during = null;
  f.send('day.changed', { dataRev: 7, storeGen: 1, zoneRev: 3, dates: ['2026-12-18', 'bogus'] });
  assert.deepEqual(seen.at(-1), ['2026-12-18']);
  f.send('zone.changed', { ...TABLE, zoneRev: 4 });
  assert.equal(seen.at(-1), 'all');
  assert.equal(d.source().zoneRules!(), 4);
  // a reopened Store makes everything incomparable
  f.send('status.changed', status(12, { storeGen: 2 }));
  assert.equal(seen.at(-1), 'all');
});

test('T-F7: a stale pause is refused and the promise fails; saved:false is kept for the banner', async () => {
  const { f, d } = rig();
  await d.resync();
  f.handlers.set('capture.setPaused', (p) => {
    const q = p as { paused: boolean; baseRev: number };
    if (q.baseRev !== 6) throw new HostError({ code: 'conflict', captureRev: 7, paused: true });
    return { paused: q.paused, captureRev: 7, saved: false };
  });
  const cap = d.source().capture!;
  assert.equal(await cap.setPaused(true), 'paused');
  assert.equal(d.unsavedPause, true);
  d.status = { ...d.status!, captureRev: 5 };
  await assert.rejects(cap.setPaused(false), (e: unknown) => e instanceof HostError && e.code === 'conflict');
  assert.deepEqual(f.log.filter(([m]) => m === 'capture.setPaused').map(([, p]) => p), [{ paused: true, baseRev: 6 }, { paused: false, baseRev: 5 }]);
});

test('a pause says how long only where it has an end; its end is told while paused', async () => {
  const { f, d } = rig();
  await d.resync();
  f.handlers.set('capture.setPaused', (p) => ({ paused: (p as { paused: boolean }).paused, captureRev: 7, saved: true }));
  const cap = d.source().capture!;
  assert.equal(cap.timed, true);
  await cap.setPaused(true, '30m');
  await cap.setPaused(false, '1h');
  await cap.setPaused(true);
  assert.deepEqual(f.log.filter(([m]) => m === 'capture.setPaused').map(([, p]) => p), [{ paused: true, baseRev: 6, for: '30m' }, { paused: false, baseRev: 6 }, { paused: true, baseRev: 6 }]);
  d.status = { ...d.status!, paused: true, resumes: '18:03' };
  assert.equal(cap.resumes!(), '18:03');
  d.status = { ...d.status!, paused: false };
  assert.equal(cap.resumes!(), '', 'nothing is left of an end once recording');
});

test('day.read: retries busy, drops another zoneRev, rereads an answer older than a change once', async () => {
  const { f, d } = rig();
  await d.resync();
  const day = { Version: 2 };
  let n = 0;
  f.handlers.set('day.read', () => {
    n++;
    if (n === 1) throw new HostError({ code: 'busy', retry: true });
    return { zoneRev: 3, dataRev: 9, storeGen: 1, day };
  });
  assert.equal(await d.readDay('2026-12-18'), day);
  assert.equal(n, 2);

  f.send('day.changed', { dataRev: 20, storeGen: 1, zoneRev: 3, dates: ['2026-12-18'] });
  n = 0;
  f.handlers.set('day.read', () => { n++; return { zoneRev: 3, dataRev: n === 1 ? 19 : 20, storeGen: 1, day }; });
  assert.equal(await d.readDay('2026-12-18'), day);
  assert.equal(n, 2, 'older answer read once more');

  f.handlers.set('day.read', () => ({ zoneRev: 2, dataRev: 30, storeGen: 1, day }));
  await assert.rejects(d.readDay('2026-12-18'), (e: unknown) => e instanceof HostError && e.code === 'zone_stale');

  f.handlers.set('day.read', () => { throw new HostError({ code: 'zone_stale' }); });
  const before = f.log.filter(([m]) => m === 'zone.get').length;
  await assert.rejects(d.readDay('2026-12-18'));
  assert.equal(f.log.filter(([m]) => m === 'zone.get').length, before + 1, 'zone_stale refreshes the table');
  for (const [m, p] of f.log) if (m === 'day.read') assert.deepEqual(Object.keys(p as object).sort(), ['date', 'zoneRev']);
});

test('a day carries the revision of the corrections it was read at, and is read again when that moves', async () => {
  const { f, d, seen, setStatus } = rig();
  setStatus(status(10, { correctionsRev: 4 }));
  await d.resync();
  const date = '2026-12-18', source = d.source();
  let reads = 0, meanwhile = 0;
  f.handlers.set('day.read', () => {
    reads++;
    if (meanwhile) { f.send('status.changed', status(20, { correctionsRev: meanwhile })); meanwhile = 0; }
    return { zoneRev: 3, dataRev: 9, storeGen: 1, day: { Version: 2 }, corrected: [{ id: 1, start: 10, end: 20, app: '', was: 'Editor' }, { id: 2, start: 30, end: 40, app: 'x' }] };
  });
  const first = await d.readDay(date);
  assert.deepEqual(source.corrections!(first), { rev: 4, taken: [{ id: 1, start: 10, end: 20, was: 'Editor' }] });
  // A change anywhere: the days at hand are told of, to be read again. The old answer keeps its own revision.
  const told = seen.length;
  f.send('status.changed', status(11, { correctionsRev: 5 }));
  assert.deepEqual(seen.slice(told), [[date]]);
  assert.equal(source.corrections!(first)!.rev, 4);
  f.send('status.changed', status(12, { correctionsRev: 5 }));
  assert.equal(seen.length, told + 1, 'and only then');
  // One that moves while the day is on its way: asked for once more.
  reads = 0;
  meanwhile = 6;
  const second = await d.readDay('2026-12-17');
  assert.equal(reads, 2);
  assert.equal(source.corrections!(second)!.rev, 6);
});

test('days.read: asked for like a day; a change meanwhile does not refuse the answer, which says nothing about single days', async () => {
  const { f, d, seen } = rig();
  await d.resync();
  const source = d.source(), answer = (dataRev: number, extra = {}) => ({ zoneRev: 3, dataRev, storeGen: 1, from: '2026-12-10', targets: [], categories: [], days: [], ...extra });
  const read = () => source.readSums!('2026-12-02', '2026-12-18');
  let n = 0;
  f.handlers.set('days.read', () => {
    if (++n === 1) throw new HostError({ code: 'busy', retry: true });
    f.send('day.changed', { dataRev: 20, storeGen: 1, zoneRev: 3, dates: ['2026-12-18'] });
    return answer(9);
  });
  assert.deepEqual(await read(), answer(9));
  assert.deepEqual(seen.at(-1), ['2026-12-18'], 'the page hears of the change and reads that day again');
  assert.deepEqual(f.log.filter(([m]) => m === 'days.read').map(([, p]) => p), [1, 2].map(() => ({ from: '2026-12-02', to: '2026-12-18', zoneRev: 3 })));
  f.handlers.set('days.read', () => answer(40));
  await read();
  f.handlers.set('day.read', () => ({ zoneRev: 3, dataRev: 20, storeGen: 1, day: { Version: 2 } }));
  assert.deepEqual(await d.readDay('2026-12-18'), { Version: 2 });

  // Of another store it is read once more, under another zone rule not at all.
  const stores = [2, 1];
  f.handlers.set('days.read', () => answer(41, { storeGen: stores.shift() }));
  assert.deepEqual([await read(), stores.length], [answer(41), 0]);
  f.handlers.set('days.read', () => answer(42, { zoneRev: 2 }));
  await assert.rejects(read(), (e: unknown) => e instanceof HostError && e.code === 'zone_stale');
  f.handlers.set('days.read', () => answer(NaN));
  await assert.rejects(read(), (e: unknown) => e instanceof HostError && e.code === 'internal');

  // While settings are applied it waits like any reading, and no longer than anyone wants it.
  f.handlers.set('days.read', () => answer(1, { storeGen: 2 }));
  f.send('status.changed', status(11, { phase: 'reconfiguring' }));
  const waiting = read(), ac = new AbortController(), left = source.readSums!('2026-12-02', '2026-12-18', ac.signal), asked = f.log.length;
  ac.abort();
  await assert.rejects(left, { name: 'AbortError' });
  assert.equal(f.log.length, asked);
  f.send('status.changed', status(12, { storeGen: 2 }));
  assert.deepEqual(await waiting, answer(1, { storeGen: 2 }));
  d.disconnect();
  await assert.rejects(read(), /unavailable|disconnected/);
});

test('day.read without a day is no answer', async () => {
  const { f, d } = rig();
  await d.resync();
  f.handlers.set('day.read', () => ({ zoneRev: 3, dataRev: 9, storeGen: 1 }));
  await assert.rejects(d.readDay('2026-12-18'), (e: unknown) => e instanceof HostError && e.code === 'internal');
});

test('source: V2 host with firstDate from status and capture from status.paused', async () => {
  const { d, setStatus } = rig();
  await d.resync();
  const s = d.source();
  assert.equal(s.kind, 'host');
  assert.equal(s.version, 2);
  assert.equal(s.firstDate, '2026-12-02');
  assert.equal(await s.capture!.state(), 'recording');
  setStatus(status(20, { paused: true, phase: 'paused' }));
  assert.equal(await s.capture!.state(), 'paused');
  setStatus(status(21, { phase: 'stopping' }));
  await assert.rejects(s.capture!.state());
});

test('source retry has no live recording indicator or pause command until recovery', async () => {
  const { d, f, setStatus } = rig();
  await d.resync();
  const c = d.source().capture!;
  setStatus(status(20, { phase: 'source_retry' }));
  assert.equal(await c.state(), 'retrying');
  await assert.rejects(c.setPaused(true));
  assert.equal(f.log.filter(([m]) => m === 'capture.setPaused').length, 0);
  setStatus(status(21));
  assert.equal(await c.state(), 'recording');
});

test('a late pause response cannot re-enable controls during a source retry', async () => {
  const { d, f } = rig();
  await d.resync();
  const c = d.source().capture!;
  f.handlers.set('capture.setPaused', () => {
    f.send('status.changed', status(11, { phase: 'source_retry', paused: true, captureRev: 7 }));
    return { paused: true, captureRev: 7, saved: true };
  });
  await assert.rejects(c.setPaused(true), /unavailable/);
  assert.equal(await c.state(), 'retrying');
});

test('B6: retire inflight calls, retries, buffered events and capture controls even on a same-epoch reconnect', async () => {
  const { f, d, setStatus } = rig();
  const old = { epoch: 'first', generation: 1 };
  await d.resync(old);
  const hold = deferred<unknown>();
  const ctl = d.source().capture!;
  f.handlers.set('day.read', () => hold.promise);
  const read = d.readDay('2026-12-18');
  const waitZone = deferred<ZoneTable>();
  f.handlers.set('zone.get', () => waitZone.promise);
  const syncing = d.resync(old);
  await new Promise((resolve) => setTimeout(resolve, 0));
  f.ev!({ ...old, n: 'status.changed', p: status(150) });
  const life = d.signal;
  d.disconnect();
  assert.equal(life?.aborted, true);
  setStatus(status(1, { storeGen: 0, phase: 'standby' }));
  f.handlers.set('zone.get', () => ({ ...TABLE, zoneRev: 1 }));
  await d.resync({ ...old, generation: 2 });
  f.ev!({ ...old, n: 'status.changed', p: status(200) });
  f.ev!({ epoch: 'foreign', generation: 2, n: 'status.changed', p: status(300) });
  hold.resolve({ day: {}, dataRev: 1, storeGen: 1, zoneRev: 3 });
  waitZone.resolve(TABLE);
  await assert.rejects(read, /disconnected/);
  await assert.rejects(syncing, /disconnected/);
  await assert.rejects(ctl.setPaused(false), /disconnected/);
  f.log = [];
  await assert.rejects(d.readDay('2026-12-18'), /unavailable/);
  assert.deepEqual(f.log, []);
  assert.equal(d.status!.phase, 'standby');
  assert.equal(d.table!.zoneRev, 1);
  d.destroy();
});

test('a day read that meets a change of settings waits for the store to open again', async () => {
  const { f, d, setStatus } = rig();
  await d.resync();
  const date = '2026-12-18', turn = () => new Promise((go) => setTimeout(go, 0));
  const day = (storeGen: number) => ({ day: { storeGen }, dataRev: 1, storeGen, zoneRev: 3 });
  const hold = deferred<unknown>();
  const answers: unknown[] = [hold.promise, day(2)];
  f.handlers.set('day.read', () => answers.shift());
  let over = false;
  const read = d.readDay(date).finally(() => { over = true; });
  f.send('status.changed', status(11, { phase: 'reconfiguring' }));
  hold.resolve(day(1));
  await turn();
  f.send('status.changed', status(12, { phase: 'opening' }));
  await turn();
  assert.deepEqual([over, answers.length], [false, 1], 'nothing is asked while the store is closed');
  f.send('status.changed', status(13, { storeGen: 2 }));
  assert.deepEqual(await read, { storeGen: 2 });
  // Refused before the status that explains it has arrived.
  setStatus(status(14, { phase: 'reconfiguring', storeGen: 2 }));
  f.handlers.set('day.read', () => { throw new HostError({ code: 'unavailable', phase: 'reconfiguring' }); });
  const refused = d.readDay(date);
  await turn();
  assert.equal(d.status!.statusRev, 14);
  f.handlers.set('day.read', () => day(3));
  f.send('status.changed', status(15, { storeGen: 3 }));
  assert.deepEqual(await refused, { storeGen: 3 });
  // A page that asks anew, a store that does not open and a lost connection end the wait.
  f.send('status.changed', status(16, { phase: 'opening', storeGen: 3 }));
  const ac = new AbortController(), left = d.readDay(date, ac.signal);
  ac.abort();
  await assert.rejects(left, { name: 'AbortError' });
  const broken = d.readDay(date);
  f.send('status.changed', status(17, { phase: 'storage_error', storeGen: 3 }));
  await assert.rejects(broken, /unavailable/);
  f.send('status.changed', status(18, { phase: 'opening', storeGen: 3 }));
  const cut = d.readDay(date);
  d.disconnect();
  await assert.rejects(cut, /disconnected/);
});

test('B7: concurrent reads, notifications, second stale answer and delayed prior-store events', async () => {
  const { f, d } = rig();
  const ref = { generation: 1, epoch: 'a' };
  await d.resync(ref);
  const date = '2026-12-18';
  const day = (dataRev: number, storeGen = 1) => ({ day: { dataRev }, dataRev, storeGen, zoneRev: 3 });
  const delayed = deferred<unknown>();
  const values = [delayed.promise, day(12), day(11)];
  f.handlers.set('day.read', () => values.shift());
  const old = d.readDay(date);
  assert.deepEqual(await d.readDay(date), { dataRev: 12 });
  delayed.resolve(day(10));
  await assert.rejects(old, /unavailable/);
  const push = (dataRev: number, storeGen = 1) => f.ev!({ ...ref, n: 'day.changed', p: { dataRev, storeGen, zoneRev: 3, dates: [date] } });
  push(13);
  let n = 0;
  f.handlers.set('day.read', () => {
    if (++n === 2) push(20);
    return day(n === 1 ? 12 : 19);
  });
  await assert.rejects(d.readDay(date), /unavailable/);
  assert.equal(n, 2);
  await d.resync(ref);
  f.handlers.set('day.read', () => day(19));
  await assert.rejects(d.readDay(date), /unavailable/);
  assert.deepEqual(await d.readDay('2026-12-17'), { dataRev: 19 });
  f.ev!({ ...ref, n: 'status.changed', p: status(11, { storeGen: 2 }) });
  f.ev!({ ...ref, n: 'status.changed', p: status(12, { storeGen: 1 }) });
  push(500, 1);
  f.handlers.set('day.read', () => day(1, 2));
  assert.deepEqual(await d.readDay(date), { dataRev: 1 });
  assert.equal(d.status!.storeGen, 2);
});

test('B7: equal-rule renewal accepts longer coverage, ignores a late short table and handles a backwards clock jump', async () => {
  const { f, d } = rig();
  await d.resync();
  const source = d.source();
  const end = TABLE.validUntil + 24 * 3600;
  const next = { ...TABLE, validUntil: end, runs: [...TABLE.runs, { start: TABLE.validUntil, end, date: '2026-12-20' }] };
  f.handlers.set('zone.get', () => next);
  await d.refreshZone();
  f.send('zone.changed', TABLE);
  assert.equal(d.table!.validUntil, end);
  assert.equal(source.today!((end - 1) * 1000), '2026-12-20');
  const at = TABLE.validFrom - 2 * 86400;
  f.handlers.set('zone.get', () => ({ ...TABLE, validFrom: at, validUntil: at + 1000, runs: [{ start: at, end: at + 1000, date: '2026-12-14' }] }));
  assert.throws(() => source.today!(at * 1000), /outside/);
  await d.refreshZone(at * 1000);
  assert.equal(source.today!(at * 1000), '2026-12-14');
});

test('B7: a flood of new data while the page catches up is one status and one list of days', async () => {
  const { f, d, seen } = rig();
  const days = ['2026-12-16', '2026-12-17', '2026-12-18'];
  f.during = (method) => {
    if (method !== 'zone.get') return;
    for (let i = 1; i <= 500; i++) {
      f.send('status.changed', status(10 + i, { paused: i === 500 }));
      f.send('day.changed', { storeGen: 1, zoneRev: 3, dataRev: i, dates: [days[i % 3]] });
    }
    f.send('status.changed', status(300)); // late
  };
  await d.resync();
  assert.deepEqual(f.log.map(([m]) => m), ['status.get', 'zone.get'], 'one pass is enough');
  assert.deepEqual([d.status!.statusRev, d.status!.paused], [510, true]);
  assert.deepEqual([seen.length, seen[0], [...seen[1]!].sort()], [2, 'all', days]);
  f.handlers.set('day.read', () => ({ day: {}, storeGen: 1, zoneRev: 3, dataRev: 499 }));
  await assert.rejects(d.readDay('2026-12-18'), /unavailable/, 'an answer from before the last change');
});

test('B7: a resync flood is bounded and gets a new snapshot before reading any day', async () => {
  const { f, d, setStatus } = rig();
  let inject = true;
  f.during = (method) => {
    if (method === 'zone.get' && inject) {
      inject = false;
      for (let i = 0; i < 500; i++) f.send('zone.changed', TABLE);
      setStatus(status(2_000, { phase: 'storage_error' }));
    }
  };
  await d.resync();
  assert.equal(d.status!.phase, 'storage_error');
  await assert.rejects(d.readDay('2026-12-18'), /unavailable/);
  assert.deepEqual(f.log.map(([m]) => m), ['status.get', 'zone.get', 'status.get', 'zone.get']);
});

test('M1: display names mirror the host rules and duplicate checks', () => {
  const apps = [{ exe: 'editor.exe', name: 'Editor', category: 'Other' }];
  for (const value of ['Editor', 'Visual Studio Code', 'C++ Builder', 'my_app-2', '微信', 'Ünïcødé', 'Editor.exe', 'a',
    'two  spaces', 'a'.repeat(96), '汉'.repeat(32) + '.EXE']) {
    assert.equal(nameError(value, apps, 0), null, value);
  }
  for (const value of ['', '.exe', ' lead', 'trail ', 'studio.preview', 'slash/x', 'tab\tx', 'emoji😀', 'a'.repeat(97), '汉'.repeat(33)]) {
    assert.ok(nameError(value, apps, 0), value);
  }
  assert.match(nameError('editor', apps, 1)!, /已经有/);
});

test('B6: failed resync retires delayed operations and retains queued corrections for an explicit retry', async () => {
  const { d, f } = rig();
  const ref = { generation: 1, epoch: 'a' };
  await d.resync(ref);
  const life = d.signal!;
  const old = d.source().capture!;
  const pending = deferred<unknown>();
  f.handlers.set('settings.get', () => pending.promise);
  const read = d.call('settings.get');
  f.handlers.set('zone.get', () => {
    f.ev!({ ...ref, n: 'status.changed', p: status(20, { phase: 'storage_error' }) });
    throw new HostError({ code: 'timeout' });
  });
  await assert.rejects(d.resync(ref), /timeout/);
  assert.equal(d.ready, false);
  assert.ok(life.aborted);
  await assert.rejects(d.readDay('2026-12-18'));
  f.handlers.set('zone.get', () => TABLE);
  await d.resync(ref);
  assert.equal(d.status!.phase, 'storage_error');
  assert.ok(d.ready && d.signal !== life);
  pending.resolve({});
  await assert.rejects(read, /disconnected/);
  await assert.rejects(old.setPaused(false), /disconnected/);
  assert.ok(!f.log.some(([m]) => m === 'day.read' || m === 'capture.setPaused'));
});

test('B7: an overflowing replay queue retains a rare day minimum and sustained resync stops visibly', async () => {
  const f = new Fake();
  let failed = 0;
  const d = new Desktop(f, { onSyncError: () => failed++ });
  const ref = { generation: 0, epoch: '' };
  const date = '2026-12-18';
  f.handlers.set('status.get', () => status(1));
  f.handlers.set('day.read', () => ({ day: {}, storeGen: 1, zoneRev: 3, dataRev: 9 }));
  let calls = 0;
  f.handlers.set('zone.get', () => {
    if (++calls === 1) {
      f.send('day.changed', { storeGen: 1, zoneRev: 3, dataRev: 10, dates: [date] });
      for (let i = 0; i < 80; i++) f.send('zone.changed', TABLE);
    }
    return TABLE;
  });
  await d.resync(ref);
  await assert.rejects(d.readDay(date), /unavailable/);
  assert.equal(calls, 2);
  f.handlers.set('zone.get', () => { calls++; f.send('resync', {}); return TABLE; });
  await assert.rejects(d.resync(ref), /busy/);
  assert.equal(calls, 4);
  assert.equal(failed, 1);
  assert.equal(d.ready, false);
});

test('T-F7: a stale button cannot borrow a newer revision and a late answer cannot replace a newer tray action', async () => {
  const { f, d } = rig();
  await d.resync();
  const ctl = d.source().capture!;
  assert.equal(await ctl.state(), 'recording');
  f.send('status.changed', status(11, { captureRev: 8 }));
  await assert.rejects(ctl.setPaused(true), /conflict/);
  assert.equal(f.log.filter(([m]) => m === 'capture.setPaused').length, 0);
  assert.equal(await ctl.state(), 'recording');
  f.handlers.set('capture.setPaused', () => {
    f.send('status.changed', status(12, { captureRev: 10 }));
    return { paused: true, captureRev: 9, saved: false };
  });
  await assert.rejects(ctl.setPaused(true), /conflict/);
  assert.equal(d.unsavedPause, false);
  assert.equal(d.status!.paused, false);
});

test('T-F3: after a clock rollback a late future window cannot evict the live one', async () => {
  const f = new Fake();
  const then = TABLE.validUntil + 3600;
  const future = { ...TABLE, validFrom: then, validUntil: then + 3600, runs: [{ start: then, end: then + 3600, date: '2026-12-20' }] };
  let now = then;
  const d = new Desktop(f, { clock: () => now * 1000 });
  f.handlers.set('status.get', () => status(1));
  f.handlers.set('zone.get', () => future);
  await d.resync();
  const reply = deferred<ZoneTable>();
  f.handlers.set('zone.get', () => reply.promise);
  const refresh = d.refreshZone(now * 1000);
  now = 1797559200;
  f.send('zone.changed', TABLE);
  reply.resolve(future);
  await refresh;
  f.send('zone.changed', future);
  assert.equal(d.source().today!(now * 1000), '2026-12-18');
});

test('banners: one line per event and only finished events can be dismissed', () => {
  const conn: ConnInfo = { generation: 1, epoch: 'a', state: 'connected', sinceMs: 0, canStart: false, stopping: false };
  // Bad last exit while paused merges into one line.
  const both = banners(conn, status(1, { phase: 'paused', paused: true, unclean: true, lastExit: 'source_failed', lastLost: 2, lastUnconfirmed: 1 }), false);
  assert.equal(both.length, 1);
  assert.equal(both[0]!.id, 'last');
  assert.match(both[0]!.text, /上次运行时记录中断过.*确认丢了 2 秒.*1 秒还不确定有没有存上。$/);
  assert.deepEqual(both[0]!.dismiss, { kind: 'last' });

  // Killed last run (no record) keeps unclean text alone.
  const killed = banners(conn, status(1, { phase: 'paused', paused: true, unclean: true, lastExit: null }), false);
  assert.equal(killed.length, 1);
  assert.equal(killed[0]!.id, 'unclean');
  // The user's own pause is not put down to the crash.
  assert.equal(killed[0]!.text, '上次没有正常退出。');
  assert.deepEqual(killed[0]!.dismiss, { kind: 'last' });

  // Recording carried on by itself: say so, and ask for nothing.
  const on = banners(conn, status(1, { phase: 'recording', paused: false, unclean: true, lastExit: null }), false);
  assert.deepEqual(on.map((b) => [b.id, b.tone, b.text, b.action]), [['unclean', 'info', '上次没有正常退出，已自动继续记录。', undefined]]);
  const after = banners(conn, status(1, { phase: 'recording', paused: false, unclean: true, lastExit: 'write_failed' }), false);
  assert.equal(after[0]!.text, '上次运行时写入出过错。已自动继续记录。');
  // Not recording: no claim that it is.
  const broken = banners(conn, status(1, { phase: 'recovery_needed', paused: false, unclean: true, lastExit: null }), false);
  assert.equal(broken[0]!.text, '上次没有正常退出。');

  // Bad last exit after resuming stays dismissible without the pause sentence.
  const afterResume = banners(conn, status(1, { phase: 'recording', paused: false, unclean: false, lastExit: 'write_failed' }), false);
  assert.equal(afterResume.length, 1);
  assert.equal(afterResume[0]!.id, 'last');
  assert.doesNotMatch(afterResume[0]!.text, /暂停|继续记录/);
  assert.deepEqual(afterResume[0]!.dismiss, { kind: 'last' });

  // A change that was not saved is the reason given, and no crash is claimed.
  const unsaved = '上次的设置没有保存成功，先暂停记录，确认后点“继续”。';
  const held = banners(conn, status(1, { phase: 'paused', paused: true, held: true, unclean: false, lastExit: 'ok' }), false);
  assert.deepEqual(held.map((b) => [b.text, b.tone, b.dismiss]), [[unsaved, 'warn', { kind: 'last' }]]);
  // The retry of the save under it adds no second notice.
  const still = banners(conn, status(1, { phase: 'paused', paused: true, held: true, settings: 'unsaved', unclean: false, lastExit: 'ok' }), false);
  assert.deepEqual(still.map((b) => b.text), [unsaved]);
  const alsoCrashed = banners(conn, status(1, { phase: 'paused', paused: true, held: true, unclean: true, lastExit: null }), false);
  assert.deepEqual(alsoCrashed.map((b) => b.text), [unsaved]);

  // Reset and settled are dismissible (including on consent_needed).
  const reset = banners(conn, status(1, { phase: 'consent_needed', consent: false, paused: true, settings: 'reset' }), false);
  assert.deepEqual(reset.map((b) => [b.id, b.dismiss]), [['reset', { kind: 'reset' }]]);
  const first = banners(conn, status(1, { phase: 'consent_needed', consent: false, paused: true, settled: 'first' }), false);
  assert.equal(first[0]!.id, 'settled');
  assert.equal(first[0]!.tone, 'info');
  assert.match(first[0]!.text, /装好了.*开始菜单.*删掉/);
  assert.deepEqual(first[0]!.dismiss, { kind: 'settled' });
  const updated = banners(conn, status(1, { settled: 'update' }), false);
  assert.equal(updated[0]!.id, 'settled');
  assert.equal(updated[0]!.tone, 'info');
  assert.match(updated[0]!.text, /换成新版.*删掉/);
  assert.deepEqual(updated[0]!.dismiss, { kind: 'settled' });

  // Write loss only: dismissible with shown counts; hides once seen; returns with totals on more loss.
  const loss = banners(conn, status(1, { write: { state: 'ok', ok: false, lost: 2, unconfirmed: 1, pending: 0, committed: 10, full: false, near: false, delayed: false } }), false);
  assert.deepEqual(loss.map((b) => [b.id, b.dismiss]), [['write', { kind: 'write', lost: 2, unconfirmed: 1 }]]);
  const seen = banners(conn, status(1, { seenLost: 2, seenUnconfirmed: 1, write: { state: 'ok', ok: false, lost: 2, unconfirmed: 1, pending: 0, committed: 10, full: false, near: false, delayed: false } }), false);
  assert.equal(seen.length, 0);
  const more = banners(conn, status(1, { seenLost: 2, seenUnconfirmed: 1, write: { state: 'ok', ok: false, lost: 5, unconfirmed: 1, pending: 0, committed: 10, full: false, near: false, delayed: false } }), false);
  assert.equal(more.length, 1);
  assert.match(more[0]!.text, /5 秒.*1 秒/);
  assert.deepEqual(more[0]!.dismiss, { kind: 'write', lost: 5, unconfirmed: 1 });

  // Ongoing write issue cannot be dismissed even with loss counts.
  const ongoingWrite = banners(conn, status(1, { seenLost: 2, write: { state: 'ok', ok: false, lost: 2, unconfirmed: 0, pending: 10, committed: 10, full: false, near: false, delayed: true } }), false);
  assert.equal(ongoingWrite.length, 1);
  assert.equal(ongoingWrite[0]!.dismiss, undefined);
  assert.match(ongoingWrite[0]!.text, /30 秒.*2 秒/);

  // Ongoing conditions never carry dismiss.
  const ongoing = banners(
    { ...conn, state: 'disconnected' },
    status(1, { ipc: 'failed', tray: 'unavailable', phase: 'source_retry', autostartState: 'mismatch', settings: 'unsaved', read: 'stalled', zone: 'fallback' }),
    true,
    true,
  );
  assert.deepEqual(ongoing.map((b) => b.id), ['conn', 'ipc', 'src', 'cfg', 'autostart', 'save', 'read', 'zone']);
  assert.ok(ongoing.every((b) => b.dismiss === undefined));
});

test('book: splits fast cacheOnly batches (16) and slow live batches (2), prioritizes fast queue, and cools down timeout vs miss', async () => {
  const { f, d, setStatus } = rig();
  const PNG_A = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=';
  const PNG_B = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==';
  const apps = Array.from({ length: 20 }, (_, i) => ({
    id: `v${String(i).padStart(32, '0')}`,
    exe: `app${i}.exe`,
    name: `App${i}`,
    category: 'Work',
    policy: 'Standard',
    source: 'catalog',
  }));
  let settingsRev = 1;
  let paused = false;
  const settingsPayload = () => ({
    rev: settingsRev,
    settings: {
      version: 2, rev: settingsRev, mode: 'automatic', paused, autostart: false,
      sites: { enabled: false },
      consent: { granted: true, textVersion: 3 },
      apps, domains: [],
      categories: [{ id: 'Work', name: '工作', colour: 'slate' }],
    },
  });
  setStatus(status(10, { settingsRev, apps: apps.length, paused, phase: 'recording' }));
  f.handlers.set('status.get', () => status(10, { settingsRev, apps: apps.length, paused, phase: paused ? 'paused' : 'recording' }));
  f.handlers.set('settings.get', () => settingsPayload());

  await d.resync();
  const reg = new Registry(d);
  const book = createBook(d, reg, createNames(d, reg));
  await reg.load();

  // Seed cache hits for even indices 0..14 (in first 18 apps); odd indices miss cacheOnly and move to slow queue.
  const calls: { keys: string[]; cacheOnly?: boolean }[] = [];
  const slowGate = deferred<Record<string, { png: string }>>();
  let slowIndex = 0;
  f.handlers.set('apps.describe', (p) => {
    const q = p as { rev: number; keys: string[]; cacheOnly?: boolean };
    calls.push({ keys: q.keys, ...(q.cacheOnly !== undefined ? { cacheOnly: q.cacheOnly } : {}) });
    if (q.cacheOnly) {
      const out: Record<string, { png: string }> = {};
      for (const k of q.keys) {
        const idx = apps.findIndex((a) => a.id === k);
        if (idx % 2 === 0) out[k] = { png: PNG_A };
      }
      return out;
    }
    slowIndex++;
    if (slowIndex === 1) return slowGate.promise;
    const out: Record<string, { png: string }> = {};
    for (const k of q.keys) out[k] = { png: PNG_B };
    return out;
  });

  // Request 18 apps: fastQueue sends 16 then 2 with cacheOnly=true; then slowQueue starts batch of 2.
  book.want(apps.slice(0, 18).map((a) => a.name));
  const wait = () => new Promise((r) => setTimeout(r, 0));
  for (let i = 0; i < 6; i++) await wait();

  assert.equal(calls.length, 3, 'two fast batches (16+2) followed by first slow batch');
  assert.deepEqual(calls[0]!.cacheOnly, true);
  assert.equal(calls[0]!.keys.length, 16);
  assert.deepEqual(calls[1]!.cacheOnly, true);
  assert.equal(calls[1]!.keys.length, 2);
  assert.equal(calls[2]!.cacheOnly, undefined);
  assert.equal(calls[2]!.keys.length, 2);
  // Cached icons already rendered even while slow batch is still pending.
  assert.ok(book.icon('App0')?.startsWith('data:image/png;base64,'));
  assert.equal(book.icon('App1'), null);

  // While slow batch 1 is in flight, page scrolls to App18 & App19: fastQueue must preempt slow batch 2!
  book.want(['App18', 'App19']);
  slowGate.resolve({ [apps[1]!.id]: { png: PNG_B } }); // App1 succeeds, App3 misses -> 60s cooldown
  for (let i = 0; i < 12; i++) await wait();

  assert.equal(calls[3]!.cacheOnly, true, 'new fastQueue items preempt remaining slowQueue batches');
  assert.deepEqual(calls[3]!.keys, [apps[18]!.id, apps[19]!.id]);
  assert.ok(book.icon('App18')?.startsWith('data:image/png;base64,'));
  assert.ok(book.icon('App1')?.startsWith('data:image/png;base64,'));
  assert.equal(book.icon('App3'), null);
  // Every slow batch is capped at 2.
  for (const c of calls) {
    assert.ok(c.keys.length <= (c.cacheOnly ? 16 : 2));
  }

  // Test timeout (10s) vs confirmed miss (60s) cooldowns using controlled clock.
  let now = 1_000_000;
  const origNow = Date.now;
  Date.now = () => now;
  try {
    // Re-add two fresh uncached apps via settings reload.
    const timeoutApp = { id: `v${'a'.repeat(32)}`, exe: 'timeout.exe', name: 'TimeoutApp', category: 'Work', policy: 'Standard', source: 'catalog' };
    const missApp = { id: `v${'b'.repeat(32)}`, exe: 'miss.exe', name: 'MissApp', category: 'Work', policy: 'Standard', source: 'catalog' };
    apps.push(timeoutApp, missApp);
    settingsRev = 2;
    setStatus(status(11, { settingsRev, apps: apps.length, paused: false, phase: 'recording' }));
    f.send('status.changed', status(11, { settingsRev, apps: apps.length, paused: false, phase: 'recording' }));
    await reg.load();

    const retryCalls: { keys: string[]; cacheOnly?: boolean }[] = [];
    f.handlers.set('apps.describe', (p) => {
      const q = p as { keys: string[]; cacheOnly?: boolean };
      retryCalls.push({ keys: q.keys, ...(q.cacheOnly !== undefined ? { cacheOnly: q.cacheOnly } : {}) });
      if (q.cacheOnly) return {};
      if (q.keys.includes(timeoutApp.id)) throw new HostError({ code: 'timeout', retry: true });
      return {};
    });

    book.want(['TimeoutApp']);
    for (let i = 0; i < 4; i++) await wait();
    book.want(['MissApp']);
    for (let i = 0; i < 4; i++) await wait();
    assert.equal(retryCalls.length, 4); // fast+slow for TimeoutApp, fast+slow for MissApp

    // At +9s: neither retries.
    now += 9_000;
    book.want(['TimeoutApp', 'MissApp']);
    for (let i = 0; i < 4; i++) await wait();
    assert.equal(retryCalls.length, 4);

    // At +10s: TimeoutApp retries, MissApp still in 60s cooldown.
    now += 1_000;
    book.want(['TimeoutApp', 'MissApp']);
    for (let i = 0; i < 4; i++) await wait();
    assert.equal(retryCalls.length, 6);
    assert.deepEqual(retryCalls[4]!.keys, [timeoutApp.id]);
    assert.equal(retryCalls[4]!.cacheOnly, true);
    assert.deepEqual(retryCalls[5]!.keys, [timeoutApp.id]);
    assert.equal(retryCalls[5]!.cacheOnly, undefined);

    // At +60s: MissApp retries too.
    now += 50_000;
    book.want(['MissApp']);
    for (let i = 0; i < 4; i++) await wait();
    assert.equal(retryCalls.length, 8);
    assert.deepEqual(retryCalls[6]!.keys, [missApp.id]);
    assert.deepEqual(retryCalls[7]!.keys, [missApp.id]);

    // Paused state: only cacheOnly=true, never slow, no repeated empty checks; resume clears pausedChecked.
    paused = true;
    settingsRev = 3;
    const pausedApp = { id: `v${'c'.repeat(32)}`, exe: 'paused.exe', name: 'PausedApp', category: 'Work', policy: 'Standard', source: 'catalog' };
    apps.push(pausedApp);
    setStatus(status(12, { settingsRev, apps: apps.length, paused: true, phase: 'paused' }));
    f.send('status.changed', status(12, { settingsRev, apps: apps.length, paused: true, phase: 'paused' }));
    await reg.load();

    const pausedCalls: { keys: string[]; cacheOnly?: boolean }[] = [];
    f.handlers.set('apps.describe', (p) => {
      const q = p as { keys: string[]; cacheOnly?: boolean };
      pausedCalls.push({ keys: q.keys, ...(q.cacheOnly !== undefined ? { cacheOnly: q.cacheOnly } : {}) });
      return {};
    });
    book.want(['PausedApp']);
    for (let i = 0; i < 4; i++) await wait();
    book.want(['PausedApp']);
    for (let i = 0; i < 4; i++) await wait();
    assert.equal(pausedCalls.length, 1, 'paused checks cacheOnly once and never sends slow');
    assert.equal(pausedCalls[0]!.cacheOnly, true);

    // Resuming clears pausedChecked so PausedApp is fetched again (fast then slow).
    paused = false;
    settingsRev = 4;
    setStatus(status(13, { settingsRev, apps: apps.length, paused: false, phase: 'recording' }));
    f.send('status.changed', status(13, { settingsRev, apps: apps.length, paused: false, phase: 'recording' }));
    await reg.load();
    book.want(['PausedApp']);
    for (let i = 0; i < 4; i++) await wait();
    assert.equal(pausedCalls.length, 3);
    assert.equal(pausedCalls[1]!.cacheOnly, true);
    assert.equal(pausedCalls[2]!.cacheOnly, undefined);

    // M4a: about-only response (no PNG) records cooldown before notifying listeners so sync redraw->want does not loop.
    const labelApp = { id: `v${'d'.repeat(32)}`, exe: 'label.exe', name: 'LabelOnly', category: 'Work', policy: 'Standard', source: 'catalog' };
    apps.push(labelApp);
    settingsRev = 5;
    setStatus(status(14, { settingsRev, apps: apps.length, paused: false, phase: 'recording' }));
    f.send('status.changed', status(14, { settingsRev, apps: apps.length, paused: false, phase: 'recording' }));
    await reg.load();

    let labelCalls = 0;
    f.handlers.set('apps.describe', () => {
      labelCalls++;
      return { [labelApp.id]: { label: 'Live Label' } };
    });
    const unsub = book.listen((name) => {
      if (name === 'LabelOnly') book.want(['LabelOnly']);
    });
    book.want(['LabelOnly']);
    for (let i = 0; i < 4; i++) await wait();
    unsub();
    assert.equal(labelCalls, 1, 'sync want() from about-only listener must not re-query cacheOnly');
    assert.equal(book.about('LabelOnly'), 'Live Label');

    // M4b: renaming an app while queued in slowQueue refreshes the queued display name.
    const renameApp = { id: `v${'e'.repeat(32)}`, exe: 'ren.exe', name: 'OldName', category: 'Work', policy: 'Standard', source: 'catalog' };
    const gateApp = { id: `v${'f'.repeat(32)}`, exe: 'gate.exe', name: 'GateApp', category: 'Work', policy: 'Standard', source: 'catalog' };
    const gateApp2 = { id: `v${'1'.repeat(32)}`, exe: 'gate2.exe', name: 'GateApp2', category: 'Work', policy: 'Standard', source: 'catalog' };
    apps.push(gateApp, gateApp2, renameApp);
    settingsRev = 6;
    setStatus(status(15, { settingsRev, apps: apps.length, paused: false, phase: 'recording' }));
    f.send('status.changed', status(15, { settingsRev, apps: apps.length, paused: false, phase: 'recording' }));
    await reg.load();

    const firstSlow = deferred<Record<string, { png: string }>>();
    let slowCount = 0;
    f.handlers.set('apps.describe', (p) => {
      const q = p as { keys: string[]; cacheOnly?: boolean };
      if (q.cacheOnly) return {};
      slowCount++;
      if (slowCount === 1) return firstSlow.promise;
      return { [renameApp.id]: { png: PNG_B } };
    });
    book.want(['GateApp', 'GateApp2', 'OldName']);
    for (let i = 0; i < 4; i++) await wait();
    // renameApp is now sitting in slowQueue behind [GateApp, GateApp2]. Rename it via settings reload!
    renameApp.name = 'NewName';
    settingsRev = 7;
    setStatus(status(16, { settingsRev, apps: apps.length, paused: false, phase: 'recording' }));
    f.send('status.changed', status(16, { settingsRev, apps: apps.length, paused: false, phase: 'recording' }));
    await reg.load();
    firstSlow.resolve({});
    for (let i = 0; i < 4; i++) await wait();
    book.want(['NewName']);
    for (let i = 0; i < 6; i++) await wait();
    assert.ok(book.icon('NewName')?.startsWith('data:image/png;base64,'), 'renamed queued app receives icon under new name');

    // 48 KiB base64 threshold: > 20 KiB (27308 chars) and <= 65536 chars accepted; > 65536 chars rejected.
    const bigOk = { id: `v${'2'.repeat(32)}`, exe: 'bigok.exe', name: 'BigOk', category: 'Work', policy: 'Standard', source: 'catalog' };
    const bigTooMuch = { id: `v${'3'.repeat(32)}`, exe: 'bigbad.exe', name: 'BigBad', category: 'Work', policy: 'Standard', source: 'catalog' };
    apps.push(bigOk, bigTooMuch);
    settingsRev = 8;
    setStatus(status(17, { settingsRev, apps: apps.length, paused: false, phase: 'recording' }));
    f.send('status.changed', status(17, { settingsRev, apps: apps.length, paused: false, phase: 'recording' }));
    await reg.load();
    const png40k = 'iVBORw0KGgo' + 'A'.repeat(40_000 - 11);
    const pngOver = 'iVBORw0KGgo' + 'A'.repeat(65_537 - 11);
    f.handlers.set('apps.describe', (p) => {
      const q = p as { keys: string[]; cacheOnly?: boolean };
      if (!q.cacheOnly) return {};
      return { [bigOk.id]: { png: png40k }, [bigTooMuch.id]: { png: pngOver } };
    });
    book.want(['BigOk', 'BigBad']);
    for (let i = 0; i < 6; i++) await wait();
    assert.equal(book.icon('BigOk'), `data:image/png;base64,${png40k}`, '40 KiB base64 PNG accepted under 48 KiB cap');
    assert.equal(book.icon('BigBad'), null, 'PNG exceeding 48 KiB (65536 base64 chars) rejected');
  } finally {
    Date.now = origNow;
    book.stop();
  }
});

test('Settings about: version formatting, copy privacy, and capability-gated rendering', () => {
  // 1. Version formatting & safe degradation.
  assert.equal(formatAboutVersion('0.2.0+0142e0c12345'), 'v0.2.0 · 0142e0c');
  assert.equal(formatAboutVersion('v0.2.0+abc1234'), 'v0.2.0 · abc1234');
  assert.equal(formatAboutVersion('0.2.0'), 'v0.2.0');
  assert.equal(formatAboutVersion('0.2.0-rc.1+fedcba987654'), 'v0.2.0-rc.1 · fedcba9');
  assert.equal(formatAboutVersion('dev'), 'dev');
  assert.equal(formatAboutVersion(''), 'dev');
  assert.equal(formatAboutVersion(undefined), 'dev');
  assert.equal(formatAboutVersion('C:\\Users\\Alice\\OhMyTai'), 'dev');
  assert.equal(formatAboutVersion('bad\nvalue'), 'dev');

  // 2. Copy text strictly excludes paths, usernames, and invalid OS strings.
  const secretPath = 'C:\\Users\\SecretUser\\AppData\\Local\\OhMyTai';
  const copied = versionCopyText({ build: '0.2.0+0142e0c12345', hasDataDir: true, os: 'windows/amd64' });
  assert.equal(copied, 'OhMyTai 0.2.0+0142e0c12345 (windows/amd64)');
  assert.ok(!copied.includes('SecretUser') && !copied.includes('AppData') && !copied.includes('\\'));
  assert.equal(versionCopyText({ build: '0.2.0+0142e0c12345', hasDataDir: true, os: secretPath }), 'OhMyTai 0.2.0+0142e0c12345');
  assert.equal(versionCopyText({ build: '', os: '' }), 'OhMyTai dev');
  assert.equal(versionCopyText(null), 'OhMyTai dev');

  // 3. Minimal DOM harness to verify settingsPage capability gating and zero path exposure.
  type StubEl = {
    tag: string;
    attrs: Record<string, string>;
    children: (StubEl | string)[];
    innerHTML: string;
    content?: { firstElementChild: StubEl };
    setAttribute(k: string, v: string): void;
    appendChild(node: StubEl | string): StubEl | string;
    append(...nodes: (StubEl | string)[]): void;
    cloneNode(): StubEl;
  };
  const makeEl = (tag: string): StubEl => {
    const el: StubEl = {
      tag,
      attrs: {},
      children: [],
      innerHTML: '',
      setAttribute(k, v) { el.attrs[k] = v; },
      appendChild(node) { el.children.push(node); return node; },
      append(...nodes) { el.children.push(...nodes); },
      cloneNode() { return makeEl(tag); },
    };
    if (tag === 'template') el.content = { firstElementChild: makeEl('svg') };
    return el;
  };
  const walk = (n: StubEl | string, out: { dacts: string[]; links: string[]; text: string[] }) => {
    if (typeof n === 'string') { out.text.push(n); return; }
    if (n.attrs['data-dact']) out.dacts.push(n.attrs['data-dact']);
    if (n.attrs['data-link']) out.links.push(n.attrs['data-link']);
    for (const c of n.children) walk(c, out);
  };
  const prevDoc = (globalThis as { document?: unknown }).document;
  (globalThis as { document?: unknown }).document = {
    createElement: (tag: string) => makeEl(tag),
    createTextNode: (s: string) => s,
  };
  try {
    const prefs = {
      version: 2, rev: 1, mode: 'automatic' as const, paused: false, autostart: false,
      granted: true, consentVersion: 3, apps: [], categories: [],
    };
    // Full desktop capabilities: shows version, copy, open data dir, releases & repo links.
    const full = settingsPage(prefs, 2, 0, false, false, null, null, {
      info: { build: '0.2.0+0142e0c12345', hasDataDir: true, os: 'windows/amd64' },
      canCopy: true, canOpenDataDir: true, canOpenLink: true,
    }) as unknown as StubEl;
    const fullOut = { dacts: [] as string[], links: [] as string[], text: [] as string[] };
    walk(full, fullOut);
    assert.ok(fullOut.text.includes('关于'));
    assert.ok(fullOut.text.includes('v0.2.0 · 0142e0c'));
    assert.ok(fullOut.dacts.includes('copy-version'));
    assert.ok(fullOut.dacts.includes('open-data-dir'));
    assert.deepEqual(fullOut.links, ['releases', 'repo']);
    assert.ok(!fullOut.text.join(' ').includes('SecretUser'), 'local path must not render into DOM');

    // Preview / stripped capabilities: hides unsupported buttons and omits section when all absent.
    const previewOnlyVer = settingsPage(prefs, 2, 0, false, false, null, null, {
      info: { build: 'dev' }, canCopy: false, canOpenDataDir: false, canOpenLink: false,
    }) as unknown as StubEl;
    const verOut = { dacts: [] as string[], links: [] as string[], text: [] as string[] };
    walk(previewOnlyVer, verOut);
    assert.ok(verOut.text.includes('dev'));
    assert.ok(!verOut.dacts.includes('copy-version'));
    assert.ok(!verOut.dacts.includes('open-data-dir'));
    assert.equal(verOut.links.length, 0);

    const noCaps = settingsPage(prefs, 2, 0, false, false, null, null, null) as unknown as StubEl;
    const noneOut = { dacts: [] as string[], links: [] as string[], text: [] as string[] };
    walk(noCaps, noneOut);
    assert.ok(!noneOut.text.includes('关于'));
  } finally {
    (globalThis as { document?: unknown }).document = prevDoc;
  }
});

test('disableWailsClientResize turns off Wails JS client-area resize and ignores later setResizable(true)', () => {
  const calls: boolean[] = [];
  const host = {
    _wails: {
      setResizable(value: boolean) {
        calls.push(value);
      },
    },
  };
  disableWailsClientResize(host);
  assert.deepEqual(calls, [false], 'clears any resize state already armed before neutralization');
  host._wails.setResizable(true);
  assert.deepEqual(calls, [false], 'subsequent Go wails:runtime:ready setResizable(true) is ignored');

  // No-ops safely when Wails globals are absent (preview / devbridge).
  assert.doesNotThrow(() => disableWailsClientResize({}));
  assert.doesNotThrow(() => disableWailsClientResize({ _wails: {} }));
});
