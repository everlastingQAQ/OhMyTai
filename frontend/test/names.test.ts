// The list of apps with merged and historical names: what is laid out from the
// background's answer, which names look alike, and what reading it costs.

import assert from 'node:assert/strict';
import { test } from 'node:test';
import { kinds, sorter } from '../src/data/categories.ts';
import { catalogScope, type Preferences } from '../src/desktop/catalog.ts';
import { alike, bare, entries, headOf, listed, partly, type Entry } from '../src/desktop/entries.ts';
import { namesView, type NameApp, type NamesView } from '../src/desktop/names.ts';

test('a name without what tells two copies of one software apart', () => {
  for (const [a, b] of [
    ['Editor', 'editor'], ['editor.exe', 'Editor'], ['Editor x64', 'editor'], ['Editor (x86)', 'Editor'], ['Editor 64-bit', 'Editor'], ['Python 3.11', 'python'],
    ['Studio 2024', 'studio'], ['Studio v2', 'studio'], ['PotPlayer64', 'PotPlayer'], ['Google Chrome', 'google-chrome'], ['QQ 历史', 'QQ'], ['QQ 历史 历史', 'qq'], ['微信 3.9', '微信'],
  ] as const) assert.equal(bare(a), bare(b), `${a} / ${b}`);
  for (const [a, b] of [['Editor', 'Editor Pro'], ['360', '3'], ['工具 001', '工具 002'], ['记事本', '画图']] as const) assert.notEqual(bare(a), bare(b), `${a} / ${b}`);
  assert.equal(bare('未命名应用 123456'), '', 'what has no name is like nothing');
});

const row = (n: number, name: string, over: Partial<Preferences['apps'][number]> = {}): Preferences['apps'][number] =>
  ({ id: `v${String(n).repeat(32)}`, exe: `${name.toLowerCase()}.exe`, name, category: 'Work', policy: 'Standard', source: 'user', ...over });
const prefs = (...apps: Preferences['apps']): Preferences => ({ rev: 1, mode: 'automatic', granted: true, paused: false, autostart: false, apps, categories: [...kinds().all] });
const app = (key: string, name: string, seconds: number, over: Partial<NameApp> = {}): NameApp => ({ key, name, seconds, row: false, category: '', stored: 'Other', parts: [], earlier: [], ...over });
const view = (...apps: NameApp[]): NamesView => ({ rev: 1, namesRev: 1, counted: true, state: '', apps });
const lay = (p: Preferences, v: NamesView | null) => entries(p, catalogScope(p), v, kinds());
const by = (all: Entry[], name: string) => all.find((e) => e.name === name)!;

test('rows, history and merged names as one list', () => {
  const p = prefs(row(1, 'Editor'), row(2, 'Chat', { policy: 'Exclude' }));
  const key = `OMT-v${'1'.repeat(32)}`;
  const all = lay(p, view(
    app(key, 'Editor', 90, { row: true, stored: '', parts: [{ key: `OMT-v${'2'.repeat(32)}`, name: 'Chat', seconds: 30, row: true }, { key: 'old editor', name: 'old editor', seconds: 10, row: false }] }),
    app('Browser', 'Browser', 50, { category: 'k0000dead' }),
    app('Player', 'Player', 20, { stored: 'Entertainment' }),
  ));
  assert.deepEqual(all.map((e) => [e.name, e.seconds, e.category]), [['Editor', 90, 'Work'], ['Browser', 50, 'Uncategorized'], ['Player', 20, 'Entertainment']], 'a merged row is not listed again; a category that is gone is none');
  const editor = by(all, 'Editor');
  assert.deepEqual([editor.key, editor.rows.length, editor.parts.length, listed(editor), partly(editor)], [key, 2, 2, true, true]);
  assert.deepEqual(lay(p, null).map((e) => [e.name, e.seconds, partly(e)]), [['Chat', 0, false], ['Editor', 0, false]], 'without the list, the rows as they are');
});

test('what looks alike is put first, and a row goes before a name of the history', () => {
  const p = prefs(row(1, 'Code'));
  const all = lay(p, view(app(`OMT-v${'1'.repeat(32)}`, 'Code', 5, { row: true }), app('code', 'code 历史', 500), app('Code x64', 'Code x64', 100), app('Browser', 'Browser', 900)));
  const code = by(all, 'Code'), old = by(all, 'code 历史');
  assert.deepEqual(all.filter((e) => e !== code).filter(alike(code)).map((e) => e.name).sort(), ['Code x64', 'code 历史']);
  assert.equal(headOf(code, [old]).name, 'Code');
  assert.equal(headOf(old, [by(all, 'Browser'), code]).name, 'Code', 'the one with a row gives the name and the rules');
  assert.equal(headOf(old, [by(all, 'Browser')]).name, 'code 历史', 'else the one that was chosen first');
});

test('an answer that does not add up is refused whole', () => {
  const good = { rev: 1, namesRev: 1, counted: true, state: '', apps: [app('a', 'a', 1)] };
  assert.deepEqual(namesView(good), good);
  for (const bad of [null, {}, { ...good, apps: [{ ...good.apps[0], seconds: -1 }] }, { ...good, apps: [{ ...good.apps[0], name: '' }] }, { ...good, apps: [{ ...good.apps[0], parts: null }] }, { ...good, rev: 1.5 }]) {
    assert.throws(() => namesView(bad), JSON.stringify(bad));
  }
});

test('a name sorted by hand into none counts in none, and a category that is gone is none', () => {
  const sort = sorter(kinds(), () => null), of = (stored: string) => sort({ kind: 'app', name: 'x' }, stored);
  assert.deepEqual([of('uncategorized'), of('k0000dead'), of('work'), of('other')], ['Uncategorized', 'Uncategorized', 'Work', 'Other']);
});
