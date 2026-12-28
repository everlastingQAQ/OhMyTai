// A range of days picked by its first and last: what it spans, what comes before
// it, how it is cut into columns, and what a page of it reads and adds up.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { kinds } from '../src/data/categories.ts';
import { before, buckets, dates, lengthOf, listsTimes, rangeOf, shifted, spanOf, totalOf, unitOf } from '../src/data/stats.ts';
import type { DaySum } from '../src/data/sums.ts';
import { addDays } from '../src/data/time.ts';
import { halfYear, look, needs, spanAt } from '../src/ui/look.ts';
import { START, type UiState, type ViewCtx } from '../src/ui/state.ts';

const TODAY = '2026-12-25';
const range = (from: string, to: string, today = TODAY) => rangeOf(from, to, today);
const was = (from: string, to: string, today = TODAY) => { const b = before(range(from, to, today)); return [b.from, b.to, b.cut]; };
const columns = (from: string, to: string) => buckets(range(from, to), TODAY).map((b) => [b.from, b.to, b.whole]);

test('a range runs from its first through its last day; of one day it is that day', () => {
  assert.deepEqual(range('2026-12-10', '2026-12-24'), { by: 'range', from: '2026-12-10', to: '2026-12-24', end: '2026-12-24', now: false });
  assert.deepEqual(range('2026-12-10', TODAY), { by: 'range', from: '2026-12-10', to: TODAY, end: TODAY, now: true });
  for (const d of ['2026-12-01', TODAY]) assert.deepEqual(range(d, d), spanOf('day', d, TODAY));
  assert.deepEqual([lengthOf(range('2024-02-28', '2024-03-01')), lengthOf(range('2026-02-28', '2026-03-01')), lengthOf(range('2025-12-30', '2026-01-02')), lengthOf(range('2024-01-01', '2026-12-31'))], [3, 2, 4, 1096]);
});

test('the one before is as long, and cut like any while this one runs', () => {
  assert.deepEqual(was('2026-12-10', '2026-12-19'), ['2026-11-30', '2026-12-09', false]);
  assert.deepEqual(was('2026-12-16', TODAY), ['2026-12-06', '2026-12-15', true], 'today is not over: the same place in the range before');
  assert.deepEqual(was('2026-12-16', '2026-12-24'), ['2026-12-07', '2026-12-15', false]);
  assert.deepEqual(was(TODAY, TODAY), ['2026-12-24', '2026-12-24', true]);
  assert.deepEqual(was('2024-03-01', '2024-03-01'), ['2024-02-29', '2024-02-29', false]);
  assert.deepEqual(was('2024-03-01', '2024-03-03'), ['2024-02-27', '2024-02-29', false], 'a leap day is a day like any');
  assert.deepEqual(was('2026-01-01', '2026-01-10'), ['2025-12-22', '2025-12-31', false]);
  assert.deepEqual(was('2025-01-01', '2025-12-31'), ['2024-01-02', '2024-12-31', false], '365 days, though the year before had 366');
  // Every one of them: as long, and right up against it.
  for (let n = 2; n <= 800; n += 7) {
    const s = range('2026-03-05', addDays('2026-03-05', n - 1), '2029-01-01'), b = before(s);
    assert.deepEqual([lengthOf(b), addDays(b.to, 1)], [n, s.from]);
  }
});

test('an arrow goes on by the length of the range, and stops at what is recorded and at today', () => {
  const go = (from: string, to: string, n: 1 | -1, first: string | null = '2026-01-01') => shifted(from, to, n, first, TODAY);
  assert.deepEqual(go('2026-12-10', '2026-12-14', -1), ['2026-12-05', '2026-12-09']);
  assert.deepEqual(go('2026-12-05', '2026-12-09', 1), ['2026-12-10', '2026-12-14']);
  assert.deepEqual(go('2026-12-10', '2026-12-19', 1), ['2026-12-16', TODAY], 'as long still, ending today');
  assert.deepEqual(go('2026-01-04', '2026-01-13', -1), ['2026-01-01', '2026-01-10'], 'as long still, beginning where the records do');
  assert.deepEqual([go('2026-12-16', TODAY, 1), go('2026-01-01', '2026-01-10', -1)], [null, null]);
  assert.deepEqual(go('2026-12-22', TODAY, -1, '2026-12-20'), ['2026-12-20', '2026-12-23']);
  assert.deepEqual(go('2026-01-04', '2026-01-13', -1, null), ['2025-12-25', '2026-01-03']);
});

test('columns: days while few, then weeks, months and years, the ends said to be part', () => {
  const unit = (from: string, n: number) => unitOf(range(from, addDays(from, n - 1)));
  assert.deepEqual([2, 45, 46, 182, 183].map((n) => unit('2024-01-01', n)), ['day', 'day', 'week', 'week', 'month']);
  assert.equal(unitOf(range('2022-01-01', '2026-12-31')), 'month');
  assert.equal(unitOf(range('2021-12-31', '2026-12-31')), 'year', 'more than 60 months');
  assert.deepEqual(columns('2026-12-24', '2026-12-25'), [['2026-12-24', '2026-12-24', true], ['2026-12-25', '2026-12-25', true]]);
  const weeks = columns('2026-10-07', '2026-12-25');
  assert.deepEqual([weeks[0], weeks[1], weeks.at(-1)], [['2026-10-07', '2026-10-11', false], ['2026-10-12', '2026-10-18', true], ['2026-12-21', '2026-12-25', false]]);
  const months = columns('2024-02-29', '2025-01-31');
  assert.deepEqual([months[0], months[1], months.at(-1), months.length], [['2024-02-29', '2024-02-29', false], ['2024-03-01', '2024-03-31', true], ['2025-01-01', '2025-01-31', true], 12]);
  assert.deepEqual(columns('2019-06-01', '2026-12-25').map((b) => b.slice(0, 2)).filter((_, i) => i < 2 || i === 7), [['2019-06-01', '2019-12-31'], ['2020-01-01', '2020-12-31'], ['2026-01-01', '2026-12-25']]);
  // Nothing left out, nothing twice.
  for (const [from, n] of [['2024-02-20', 30], ['2025-11-11', 120], ['2023-05-17', 900], ['2019-03-09', 2200]] as const) {
    const s = range(from, addDays(from, n - 1), '2030-01-01');
    assert.deepEqual(buckets(s, '2030-01-01').flatMap((b) => dates(b.from, b.to)), dates(s.from, s.to));
  }
  assert.deepEqual([7, 8].map((n) => listsTimes(range('2026-12-01', addDays('2026-12-01', n - 1)))), [true, false]);
});

const state = (from: string, to: string, more: Partial<UiState> = {}): UiState => ({ ...START, by: 'range', range: [from, to], ...more });

test('what a range has to be read: its sums and those before, and the day that is cut', () => {
  assert.equal(spanAt(state('2026-12-01', '2026-12-10'), TODAY).by, 'range');
  assert.equal(spanAt({ ...START, by: 'range' }, TODAY).by, 'day', 'none picked yet');
  const whole = (s: UiState, first = '2024-01-01') => needs(s, first, TODAY).whole.sort();
  assert.deepEqual(whole(state('2026-12-01', '2026-12-10')), []);
  assert.deepEqual(whole(state('2026-12-16', TODAY)), ['2026-12-15', TODAY]);
  assert.deepEqual(needs(state('2025-01-01', '2026-12-25'), '2023-01-01', TODAY).sums, ['2023-01-08', TODAY]);
  // The app of a short range has each stretch of it listed, which takes whole days.
  assert.deepEqual(whole(state('2026-12-01', '2026-12-03', { page: 'app', app: 'app:A' })), ['2026-12-01', '2026-12-02', '2026-12-03']);
  assert.deepEqual(whole(state('2026-12-01', '2026-12-10', { page: 'app', app: 'app:A' })), []);
  // A range that ends in this week draws no squares for days to come.
  assert.equal(halfYear(range('2024-01-01', '2026-12-23'), TODAY).to, TODAY);
  assert.equal(needs(state('2024-01-01', '2026-12-23'), '2024-01-01', TODAY).sums![1], TODAY);
});

const sum = (date: string): DaySum => {
  const seconds = (Number(date.slice(5, 7)) * 100 + Number(date.slice(8))) * 7;
  return { date, total: seconds, uses: [{ target: { key: 'app:A', kind: 'app', name: 'A' }, category: '', hour: 9, seconds }], runs: [] };
};
const ctx = (s: UiState, firstDate: string | null = '2025-11-01'): ViewCtx => ({
  state: s, today: TODAY, firstDate, connected: true, kinds: kinds([]), day: () => undefined, sum, sumsFailed: false, book: null, sites: null, opened: new Map(),
});

test('what it is compared with is what the range before would show', () => {
  for (const [from, to] of [['2026-12-01', '2026-12-10'], ['2026-03-01', '2026-03-31'], ['2025-12-29', '2026-01-04'], ['2026-01-01', '2026-06-30']] as const) {
    const l = look(ctx(state(from, to), '2025-01-01')), b = before(l.span), prior = look(ctx(state(b.from, b.to), '2025-01-01'));
    assert.equal(totalOf(l.days), dates(from, to).reduce((n, d) => n + sum(d).total, 0));
    assert.deepEqual(l.prev, prior.days, `${from} ${to}`);
    assert.equal(l.unrecorded, false);
  }
});

test('nothing fair before the first recorded day: no comparison, and it is known', () => {
  const at = (first: string) => { const l = look(ctx(state('2026-12-11', '2026-12-20'), first)); return [l.unrecorded, l.prev?.length ?? null]; };
  assert.deepEqual(at('2026-12-01'), [false, 10], 'the range before begins on the first day');
  assert.deepEqual(at('2026-12-02'), [true, null], 'it begins ahead of it');
  assert.deepEqual(at('2026-12-11'), [true, null]);
  assert.deepEqual(look(ctx(state('2026-12-01', '2026-12-10'), '2026-12-05')).days.map((d) => d.date), dates('2026-12-05', '2026-12-10'));
});
