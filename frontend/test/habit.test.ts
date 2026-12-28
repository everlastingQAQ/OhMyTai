// The numbers behind the two charts of the hours (src/data/habit.ts), against
// days counted by hand, and the shape of their curves (src/ui/curve.ts). The
// 21st of December 2026 is a Monday.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { hoursOfDay, usual } from '../src/data/habit.ts';
import { picker } from '../src/data/stats.ts';
import type { DaySum, Use } from '../src/data/sums.ts';
import { path, runs, spot } from '../src/ui/curve.ts';
import { needs } from '../src/ui/look.ts';
import { START } from '../src/ui/state.ts';

const TODAY = '2026-12-25';
const use = (key: string, category: string, hour: number, seconds: number): Use => ({ target: { key, kind: 'app', name: key.slice(4) }, category, hour, seconds });
const day = (date: string, uses: Use[] = []): DaySum => ({ date, total: uses.reduce((n, u) => n + u.seconds, 0), uses, runs: [] });
/** The hours that are not nothing. */
const some = (xs: readonly number[] | null) => xs && Object.fromEntries(xs.flatMap((v, h) => (v ? [[h, v]] : [])));

const DAYS = [
  day('2026-12-14', [use('app:Editor', 'work', 9, 900), use('app:Chat', 'talk', 9, 300)]),
  day('2026-12-15', [use('app:Editor', 'work', 9, 600), use('app:Chat', 'talk', 10, 300)]),
  day('2026-12-19', [use('app:Game', 'fun', 10, 900)]),
  day('2026-12-20'),
  day('2026-12-21', [use('app:Editor', 'work', 9, 600)]),
  day(TODAY, [use('app:Editor', 'work', 9, 3600)]),
];

test('a day by its hours: all of it, or what is picked', () => {
  assert.deepEqual(some(hoursOfDay(DAYS[0]!, null)), { 9: 1200 });
  assert.deepEqual(some(hoursOfDay(DAYS[1]!, picker('talk', null))), { 10: 300 });
  assert.deepEqual(some(hoursOfDay(DAYS[1]!, picker(null, 'app:Editor'))), { 9: 600 });
  assert.equal(hoursOfDay(DAYS[3]!, null).length, 24);
});

test('the average day: every day of its kind counts, used or not, and today does not', () => {
  const u = usual(DAYS, TODAY, null);
  // Monday the 14th, Tuesday the 15th and Monday the 21st; Saturday and Sunday.
  assert.deepEqual([some(u.weekdays), some(u.weekend)], [{ 9: 800, 10: 100 }, { 10: 450 }]);
  assert.deepEqual(u.days.map(some), [{ 9: 900 }, { 9: 600, 10: 300 }, null, null, null, { 10: 900 }, {}]);
  assert.deepEqual(some(usual(DAYS, TODAY, picker('work', null)).weekdays), { 9: 700 });
});

test('a kind of day that the span does not have is not there; a span of today only shows today', () => {
  assert.equal(usual(DAYS.slice(0, 2), TODAY, null).weekend, null);
  assert.equal(usual(DAYS.slice(2, 4), TODAY, null).weekdays, null);
  assert.deepEqual(some(usual(DAYS.slice(-1), TODAY, null).weekdays), { 9: 3600 });
  assert.deepEqual(some(usual([day('2026-12-22'), DAYS.at(-1)!], TODAY, null).weekdays), { 9: 1800 }, 'the other days tell nothing');
});

/** The curve as a browser draws it: what it says at many places. */
function walk(d: string): [hour: number, value: number][] {
  const n = [...d.matchAll(/-?\d+(\.\d+)?/g)].map((m) => Number(m[0])), out: [number, number][] = [];
  for (let at = [n[0]!, n[1]!], i = 2; i < n.length; i += 6) {
    const [ax, ay, bx, by, x, y] = n.slice(i, i + 6) as number[];
    for (let k = 0; k <= 200; k++) {
      const t = k / 200, mix = (p: number, q: number, r: number, s: number) => (1 - t) ** 3 * p + 3 * (1 - t) ** 2 * t * q + 3 * (1 - t) * t * t * r + t ** 3 * s;
      out.push([mix(at[0]!, ax!, bx!, x!), mix(at[1]!, ay!, by!, y!)]);
    }
    at = [x!, y!];
  }
  return out;
}

test('a curve lies on the ground over every hour without use, and never goes past the values it has', () => {
  let seed = 11;
  const next = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
  for (let round = 0; round < 40; round++) {
    const values = Array.from({ length: 24 }, () => (next() < 0.45 ? 0 : Math.round(next() * 3600))), most = Math.max(...values);
    const drawn = runs(values).flatMap((r) => walk(path(r, (h) => h, (v) => v)));
    for (const [x, v] of drawn) {
      assert.ok(v >= -0.01 && v <= most + 0.01, `${v} of at most ${most}`);
      const hour = Math.floor(x);
      // Inside an hour without use nothing is drawn at all.
      if (Math.abs(x - Math.round(x)) > 0.02 && !values[hour]) assert.fail(`${v} at ${x} in an hour without use`);
      if (values[hour]) assert.ok(v <= Math.max(values[hour]!, values[hour - 1] ?? 0, values[hour + 1] ?? 0) + 0.01);
    }
    // At the middle of each hour it says exactly what the hour has.
    for (let h = 0; h < 24; h++) if (values[h]) assert.ok(drawn.some(([x, v]) => Math.abs(x - h - 0.5) < 0.01 && Math.abs(v - values[h]!) < 1), `hour ${h}`);
  }
});

test('one hour alone is a hill within that hour; use up to midnight ends level', () => {
  const at = (hours: Record<number, number>) => runs(Array.from({ length: 24 }, (_, h) => hours[h] ?? 0));
  assert.deepEqual(at({ 9: 60 }), [[[9, 0], [9.5, 60], [10, 0]]]);
  assert.deepEqual(at({ 0: 5, 1: 7, 23: 9 }), [[[0, 5], [0.5, 5], [1.5, 7], [2, 0]], [[23, 0], [23.5, 9], [24, 9]]]);
  assert.deepEqual(at({}), []);
});

test('the name of a curve stands over it, clear of the other one', () => {
  const hump = (peak: number, high: number) => Array.from({ length: 24 }, (_, h) => Math.max(0, high - Math.abs(h - peak) * (high / 5)));
  const own = hump(10, 30), other = hump(20, 20), at = spot(own, other, null, 50, 4, 7);
  assert.ok(Math.abs(at.hour - 10.5) <= 1.5 && at.value >= 30 && at.value + 7 <= 50, JSON.stringify(at));
  const second = spot(other, own, at, 50, 3, 7);
  assert.ok(Math.abs(second.hour - at.hour) >= 3 && second.value >= Math.max(...other.slice(Math.floor(second.hour - 1.5), Math.ceil(second.hour + 1.5))), JSON.stringify(second));
});

test('a few days looked at with something picked out are read whole, for when each stretch was', () => {
  const need = (more: object) => needs({ ...START, by: 'range', range: ['2026-12-16', '2026-12-19'], ...more }, '2026-12-01', TODAY).whole;
  assert.deepEqual(need({}), []);
  for (const more of [{ cat: 'work' }, { page: 'app', app: 'app:Editor' }]) assert.deepEqual(need(more), ['2026-12-16', '2026-12-17', '2026-12-18', '2026-12-19']);
});
