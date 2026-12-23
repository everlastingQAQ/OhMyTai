import assert from 'node:assert/strict';
import { mock, test } from 'node:test';
import { FIVE } from '../src/data/categories.ts';
import { blockedNames, canStart, categoryError, choices, matchKey, newId, preferences, revision,
  type AppRow } from '../src/desktop/catalog.ts';

const row = (id = 'v' + 'a'.repeat(32), exe = 'Editor.exe'): AppRow => ({
  id, exe, name: 'Editor', category: 'Work', source: 'catalog', policy: 'Standard',
});
const prefs = (settings = {}) => ({
  rev: 7,
  settings: { version: 2, rev: 7, consent: { granted: false }, paused: true, mode: 'automatic',
    apps: [], sites: { enabled: false }, domains: [], autostart: true, categories: FIVE, ...settings },
});

test('T01 automatic empty scope is ready to ask, selected requires a positive explicit choice', () => {
  const automatic = preferences(prefs());
  assert.ok(canStart(automatic));
  assert.equal(automatic.granted, false);
  assert.equal(automatic.autostart, true);
  for (const apps of [[], [row()], [{ ...row(), source: 'user', policy: 'Exclude' }]]) {
    assert.equal(canStart(preferences(prefs({ mode: 'selected', apps }))), false);
  }
  const picked = { ...row(), source: 'user' };
  assert.equal(canStart(preferences(prefs({ mode: 'selected', apps: [picked] }))), true);
});

test('Categories: the user may rename, add and remove any, and an app is in one of those or in none', () => {
  const own = { id: 'k0123abcd', name: '写作 ✍️', colour: 'teal' }, list = [{ ...FIVE[1]!, name: '念书', colour: 'moss' }, own];
  const p = preferences(prefs({ categories: list, apps: [{ ...row(), category: own.id }, { ...row('v' + 'b'.repeat(32), 'Zed.exe'), name: 'Zed', category: 'Uncategorized' }] }));
  assert.deepEqual(p.categories, list);
  assert.deepEqual(p.apps.map((a) => a.category), [own.id, 'Uncategorized']);
  assert.deepEqual(preferences(prefs({ categories: [] })).categories, [], 'all of them may be gone');
  // An app cannot be in one that is not there.
  assert.throws(() => preferences(prefs({ categories: list, apps: [row()] })));
  for (const bad of [undefined, null, {}, [null], [{ ...own, id: 'k0123abc' }], [{ ...own, id: 'work' }], [{ ...own, id: 'Uncategorized' }], [own, own],
    [{ ...own, name: '' }], [{ ...own, name: ' ' }], [{ ...own, name: 'x'.repeat(97) }], [{ ...own, name: 7 }], [{ ...own, colour: '#fff' }], [{ id: own.id, name: own.name }],
    Array.from({ length: 65 }, (_, i) => ({ ...own, id: `k${String(i).padStart(8, '0')}` }))]) {
    assert.throws(() => preferences(prefs({ categories: bad })), JSON.stringify(bad)?.slice(0, 80));
  }
  // What the running system suggests for a new app knows the five words only.
  assert.equal(choices([row()])[0]!.category, 'Work');
  assert.throws(() => choices([{ ...row(), category: own.id }]));
});

test('What a category can be called', () => {
  const all = [...FIVE, { id: 'k0123abcd', name: 'Reading', colour: 'teal' }], why = (name: string, id: string | null = null) => categoryError(name, all, id);
  for (const fine of ['写作', 'a', '看 书', '👩‍💻 代码', 'C++ / Go', '一'.repeat(20), '😀'.repeat(20)]) assert.equal(why(fine), null, fine);
  for (const bad of ['', '一'.repeat(21), '写\t作', '写\n作', '写\u200b作', '全部', '未分类', '不记录', '工作', 'READING']) assert.notEqual(why(bad), null, bad);
  assert.equal(why('reading', 'k0123abcd'), null, 'its own name in other letters');
  assert.notEqual(why('学习', 'k0123abcd'), null);
  const ids = Array.from({ length: 200 }, () => newId(all));
  assert.ok(ids.every((id) => /^k[0-9a-f]{8}$/.test(id)) && new Set(ids).size > 190);
  // One that is taken is not given again.
  const rolls = [0x0123abcd, 0x0123abcd, 7], roll = mock.method(crypto, 'getRandomValues', (to: Uint32Array) => { to[0] = rolls.shift()!; return to; });
  assert.equal(newId(all), 'k00000007');
  roll.mock.restore();
});

test('T02 only an original selected scope can use text v2, and a v2 automatic grant must cite text v3', () => {
  const legacy = { mode: 'selected', consent: { granted: true, textVersion: 2 }, apps: [{ ...row(''), source: 'user' }] };
  assert.ok(preferences(prefs(legacy)).granted);
  assert.throws(() => preferences(prefs({ ...legacy, apps: [] })));
  assert.throws(() => preferences(prefs({ ...legacy, mode: 'automatic' })));
  assert.ok(preferences(prefs({ consent: { granted: true, textVersion: 3 }, paused: false })).granted);
  assert.throws(() => preferences(prefs({ consent: { granted: true, textVersion: 4 } })));
});

test('Reject malformed, stale and inconsistent cross-version payloads as a whole', () => {
  assert.throws(() => revision({ rev: 2 }, 3));
  assert.throws(() => preferences(prefs(), 8));
  for (const rev of [0, -1, null, undefined, 3.2, 1e20, '2']) assert.throws(() => revision({ rev }));
  for (const bad of [{ version: 1 }, { rev: 8 }, { rev: 6 }, { mode: 'any' }, { consent: 'true' }, { paused: false },
    { sites: { enabled: true } }, { domains: ['example.invalid'] }, { autostart: 'false' }, { apps: null }, { apps: [null] }]) {
    assert.throws(() => preferences(prefs(bad)));
  }
  for (const change of [{ source: 'other' }, { id: '' }, { category: 'unknown' }, { policy: null }, { name: 'abc.com' },
    { id: 'v0' }, { exe: '' }, { exe: 'a/b.exe' }, { exe: 'C:\\secret\\sample.exe' }, { record: 'hidden' }]) {
    assert.throws(() => preferences(prefs({ apps: [{ ...row(), ...change }] })));
  }
  assert.throws(() => preferences(prefs({ apps: [row(), { ...row(), name: 'Second' }] })));
  assert.throws(() => preferences(prefs({ apps: [row(), { ...row('x' + '0'.repeat(32)), name: 'editor' }] })));
});

test('Picker and settings use matching identities and distinguish separate applications with a shared name', () => {
  const a = row('p' + '1'.repeat(32), ''), b = row('p' + '2'.repeat(32), 'Host.exe');
  assert.equal(choices([a, b]).length, 2);
  assert.notEqual(matchKey(a), matchKey(b));
  assert.equal(matchKey(row('')), matchKey(row('x' + '0'.repeat(32), 'EDITOR.EXE')));
  for (const bad of [null, {}, [], 'file.exe', [row('')], [row('p' + '1'.repeat(32), 'x/y.exe')], Array(1025).fill(row())]) {
    if (Array.isArray(bad) && !bad.length) assert.deepEqual(choices(bad), []);
    else assert.throws(() => choices(bad));
  }
  assert.equal(choices([{ ...a, hint: 'Viewer · Example' }])[0]?.hint, 'Viewer · Example');
  for (const hint of ['C:\\private\\A', 'https://example.invalid', 'hidden\ntext', 'a'.repeat(150), null]) {
    assert.throws(() => choices([{ ...a, hint }]));
  }
  assert.throws(() => preferences(prefs({ apps: [{ ...row(), hint: 'Should not persist' }] })));
  const blocked = blockedNames([{ ...row(), policy: 'Exclude' }]);
  assert.equal(blocked(row('x' + '0'.repeat(32))), true);
  assert.equal(blocked(row('v' + 'b'.repeat(32))), false);
  assert.equal(blocked(row('x' + '0'.repeat(32), 'Editor2.exe')), false);
  const weak = blockedNames([{ ...row(''), source: 'user', policy: 'Exclude' }]);
  assert.equal(weak(row()), true);
})
