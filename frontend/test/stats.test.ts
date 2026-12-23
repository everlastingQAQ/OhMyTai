// Days, weeks, months and years, what they add up to (src/data/stats.ts), and
// what a page of them has to read (src/ui/look.ts). The calendar is that of
// December 2026: the 21st is a Monday.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { kinds } from '../src/data/categories.ts';
import { before, dates, dayOfWeek, hoursOf, monday, picker, rowsOf, secondsOf, sharesOf, spanOf, totalOf, turned, type By } from '../src/data/stats.ts';
import type { DaySum, Use } from '../src/data/sums.ts';
import { halfYear, needs } from '../src/ui/look.ts';
import { START } from '../src/ui/state.ts';

const TODAY = '2026-12-25';
const use = (key: string, category: string, hour: number, seconds: number): Use => ({ target: { key, kind: key.startsWith('site:') ? 'site' : 'app', name: key.slice(key.indexOf(':') + 1) }, category, hour, seconds });
const day = (date: string, uses: Use[] = []): DaySum => ({ date, total: uses.reduce((n, u) => n + u.seconds, 0), uses, runs: [] });
const span = (by: By, at: string, today = TODAY) => { const s = spanOf(by, at, today); return [s.from, s.to, s.end, s.now]; };

test('a week begins on Monday; a month and a year are those of the calendar', () => {
  assert.deepEqual(['2026-12-21', '2026-12-27'].map(dayOfWeek), [0, 6]);
  assert.deepEqual(['2026-12-21', '2026-12-25', '2026-12-27', '2027-01-03'].map(monday), ['2026-12-21', '2026-12-21', '2026-12-21', '2026-12-28']);
  assert.deepEqual(span('day', TODAY), [TODAY, TODAY, TODAY, true]);
  assert.deepEqual(span('day', '2026-12-24'), ['2026-12-24', '2026-12-24', '2026-12-24', false]);
  assert.deepEqual(span('week', TODAY), ['2026-12-21', '2026-12-27', TODAY, true]);
  assert.deepEqual(span('week', '2026-12-16'), ['2026-12-14', '2026-12-20', '2026-12-20', false]);
  assert.deepEqual(span('week', '2026-12-31', '2027-01-01'), ['2026-12-28', '2027-01-03', '2027-01-01', true]);
  assert.deepEqual(span('month', TODAY), ['2026-12-01', '2026-12-31', TODAY, true]);
  assert.deepEqual(span('month', '2026-02-10'), ['2026-02-01', '2026-02-28', '2026-02-28', false]);
  assert.deepEqual(span('month', '2028-02-29', '2028-03-01'), ['2028-02-01', '2028-02-29', '2028-02-29', false]);
  assert.deepEqual(span('year', TODAY), ['2026-01-01', '2026-12-31', TODAY, true]);
  assert.deepEqual(span('year', '2025-06-06'), ['2025-01-01', '2025-12-31', '2025-12-31', false]);
  assert.deepEqual(dates('2026-12-30', '2027-01-02'), ['2026-12-30', '2026-12-31', '2027-01-01', '2027-01-02']);
  assert.deepEqual(dates('2026-12-30', '2026-12-29'), []);
});

test('a step keeps its place, and never leaves what is recorded', () => {
  const step = (by: By, at: string, n: 1 | -1, first: string | null = null) => turned(by, at, n, first, TODAY);
  assert.deepEqual([step('day', TODAY, -1), step('day', TODAY, 1), step('day', '2026-12-24', 1)], ['2026-12-24', null, TODAY]);
  assert.deepEqual([step('week', TODAY, -1), step('week', '2026-12-18', 1), step('week', '2026-12-21', 1)], ['2026-12-18', TODAY, null]);
  assert.equal(step('week', '2026-12-20', 1), TODAY, 'no Sunday that is still to come');
  assert.deepEqual([step('month', '2026-03-31', -1), step('month', '2026-01-31', 1), step('month', TODAY, -1)], ['2026-02-28', '2026-02-28', '2026-11-25']);
  assert.deepEqual([step('month', '2026-01-10', -1), step('month', '2026-11-30', 1)], ['2025-12-10', TODAY]);
  assert.deepEqual([step('year', TODAY, -1), step('year', '2024-02-29', 1), step('year', '2025-12-31', 1), step('year', TODAY, 1)], ['2025-12-25', '2025-02-28', TODAY, null]);
  // The first day lies in the span before, though later than the same place in it.
  assert.equal(step('week', TODAY, -1, '2026-12-20'), '2026-12-20');
  assert.equal(step('month', '2026-12-02', -1, '2026-11-15'), '2026-11-15');
  for (const by of ['day', 'week', 'month', 'year'] as const) assert.equal(step(by, TODAY, -1, spanOf(by, TODAY, TODAY).from), null, `nothing recorded before: ${by}`);
});

test('the one before: while ours runs only as far as it has come', () => {
  const was = (by: By, at: string, today = TODAY) => { const b = before(spanOf(by, at, today)); return [b.from, b.to, b.cut]; };
  assert.deepEqual(was('day', TODAY), ['2026-12-24', '2026-12-24', true]);
  assert.deepEqual(was('day', '2026-12-24'), ['2026-12-23', '2026-12-23', false]);
  assert.deepEqual(was('week', TODAY), ['2026-12-14', '2026-12-18', true]);
  assert.deepEqual(was('week', '2026-12-27', '2026-12-27'), ['2026-12-14', '2026-12-20', true], 'its last day is not over either');
  assert.deepEqual(was('week', '2026-12-14'), ['2026-12-07', '2026-12-13', false]);
  assert.deepEqual(was('month', TODAY), ['2026-11-01', '2026-11-25', true]);
  assert.deepEqual(was('month', '2026-12-31', '2026-12-31'), ['2026-11-01', '2026-11-30', false], 'November has no 31st');
  assert.deepEqual(was('month', '2026-03-01'), ['2026-02-01', '2026-02-28', false]);
  assert.deepEqual(was('year', TODAY), ['2025-01-01', '2025-12-25', true]);
  assert.deepEqual(was('year', '2028-02-29', '2028-02-29'), ['2027-01-01', '2027-02-28', true]);
  assert.deepEqual(was('year', '2025-03-03'), ['2024-01-01', '2024-12-31', false]);
});

const WEEK = [
  day('2026-12-21', [use('app:Editor', 'work', 9, 3000), use('app:Editor', 'study', 10, 600), use('site:a.example', 'study', 10, 1200)]),
  day('2026-12-22'),
  day('2026-12-23', [use('app:Editor', 'work', 9, 600), use('site:a.example', 'entertainment', 21, 1200), use('app:Zed', 'odd', 22, 60)]),
];
const USES = WEEK.flatMap((d) => d.uses);

test('picked out: a category, a target, or a target within a category', () => {
  const of = (cat: string | null, target: string | null) => totalOf(WEEK, picker(cat, target));
  assert.equal(picker(null, null), null);
  assert.deepEqual([totalOf(WEEK), of('work', null), of(null, 'app:Editor'), of('study', 'app:Editor'), of('work', 'site:a.example')], [6660, 3600, 4200, 600, 0]);
  assert.equal(secondsOf(WEEK[2]!.uses, picker('work', null)), 600);
});

test('targets by time, each with the category it mostly belongs to', () => {
  assert.deepEqual(rowsOf(USES).map((r) => [r.key, r.kind, r.name, r.seconds, r.category]), [
    ['app:Editor', 'app', 'Editor', 4200, 'work'], ['site:a.example', 'site', 'a.example', 2400, 'study'], ['app:Zed', 'app', 'Zed', 60, 'odd'],
  ]);
  assert.deepEqual(rowsOf(USES, picker('study', null)).map((r) => [r.key, r.seconds]), [['site:a.example', 1200], ['app:Editor', 600]]);
  assert.equal(rowsOf([use('app:Editor', 'study', 9, 60), use('app:Editor', 'work', 9, 90)])[0]!.category, 'work', 'not the one that came first');
  assert.deepEqual(rowsOf([use('app:b', 'work', 1, 5), use('app:a', 'work', 1, 5)]).map((r) => r.key), ['app:a', 'app:b'], 'equal ones keep their places');
});

test('shares keep the user\'s order of categories, whoever leads', () => {
  const k = kinds(['study', 'work', 'entertainment'].map((id) => ({ id, name: id, colour: 'grey' })));
  assert.deepEqual(sharesOf([...USES, use('app:New', 'Uncategorized', 9, 5)], k).map((c) => [c.id, c.seconds]),
    [['study', 1800], ['work', 3600], ['entertainment', 1200], ['odd', 60], ['Uncategorized', 5]], 'one nobody knows after them, and what is in none last');
});

test('usual hours: over every such day of the week, used or not', () => {
  const avg = hoursOf([...WEEK, day('2026-12-28')], null);
  assert.deepEqual([avg[0]![9], avg[0]![10], avg[1]![9], avg[2]![9], avg[2]![21]], [1500, 900, 0, 600, 1200]);
  assert.equal(hoursOf(WEEK, picker('study', null))[0]![10], 1800);
  assert.ok(avg.length === 7 && avg.every((r) => r.length === 24 && r.every(Number.isFinite)));
});

test('the half year of squares: up to today, or up to what lies before it', () => {
  const half = (by: By, at: string) => { const x = halfYear(spanOf(by, at, TODAY), TODAY); return [x.from, x.to]; };
  assert.deepEqual(half('week', TODAY), ['2026-06-29', TODAY]);
  assert.deepEqual(half('month', '2026-07-31'), ['2026-06-29', TODAY], 'still within it');
  assert.deepEqual(half('day', '2026-06-28'), ['2025-12-29', '2026-06-28']);
  assert.deepEqual(half('week', '2026-03-09'), ['2025-09-15', '2026-03-15']);
  assert.deepEqual(half('year', TODAY), ['2026-06-29', TODAY]);
  assert.deepEqual(half('year', '2025-01-01'), ['2025-07-07', '2025-12-31']);
});

test('what a page needs to be read, never from before the first day', () => {
  const need = (by: By, date: string | null, first: string | null, more = {}) => { const n = needs({ ...START, by, date, ...more }, first, TODAY); return [n.sums?.join(' '), ...n.whole]; };
  // A day comes from itself and the one before; the first one has none to compare with, nor does one whose first day is not known yet.
  assert.deepEqual(need('day', null, null), [undefined, TODAY, '2026-12-24']);
  assert.deepEqual(need('day', '2026-12-20', '2026-12-18'), [undefined, '2026-12-20', '2026-12-19']);
  assert.deepEqual(need('day', '2026-12-19', '2026-12-18'), [undefined, '2026-12-19'], 'the first day was not recorded from its beginning');
  // The squares reach furthest back. Today and the same day a week before are cut at this moment.
  assert.deepEqual(need('week', null, null), [`2026-06-29 ${TODAY}`, TODAY, '2026-12-18']);
  assert.deepEqual(need('week', '2026-12-14', null), [`2026-06-29 ${TODAY}`]);
  assert.deepEqual(need('week', '2026-03-09', null), ['2025-09-15 2026-03-15'], 'up to a week that lies before them');
  assert.deepEqual(need('month', null, null), [`2026-06-29 ${TODAY}`, TODAY, '2026-11-25']);
  assert.deepEqual(need('year', null, null), [`2025-01-01 ${TODAY}`, TODAY, '2025-12-25']);
  assert.deepEqual(need('year', null, '2026-02-02'), [`2026-02-02 ${TODAY}`, TODAY], 'last year was not recorded');
  // The page of an app has squares by the day too.
  assert.deepEqual(need('day', null, null, { page: 'app', app: 'app:Editor' }), [`2026-06-29 ${TODAY}`, TODAY, '2026-12-24']);
  // To say when something was used, the week's own days are needed whole.
  assert.deepEqual(need('week', '2026-12-14', '2026-12-17', { app: 'app:Editor' }), [`2026-12-17 ${TODAY}`, '2026-12-17', '2026-12-18', '2026-12-19', '2026-12-20']);
  assert.equal(need('month', null, null, { cat: 'work' }).length, 3);
  // Recording began this week: there is no week before to compare with.
  assert.deepEqual(need('week', null, '2026-12-22'), [`2026-12-22 ${TODAY}`, TODAY]);
  assert.deepEqual(need('week', null, '2026-12-14'), [`2026-12-14 ${TODAY}`, TODAY, '2026-12-18']);
});
