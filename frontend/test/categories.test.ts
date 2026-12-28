// The categories time is counted under (src/data/categories.ts): where an app
// is now decides for all of its time, whatever was stored with it.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { FIVE, kinds, mostOf, NONE, sorter, type Category } from '../src/data/categories.ts';
import { parseSnapshot } from '../src/data/contract.ts';
import { buildDay, sortedDay } from '../src/data/model.ts';
import { rowsOf, sharesOf } from '../src/data/stats.ts';
import { daySum, sorted } from '../src/data/sums.ts';
import { v2Day, type Seg } from '../src/demo/v2.ts';

const own: Category = { id: 'k0123abcd', name: '写作', colour: 'teal' };
/** Work has been taken away, and there is one of the user's own before the others. */
const MINE = kinds([own, ...FIVE.slice(1)]);
const app = (name: string) => ({ kind: 'app' as const, name }), site = (name: string) => ({ kind: 'site' as const, name });

test('what there is to show for a category, and its place', () => {
  assert.deepEqual(kinds().all, FIVE);
  assert.deepEqual([MINE.of(own.id), MINE.of('Study').name, MINE.of(NONE)], [own, '学习', { id: NONE, name: '未分类', colour: 'grey' }]);
  assert.equal(MINE.of('').name, '未分类');
  assert.equal(MINE.of('reading‮\u0007').name, 'reading', 'a word nobody knows, without what does not belong into a page');
  const order = [NONE, 'odd', 'Other', own.id, 'Study'].sort((a, b) => MINE.rank(a) - MINE.rank(b));
  assert.deepEqual(order, [own.id, 'Study', 'Other', 'odd', NONE]);
});

test('the present category of an app, else the one that was stored', () => {
  let asked = 0;
  const now: Record<string, string> = { Editor: own.id, Zed: NONE }, sort = sorter(MINE, (name) => { asked++; return now[name] ?? null; });
  assert.deepEqual([sort(app('Editor'), 'work'), sort(app('Editor'), 'study'), sort(app('Zed'), 'work')], [own.id, own.id, NONE]);
  assert.equal(asked, 2, 'asked once about each');
  assert.deepEqual([sort(app('Gone'), 'study'), sort(app('Gone'), 'other')], ['Study', 'Other'], 'nobody knows this app any more');
  assert.equal(sort(app('Gone'), 'work'), NONE, 'nor is there that category any more');
  assert.deepEqual([sort(site('docs.example'), 'study'), sort(site('Editor'), 'study')], ['Study', 'Study'], 'a site is no app');
  assert.deepEqual([sort(app('Gone'), 'reading'), sort(app('Gone'), '')], ['reading', NONE]);
});

test('a day and its sum under the present categories: the same time, counted elsewhere', () => {
  const ACTIVE = 6, at = (h: number) => h * 60, date = '2026-12-17';
  const seg = (s: number, e: number, name: string, cat: string, domain?: string): Seg => ({ s: at(s), e: at(e), r: ACTIVE, t: { app: name, cat, ...(domain ? { domain } : {}) } });
  const day = buildDay(parseSnapshot(v2Day('Asia/Shanghai', date, [seg(8, 10, 'Editor', 'work'), seg(10, 11, 'Editor', 'study'), seg(11, 12, 'Browser', 'study', 'docs.example'), seg(13, 14, 'Old', 'work')], Number.MAX_SAFE_INTEGER), date, { v2: true }), Number.MAX_SAFE_INTEGER);
  const sort = sorter(MINE, (name) => (name === 'Editor' ? own.id : null)), sum = sorted(daySum(day), sort), shares = (uses: typeof sum.uses) => sharesOf(uses, MINE).map((x) => [x.id, x.seconds / 3600]);
  assert.deepEqual(shares(sum.uses), [[own.id, 3], ['Study', 1], [NONE, 1]]);
  assert.equal(sum.total, daySum(day).total);
  assert.deepEqual(sum.runs, daySum(day).runs);
  assert.deepEqual(shares(daySum(sortedDay(day, sort)).uses), shares(sum.uses), 'the same either way round');
  assert.deepEqual(rowsOf(sum.uses).map((r) => [r.name, r.category, r.sites.map((s) => s.name)]), [['Editor', own.id, []], ['Browser', 'Study', ['docs.example']], ['Old', NONE, []]]);
  assert.deepEqual(shares(daySum(day).uses.map((u) => ({ ...u, category: u.category === 'work' ? 'Study' : own.id }))), [[own.id, 2], ['Study', 3]], 'what was given stays as it was');
});

test('the one with the most', () => {
  assert.equal(mostOf(new Map([['a', 1], ['b', 3], ['c', 3]])), 'b');
  assert.equal(mostOf(new Map()), '');
});
