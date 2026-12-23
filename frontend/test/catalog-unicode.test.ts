import assert from 'node:assert/strict';
import { test } from 'node:test';
import { FIVE } from '../src/data/categories.ts';
import { catalogKey, catalogScope, choices, matchKey, nameError, preferences, validHint,
  type AppRow, type Scope } from '../src/desktop/catalog.ts';

const row = (exe: string, id = '', name = exe.slice(0, -4)): AppRow =>
  ({ id, exe, name, category: 'Study', policy: 'Standard', source: 'user' });
const read = (apps: AppRow[], mode: Scope = 'selected') => preferences({
  rev: 9, settings: { rev: 9, version: 2, consent: { granted: true, textVersion: mode === 'selected' ? 2 : 3 },
    paused: true, mode, apps, sites: { enabled: false }, domains: [], autostart: false, categories: FIVE },
});
const v = 'v' + 'a'.repeat(32), x = 'x' + 'b'.repeat(32);
const pairs = [
  ['ONE', 'one', true], ['ΟΣ', 'ος', false], ['ΟΣ', 'οσ', true], ['İDEA', 'idea', true],
  ['I', 'ı', false], ['ẞ', 'ß', true], ['SS', 'ß', false], ['𐐀', '𐐨', true],
] as const;

test('B2 display names and filename rules use the scalar mapping in both directions', () => {
  for (const [a, b, same] of pairs) {
    for (const [left, right] of [[a, b], [b, a]] as const) {
      const first = row(left + '-1.exe'), second = row(right + '-1.EXE', x);
      assert.equal(matchKey(first) === matchKey(second), same);
      assert.equal(!!nameError(second.name, [first], -1), same);
      assert.equal(nameError(second.name, [first], 0), null);
      if (same) {
        assert.throws(() => read([first, { ...second, name: 'Alias' }]), /Duplicate/);
        assert.throws(() => read([first, row('Other.exe', v, second.name)]), /Duplicate/);
      } else {
        assert.deepEqual(read([first, second]).apps, [first, second]);
      }
    }
  }
  assert.notEqual(catalogKey('i\u0307.exe'), catalogKey('İ.exe'));
  assert.notEqual(catalogKey('e\u0301.exe'), catalogKey('é.exe'));
  assert.equal(catalogKey('\u0085 ΟΣ-1.EXE \u3000'), 'οσ-1.exe');
  assert.notEqual(catalogKey('\ufeffA.exe'), catalogKey('a.exe'));
  assert.equal(nameError('Foo.exe', [{ name: 'Foo' }], -1), null);
});

test('B2 picked rule, action, scope counts and exclusion status agree for legacy and current entries', () => {
  for (const mode of ['automatic', 'selected'] as const) {
    for (const [a, b, same] of pairs) {
      for (const [left, right] of [[a, b], [b, a]] as const) {
        const group = row(left + '-1.exe', mode === 'selected' ? '' : x, 'Group');
        const target = row(right + '-1.exe', v, 'Target');
        const pick = row(target.exe, 'x' + 'c'.repeat(32));
        const scope = catalogScope(read([{ ...group, policy: 'Exclude' }, target], mode));
        assert.equal(scope.saved(pick)?.exe, same ? group.exe : undefined);
        assert.deepEqual(scope.option(pick, 'exclude'), { label: same ? '整组已排除' : '排除整组', disabled: same });
        assert.equal(scope.option(target, 'select').label, same ? '随组停记' : '已指定');
        assert.deepEqual(scope.rules.map((r) => r.state), ['整组已排除', same ? '随组停记' : '已纳入']);
        assert.deepEqual(scope.rules.map((r) => r.included), [false, !same]);
        assert.deepEqual([scope.chosen, scope.excluded, scope.stopped], [1, 1, Number(same)]);
        const precise = catalogScope(read([group, { ...target, policy: 'Exclude' }], mode));
        assert.equal(precise.rules[0]?.state, same ? '部分排除' : '已纳入');
        assert.equal(precise.rules[0]?.label, '排除整组');
        assert.equal(precise.rules[1]?.action, 'restore');
        const uncertain = row(group.exe, 'c' + 'd'.repeat(32));
        assert.equal(precise.option(uncertain, 'select').disabled, same);
        assert.equal(precise.partial, Number(same));
      }
    }
  }
});

test('B2 keep distinct stored identities and reject damaged payloads as a whole', () => {
  const first = row('ος-1.exe', x), second = row('ΟΣ-1.exe', v);
  assert.deepEqual(read([first, second], 'automatic').apps, [first, second]);
  assert.throws(() => read([first, { ...second, id: x }]), /Duplicate/);
  assert.throws(() => read([first, { ...second, name: 'ος-1' }]), /Duplicate/);
  for (const exe of ['\u0085A.exe', '\u3000A.exe', '\ud800.exe', '\udfff.exe', '坏\ufffd.exe', 'A.exe\n']) {
    assert.throws(() => choices([{ ...second, exe }]));
  }
  for (const name of ['\ud801', 'I\u0307', '𐐀'.repeat(25), 'Ａ\n', 'ΟΣ ', '.exe']) {
    assert.throws(() => read([first, { ...second, name }]));
  }
  assert.equal(nameError('𐐀'.repeat(24) + '.EXE', [], -1), null);
  assert.ok(validHint('𐐀'.repeat(72) + ' · Δ'));
  assert.ok(!validHint('𐐀'.repeat(73)));
  assert.ok(!validHint('Σ · ς · σ'));
});
