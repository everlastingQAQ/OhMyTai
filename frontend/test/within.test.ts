// The window within a day (src/data/within.ts) and the pieces shown in it,
// against every second counted one by one. New York puts its clocks forward on
// 8 March 2026 and back on 1 November.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { parseSnapshot } from '../src/data/contract.ts';
import { buildDay, type DayModel } from '../src/data/model.ts';
import { visits } from '../src/data/stretch.ts';
import { daySum } from '../src/data/sums.ts';
import { along, axisOf, clockSpans, cut, hourWithin, lengthOfSpans, pickedHour, place, stepped, swept, zoomOn, type Within } from '../src/data/within.ts';
import { v2Day, type Seg } from '../src/demo/v2.ts';

const at = (h: number, m = 0, s = 0) => h * 3600 + m * 60 + s;
/** A use from one wall time to another, to the half minute. */
const use = (from: number, to: number, app: string, cat = 'work'): Seg => ({ s: from / 60, e: to / 60, r: 6, t: { app, cat } });
const day = (zone: string, date: string, segs: Seg[]): DayModel =>
  buildDay(parseSnapshot(v2Day(zone, date, segs, Number.MAX_SAFE_INTEGER), date, { v2: true }), Number.MAX_SAFE_INTEGER);

const SEGS = [use(at(0, 10), at(0, 50), 'Editor'), use(at(0, 50), at(1, 30, 30), 'Chat', 'talk'), use(at(1, 45), at(3, 20), 'Editor'), use(at(9), at(9, 40, 30), 'Editor'),
  use(at(9, 42), at(9, 50), 'Editor'), use(at(9, 50), at(9, 50, 30), 'Chat', 'talk'), use(at(9, 51), at(10, 30), 'Editor'), use(at(23, 30), at(24), 'Chat', 'talk')];
const DAYS = [day('Asia/Shanghai', '2026-12-17', SEGS), day('America/New_York', '2026-03-08', SEGS), day('America/New_York', '2026-11-01', SEGS)];

/** Every second of use whose clock reading lies in the window. */
function counted(d: DayModel, w: Within): number {
  let n = 0;
  for (const x of d.snapshot.timeline) for (let t = x.start.t; t < x.end.t; t += 30) {
    const { wall, date } = d.at(t);
    if (date === d.date && wall >= w.from && wall < w.to) n += 30;
  }
  return n;
}
const total = (xs: readonly { start: { t: number }; end: { t: number } }[]) => xs.reduce((n, x) => n + x.end.t - x.start.t, 0);

test('what a window holds is the day’s use cut to it, to the second, also across a change of the clocks', () => {
  const windows = [[0, at(24)], [at(1), at(2)], [at(1), at(2, 30)], [at(2), at(3)], [at(0, 30), at(1, 15)], [at(9, 39), at(9, 52)], [at(9, 40, 30), at(9, 45)], [at(23), at(24)], [at(12), at(13)]];
  for (const d of DAYS) for (const [from, to] of windows) {
    const w = { from: from!, to: to!, zoomed: true }, pieces = cut(d, d.snapshot.timeline, w);
    assert.equal(total(pieces), counted(d, w), `${d.date} ${from}-${to}`);
    // The ranking adds up the same pieces.
    assert.equal(daySum({ ...d, snapshot: { ...d.snapshot, timeline: pieces } }).total, total(pieces));
  }
  // The night the clocks go back has the hour from one twice; the one they go forward lacks the hour from two.
  const [, spring, autumn] = DAYS, long = (d: DayModel, from: number, to: number) => lengthOfSpans(clockSpans(d, { from, to, zoomed: true }));
  assert.deepEqual([long(autumn!, at(1), at(2)), long(autumn!, 0, at(24))], [7200, at(25)]);
  assert.deepEqual([long(spring!, at(2), at(3)), long(spring!, at(1), at(4)), long(spring!, 0, at(24))], [0, 7200, at(23)]);
});

test('a picked hour holds what its column does', () => {
  for (const d of DAYS) {
    const sum = daySum(d);
    for (let hour = 0; hour < 24; hour++) {
      assert.equal(total(cut(d, d.snapshot.timeline, hourWithin(hour))), sum.uses.filter((u) => u.hour === hour).reduce((n, u) => n + u.seconds, 0), `${d.date} ${hour}`);
    }
  }
  assert.deepEqual([pickedHour(hourWithin(9)), pickedHour(zoomOn(at(9), at(10), 0)), pickedHour(null)], [9, null, null]);
});

test('along the axis of a window lie its seconds in order, and a place on it reads as the clock did', () => {
  const autumn = DAYS[2]!, spans = clockSpans(autumn, { from: at(1), to: at(2, 30), zoomed: true });
  assert.equal(axisOf(spans), `${at(1)}-${at(2)},${at(1)}-${at(2, 30)}`);
  assert.deepEqual([place(spans, spans[0]!.from - 1), place(spans, spans[0]!.from + 60), place(spans, spans[1]!.from + 60), place(spans, spans[1]!.to + 1)], [0, 60, 3660, 9000]);
  const read = (a: number, b: number) => swept(axisOf(spans), a / 9000, b / 9000).map(Math.round);
  assert.deepEqual(read(600, 1800), [at(1, 10), at(1, 30)]);
  assert.deepEqual(read(1800, 600), [at(1, 10), at(1, 30)], 'either way round');
  // Over the change the clock has been back: all it read in between.
  assert.deepEqual(read(3000, 4200), [at(1), at(2)]);
  assert.deepEqual(read(-100, 20000), [at(1), at(2, 30)]);
});

test('a stretch is whole minutes, five at least, between the first hour shown and midnight', () => {
  const is = (w: Within | null) => w && [w.from, w.to, w.zoomed];
  assert.deepEqual(is(zoomOn(at(9, 0, 29), at(8, 29, 40), 0)), [at(8, 30), at(9), true]);
  assert.deepEqual(is(zoomOn(at(12), at(12), 0)), [at(11, 58), at(12, 3), true]);
  assert.deepEqual(is(zoomOn(at(23, 59), at(24), 0)), [at(23, 55), at(24), true]);
  assert.deepEqual(is(zoomOn(at(6), at(6, 1), at(6))), [at(6), at(6, 5), true]);
  // Closer around the middle of what is shown, or around the picked hour; out again until it is all of the day.
  const half = stepped(null, 1, at(6))!;
  assert.deepEqual(is(half), [at(10, 30), at(19, 30), true]);
  assert.deepEqual(is(stepped(hourWithin(9), 1, at(6))), [at(6), at(15), true]);
  assert.deepEqual(is(stepped(half, -1, at(6))), null);
  assert.deepEqual([stepped(null, -1, 0), stepped(hourWithin(9), -1, 0)], [null, null]);
  let w = half;
  for (let i = 0; i < 12; i++) w = stepped(w, 1, at(6))!;
  assert.equal(w.to - w.from, 300);
  // A quarter of the width at a time, and not past the ends.
  assert.deepEqual(is(along(half, -1, at(6))), [at(8, 15), at(17, 15), true]);
  assert.deepEqual(is(along(zoomOn(at(6), at(10), at(6)), -1, at(6))), [at(6), at(10), true]);
  assert.deepEqual(is(along(zoomOn(at(22), at(24), 0), 1, 0)), [at(22), at(24), true]);
});

test('neighbouring uses of one app are one visit unless a pause parts them; what is brief stays its own', () => {
  const d = DAYS[0]!, told = visits(cut(d, d.snapshot.timeline, zoomOn(at(9), at(11), 0))).map((v) => [v[0]!.own.merged.name, v.length, total(v)]);
  // A minute and a half from 9:40 is no pause; half a minute of chat is still a visit, and 30 seconds after it the editor is back.
  assert.deepEqual(told, [['Editor', 2, at(0, 48, 30)], ['Chat', 1, 30], ['Editor', 1, at(0, 39)]]);
  const apart = day('Asia/Shanghai', '2026-12-17', [use(at(9), at(9, 10), 'Editor'), use(at(9, 15), at(9, 20), 'Editor')]);
  assert.equal(visits(apart.snapshot.timeline).length, 2);
});
