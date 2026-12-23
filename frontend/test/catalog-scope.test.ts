import assert from 'node:assert/strict';
import { test } from 'node:test';
import { FIVE } from '../src/data/categories.ts';
import { blockedNames, canStart, catalogScope, type AppRow, type Preferences, type Scope } from '../src/desktop/catalog.ts';

const row = (id: string, name: string, exe = 'Same.exe'): AppRow =>
  ({ id, name, exe, source: 'user', policy: 'Standard', category: 'Work' });
const group = row('x' + '0'.repeat(32), 'Group');
const legacy = row('', 'Legacy', 'SAME.EXE');
const viewer = row('v' + '1'.repeat(32), 'Viewer');
const player = row('v' + '2'.repeat(32), 'Player');
const company = row('c' + '3'.repeat(32), 'Company');
const exclude = (a: AppRow): AppRow => ({ ...a, policy: 'Exclude' });
const discovered = (a: AppRow): AppRow => ({ ...a, source: 'catalog' });
const prefs = (mode: Scope, ...apps: AppRow[]): Preferences =>
  ({ mode, apps, rev: 6, paused: true, granted: true, autostart: false, categories: [...FIVE] });

test('B1 a designated filename rule can admit comparable namesakes even when a bare observation cannot', () => {
  for (const mode of ['automatic', 'selected'] as const) {
    for (const broad of [legacy, group]) {
      const p = prefs(mode, broad, exclude(viewer));
      assert.ok(blockedNames(p.apps)(group));
      const s = catalogScope(p);
      assert.deepEqual([s.chosen, s.partial, s.stopped, s.excluded], [1, 1, 0, 1]);
      assert.deepEqual(s.rules.map((r) => [r.state, r.included, r.excluded, r.inactive, r.action, r.label]), [
        ['部分排除', true, false, false, 'exclude', '排除整组'],
        ['已排除', false, true, false, 'restore', '取消排除'],
      ]);
      assert.deepEqual(s.option(group, 'exclude'), { label: '排除整组', disabled: false });
      assert.deepEqual(s.option(group, 'select'), { label: '部分排除', disabled: true });
      assert.equal(s.option(viewer, 'select').disabled, true);
      assert.equal(s.option(player, 'select').disabled, false);
      assert.equal(s.option(company, 'select').disabled, true);
      assert.deepEqual(catalogScope({ ...p, paused: false }).rules, s.rules);
    }
  }
});

test('B1 exclusion of the group and either individual cancellation keep the other exclusions in force', () => {
  const both = prefs('selected', exclude(group), exclude(viewer), player);
  const s = catalogScope(both);
  assert.deepEqual(s.rules.map((r) => r.state), ['整组已排除', '已排除', '随组停记']);
  assert.deepEqual([s.chosen, s.stopped, s.excluded], [1, 1, 2]);
  assert.ok(s.rules.every((r) => !r.included && !r.inactive));
  assert.ok(canStart(both), 'the presentation must not change the consent gate');
  assert.equal(catalogScope(prefs('selected', exclude(group), viewer)).rules[1]?.state, '随组停记');
  const restored = catalogScope(prefs('selected', group, exclude(viewer), player));
  assert.deepEqual(restored.rules.map((r) => r.state), ['部分排除', '已排除', '已纳入']);
  assert.deepEqual([restored.chosen, restored.stopped, restored.excluded], [2, 0, 1]);
});

test('B1 automatic discovery is not a manual filename rule, and explicit selection shows its actual reach', () => {
  const apps = [discovered(group), exclude(viewer), discovered(player)];
  const automatic = catalogScope(prefs('automatic', ...apps));
  assert.deepEqual(automatic.rules.map((r) => r.state), ['存疑停记', '已排除', '已纳入']);
  assert.deepEqual(automatic.rules.map((r) => r.artwork), [false, false, true]);
  const manual = catalogScope(prefs('selected', ...apps));
  assert.deepEqual(manual.rules.map((r) => r.inactive), [true, false, true]);
  assert.equal(manual.chosen, 0);
  assert.equal(manual.rules[0]?.label, '指定其余');
  assert.deepEqual(manual.option(group, 'select'), { label: '指定其余', disabled: false });
  const picked = catalogScope(prefs('selected', group, exclude(viewer), discovered(player)));
  assert.deepEqual(picked.rules.map((r) => r.state), ['部分排除', '已排除', '未指定']);
  assert.equal(picked.rules[2]?.action, 'select');
});

test('B1 compare identity kinds, not the number of exclusions or similar-looking filenames', () => {
  const other = row('d' + '4'.repeat(32), 'Other', 'Same2.exe');
  const store = row('p' + '5'.repeat(32), 'Store', '');
  const s = catalogScope(prefs('selected', legacy, exclude(viewer), exclude(player), company, other, store));
  assert.deepEqual(s.rules.map((r) => r.state), ['部分排除', '已排除', '已排除', '存疑停记', '已纳入', '已纳入']);
  assert.deepEqual([s.chosen, s.stopped, s.excluded], [4, 1, 2]);
  const mixed = catalogScope(prefs('selected', legacy, exclude(viewer), exclude(company), player));
  assert.deepEqual(mixed.rules.map((r) => r.state), ['存疑停记', '已排除', '已排除', '存疑停记']);
  assert.deepEqual([mixed.chosen, mixed.stopped, mixed.excluded], [2, 2, 2]);
  assert.ok(mixed.rules.every((r) => !r.included && !r.inactive));
  assert.equal(mixed.option(group, 'select').disabled, true);
  assert.equal(mixed.option(group, 'exclude').disabled, false);
});

const store = row('p' + '5'.repeat(32), 'Atlas');
const moved = { ...store, exe: 'Nova.exe' };
const otherStore = row('p' + '6'.repeat(32), 'Another');

test('B3 a name collision limits a package observation, never all spellings of the same ID', () => {
  for (const mode of ['selected', 'automatic'] as const) {
    for (const restriction of [legacy, group, viewer, company, row('d' + '7'.repeat(32), 'Product')]) {
      const p = prefs(mode, store, exclude(restriction), player);
      const s = catalogScope(p), [app] = s.rules;
      assert.equal(blockedNames(p.apps)(store), true);
      assert.equal(blockedNames(p.apps)(moved), false);
      assert.equal(s.saved(moved), store);
      assert.deepEqual([app?.state, app?.included, app?.off, app?.artwork], ['文件名受限', true, false, false]);
      assert.deepEqual([app?.action, app?.label, app?.disabled], ['exclude', '排除此项', false]);
      assert.deepEqual([s.chosen, s.limited, s.partial, s.excluded], [2, 1, 0, 1]);
      assert.equal(s.stopped, Number(restriction !== viewer));
      assert.deepEqual(s.option(store, 'select'), { label: '已指定', disabled: true, note: '文件名受限' });
      assert.deepEqual(s.option(moved, 'select'), { label: '已指定', disabled: true });
      assert.deepEqual(s.option(store, 'exclude'), { label: '排除此项', disabled: false, note: '文件名受限' });
      assert.deepEqual(s.option(moved, 'exclude'), { label: '排除此项', disabled: false });
      assert.deepEqual(catalogScope({ ...p, paused: false }).rules, s.rules);
    }
    for (const a of [moved, { ...store, exe: '' }]) {
      const s = catalogScope(prefs(mode, a, exclude(group)));
      assert.equal(s.rules[0]?.state, '已纳入');
      assert.equal(s.option(store, 'select').note, '文件名受限');
      assert.equal(s.limited, 0);
    }
    assert.equal(catalogScope(prefs(mode, store, exclude(otherStore))).rules[0]?.state, '已纳入');
  }
});

test('B3 automatic, dormant and selected package rows keep separate membership and controls', () => {
  const known = discovered(store), deny = exclude(group);
  const unrelated = row('v' + '8'.repeat(32), 'Unrelated', 'Other.exe');
  const auto = catalogScope(prefs('automatic', known, deny, unrelated));
  assert.deepEqual(auto.rules.map((r) => r.state), ['文件名受限', '整组已排除', '已纳入']);
  assert.deepEqual([auto.rules[0]?.included, auto.chosen, auto.limited, auto.stopped], [true, 1, 0, 0]);
  const manual = catalogScope(prefs('selected', known, deny));
  assert.deepEqual([manual.rules[0]?.state, manual.rules[0]?.included, manual.chosen, manual.limited], ['未指定', false, 0, 0]);
  for (const s of [manual, catalogScope(prefs('selected', deny))]) {
    assert.deepEqual(s.option(store, 'select'), { label: '指定此项', disabled: false, note: '文件名受限' });
    assert.equal(s.option(moved, 'select').disabled, false);
  }
});

test('B3 direct exclusion follows a package across renames and revoking either rule preserves the other', () => {
  for (const mode of ['selected', 'automatic'] as const) {
    for (const rule of [group, viewer]) {
      for (const other of [rule, exclude(rule)]) {
        const s = catalogScope(prefs(mode, exclude(store), other));
        const app = s.rules[0]!;
        assert.deepEqual([app.state, app.off, app.included, app.action, app.disabled], ['已排除', true, false, 'restore', false]);
        assert.equal(s.limited, 0);
        for (const a of [store, moved, { ...store, exe: '' }]) {
          assert.deepEqual(s.option(a, 'select'), { label: '已排除', disabled: true });
          assert.deepEqual(s.option(a, 'exclude'), { label: '已排除', disabled: true });
        }
        const restored = catalogScope(prefs(mode, store, other));
        assert.equal(restored.rules[0]?.state, other.policy === 'Exclude' ? '文件名受限' : '已纳入');
        assert.ok(restored.rules[0]?.included);
      }
    }
  }
});
