// What the review of the merged names found on the page's side: the list kept
// while the times are counted again, one change after another, apps matched by
// their names as they are, and what recording a merged app again takes.

import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createBook } from '../src/desktop/book.ts';
import { Desktop, HostError, type Transport } from '../src/desktop/host.ts';
import { createNames, type NameApp, type NamesView } from '../src/desktop/names.ts';
import { Registry } from '../src/desktop/registry.ts';

const app = (key: string, name: string, seconds: number, over: Partial<NameApp> = {}): NameApp => ({ key, name, seconds, row: false, category: '', stored: 'Other', parts: [], earlier: [], ...over });
const tick = () => new Promise<void>((r) => setTimeout(r, 0));

interface Row { id: string; exe: string; name: string; category: string; policy: string; source: string }
const row = (n: number, name: string, over: Partial<Row> = {}): Row => ({ id: `v${String(n).repeat(32)}`, exe: `app${n}.exe`, name, category: 'Work', policy: 'Standard', source: 'user', ...over });

/** A background that answers the settings and the names as it is told. */
async function rig(rows: Row[], mode: 'automatic' | 'selected' = 'automatic') {
  const state = { rev: 1, namesRev: 1, counted: true, apps: [] as NameApp[], phase: 'recording' };
  const asked: { method: string; params: Record<string, unknown> }[] = [];
  /** Answers a change; by default it is made at once. */
  const hooks: { update?: (p: Record<string, unknown>) => unknown } = {};
  const view = (count: boolean): NamesView => ({ rev: state.rev, namesRev: state.namesRev, counted: count || state.counted, state: '', apps: count || state.counted ? state.apps : state.apps.filter((a) => a.row) });
  const status = () => ({
    statusRev: 1, settingsRev: state.rev, namesRev: state.namesRev, phase: 'recording', stop: null, captureRev: 1, paused: false, consent: true, apps: rows.length, tray: 'ok', ipc: 'ok', read: 'ok',
    settings: 'ok', zone: 'ok', sites: { enabled: false, available: false }, ui: { webview2: 'ok' },
    write: { state: 'ok', ok: true, lost: 0, unconfirmed: 0, pending: 0, committed: 0, full: false, near: false, delayed: false },
    firstDate: '2026-12-02', lastExit: null, unclean: false, storeGen: 1,
  });
  const answer = (method: string, p: Record<string, unknown>): unknown => {
    if (method === 'status.get') return status();
    if (method === 'zone.get') return { zoneRev: 1, id: 'UTC', fallback: false, table: [{ start: 1797436800, end: 1797523200, date: '2026-12-17' }] };
    if (method === 'settings.get') return { rev: state.rev, settings: { version: 2, rev: state.rev, mode, paused: false, autostart: false, sites: { enabled: false }, consent: { granted: true, textVersion: 3 }, apps: rows, domains: [], categories: [{ id: 'Work', name: '工作', colour: 'lake' }, { id: 'Study', name: '学习', colour: 'amber' }, { id: 'Other', name: '其他', colour: 'grey' }] } };
    if (method === 'names.read') return view(p.count === true);
    if (method === 'names.update') return hooks.update ? hooks.update(p) : { rev: state.rev, namesRev: ++state.namesRev, undo: state.namesRev };
    if (method === 'settings.update') return { rev: ++state.rev };
    throw new HostError({ code: 'internal' });
  };
  const transport: Transport = {
    async call(method, params) {
      const p = (params ?? {}) as Record<string, unknown>;
      asked.push({ method, params: p });
      return answer(method, p);
    },
    onEvent() {},
    onConn() {},
    async connection() { return { generation: 0, epoch: '', state: 'connected', sinceMs: 0, canStart: false, stopping: false }; },
    async pickApp() { return null; },
    async listApps() { return []; },
    async startBackground() { return false; },
    async reconnect() {},
  };
  const d = new Desktop(transport);
  await d.resync();
  const reg = new Registry(d);
  const names = createNames(d, reg);
  const book = createBook(d, reg, names);
  await reg.load();
  return { d, reg, names, book, state, asked, hooks };
}

test('the counted list stays while an answer has no times, and the times are counted again', async () => {
  const t = await rig([row(1, 'Editor')]);
  t.state.apps = [app(`OMT-${row(1, 'Editor').id}`, 'Editor', 50, { row: true }), app('old one', 'old one', 900), app('old two', 'old two', 100)];
  await t.names.want();
  const listed = () => t.names.view!.apps.map((a) => a.name);
  assert.equal(listed().length, 3);
  // The background opened the data anew: it has the rows only, until counted.
  t.state.counted = false;
  t.state.namesRev++;
  const seen: number[] = [];
  t.names.listen(() => seen.push(t.names.view!.apps.length));
  await t.names.want(Infinity);
  await t.names.update({ categorize: { keys: ['old one'], category: 'Work' } });
  assert.deepEqual(listed(), ['Editor', 'old one', 'old two']);
  assert.ok(seen.length && seen.every((n) => n === 3), `the list shown had ${seen} apps`);
  assert.ok(t.asked.filter((a) => a.method === 'names.read' && a.params.count === true).length > 1, 'the times are counted again');
});

test('two changes in quick succession are made one after the other, each against the last', async () => {
  const t = await rig([row(1, 'Editor')]);
  t.state.apps = [app('old one', 'old one', 900), app('old two', 'old two', 100)];
  await t.names.want();
  t.hooks.update = async (p) => {
    await tick();
    if (p.namesRev !== t.state.namesRev) throw new HostError({ code: 'conflict' });
    return { rev: t.state.rev, namesRev: ++t.state.namesRev, undo: t.state.namesRev };
  };
  const both = await Promise.all([t.book.put(['old one'], 'Work'), t.book.put(['old two'], 'Study')]);
  assert.deepEqual(both.map((x) => x.why), [null, null]);
});

test('an app is matched by its name as it is, never regardless of case or width', async () => {
  const t = await rig([row(1, 'chrome')]);
  // The background calls these as they are: it does not take them for the same name.
  t.state.apps = [app(`OMT-${row(1, 'chrome').id}`, 'chrome', 50, { row: true }), app('ＣＨＲＯＭＥ', 'ＣＨＲＯＭＥ', 900)];
  await t.names.want();
  assert.equal(t.book.category('ＣＨＲＯＭＥ'), null);
  assert.equal(t.book.entry('ＣＨＲＯＭＥ')!.key, 'ＣＨＲＯＭＥ');
  assert.equal(t.book.entry('Chrome'), null);
  assert.equal(t.book.rule('CHROME'), null);
  await t.book.put([t.book.entry('ＣＨＲＯＭＥ')!.id], 'Study');
  assert.deepEqual(t.asked.find((a) => a.method === 'names.update')!.params.patch, { categorize: { keys: ['ＣＨＲＯＭＥ'], category: 'Study' } });
});

const merged = (rows: Row[], mode: 'automatic' | 'selected') => async () => {
  const t = await rig(rows, mode);
  const [head, ...parts] = rows;
  t.state.apps = [app(`OMT-${head!.id}`, head!.name, 500, { row: true, parts: parts.map((r) => ({ key: `OMT-${r.id}`, name: r.name, seconds: 10, row: true })) })];
  await t.names.want();
  const sent = () => t.asked.filter((a) => a.method === 'settings.update').map((a) => (a.params.patch as { group: unknown }).group);
  return { ...t, sent };
};

test('a merged app partly left out names what is not recorded and what would be again', async () => {
  const rows = [row(1, 'Editor'), row(2, 'Chat', { policy: 'Exclude' }), row(3, 'Player')];
  const t = await merged(rows, 'automatic')();
  assert.deepEqual(t.book.gaps('Editor'), { off: ['Chat'], resume: '恢复记录' });
  const asks = (b: typeof t.book) => { const r = b.resume('Editor')!; return { word: r.word, names: r.names }; };
  assert.deepEqual(asks(t.book), { word: '恢复记录', names: ['Chat'] });
  // Leaving it all out, and taking that back, touches what was recorded and no more.
  const back = t.book.undoOff('Editor')!;
  await t.book.setOff('Editor', true);
  await back();
  assert.deepEqual(t.sent(), [
    { action: 'exclude', head: `OMT-${rows[0]!.id}` },
    { action: 'unexclude', head: `OMT-${rows[0]!.id}`, only: [`OMT-${rows[0]!.id}`, `OMT-${rows[2]!.id}`] },
  ]);
});

test('where only the chosen are recorded, what was never chosen is not said to be taken up again', async () => {
  const rows = [row(1, 'Editor'), row(2, 'Chat', { source: 'catalog' })];
  const t = await merged(rows, 'selected')();
  assert.deepEqual(t.book.gaps('Editor'), { off: ['Chat'], resume: '记录' });
  assert.deepEqual([t.book.resume('Editor')!.word, t.book.resume('Editor')!.names], ['记录', ['Chat']]);
  await t.book.setOff('Editor', false);
  assert.deepEqual(t.sent(), [{ action: 'select', head: `OMT-${rows[0]!.id}`, only: [`OMT-${rows[1]!.id}`] }]);

  // One that was chosen and then left out is taken up again.
  const u = await merged([row(1, 'Editor'), row(2, 'Chat', { policy: 'Exclude' }), row(3, 'Player', { source: 'catalog' })], 'selected')();
  assert.deepEqual([u.book.resume('Editor')!.word, u.book.resume('Editor')!.names], ['恢复记录', ['Chat']]);
});

test('what was named is what is recorded again, though more has been left out since', async () => {
  const rows = [row(1, 'Editor'), row(2, 'Chat', { policy: 'Exclude' }), row(3, 'Player')];
  const t = await merged(rows, 'automatic')();
  const asked = t.book.resume('Editor')!;
  // Another one is left out while the question is open.
  rows[2]!.policy = 'Exclude';
  t.state.rev++;
  await t.reg.load();
  assert.deepEqual(t.book.resume('Editor')!.names, ['Chat', 'Player']);
  await asked.run();
  assert.deepEqual(t.sent(), [{ action: 'restore', head: `OMT-${rows[0]!.id}`, only: [`OMT-${rows[1]!.id}`] }]);
});
