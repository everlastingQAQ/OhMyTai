// What a row of 时间轴 stands for when it is corrected (src/data/edits.ts): the
// stretches sent to the background, for rows as the page makes them. New York
// puts its clocks forward on 8 March 2026 and back on 1 November.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { parseSnapshot } from '../src/data/contract.ts';
import { clip, correctionsView, groups, moved, onDay, pieces, placed, secondsIn, takenBy, takenParts, touched, usesOf, type Correction, type Span } from '../src/data/edits.ts';
import { buildDay, type DayModel } from '../src/data/model.ts';
import { stretches } from '../src/data/stretch.ts';
import { v2Day, type Seg } from '../src/demo/v2.ts';

const at = (h: number, m = 0, s = 0) => h * 3600 + m * 60 + s;
/** A use from one wall time to another, to the half minute. */
const use = (from: number, to: number, app: string, cat = 'work', domain?: string): Seg => ({ s: from / 60, e: to / 60, r: 6, t: { app, cat, ...(domain ? { domain } : {}) } });
const day = (segs: Seg[], date = '2026-12-17', zone = 'Asia/Shanghai', now = Number.MAX_SAFE_INTEGER): DayModel =>
  buildDay(parseSnapshot(v2Day(zone, date, segs, now), date, { v2: true }), now);

/** The rows of a day, the first one first, each as the uses it shows. `only` is a picked category. */
function rows(d: DayModel, only?: string): Span[][] {
  const own = d.snapshot.timeline.filter((x) => !only || x.category === only);
  return stretches(own).map((s) => usesOf(own, s).map((x): Span => [x.start.t, x.end.t]));
}
/** A span as seconds after the first moment of the day. */
const since = (d: DayModel, spans: readonly Span[]) => spans.map(([a, b]) => [a - d.snapshot.zone![0]!.start, b - d.snapshot.zone![0]!.start]);
const ofRows = (d: DayModel, only?: string) => rows(d, only).map((uses) => since(d, pieces(d, uses)));

test('a row with pauses and brief visits in it is one stretch, to the second, and the pauses stay what they are', () => {
  const d = day([use(at(9), at(9, 10), 'Editor'), use(at(9, 12), at(9, 13), 'Chat', 'talk'), use(at(9, 13), at(9, 20, 30), 'Editor'), use(at(10), at(10, 30), 'Editor')]);
  assert.deepEqual(ofRows(d), [[[at(9), at(9, 20, 30)]], [[at(10), at(10, 30)]]]);
  // What is counted of it is what the row shows: the two minutes between are not.
  assert.equal(secondsIn(rows(d)[0]!), at(0, 18, 30));
});

test('under a picked category, time of another between is left alone', () => {
  const d = day([use(at(9), at(9, 10), 'Editor'), use(at(9, 10), at(9, 12), 'Chat', 'talk'), use(at(9, 12), at(9, 20), 'Editor'), use(at(9, 21), at(9, 30), 'Editor')]);
  assert.deepEqual(ofRows(d, 'work'), [[[at(9), at(9, 10)], [at(9, 12), at(9, 30)]]]);
  assert.deepEqual(ofRows(d), [[[at(9), at(9, 30)]]]);
});

test('websites and merged names on a row go with it', () => {
  const d = day([use(at(9), at(9, 10), 'Browser', 'work', 'one.example'), use(at(9, 10), at(9, 12), 'Browser', 'work', 'two.example'), use(at(9, 12), at(9, 20), 'Browser')]);
  assert.deepEqual(ofRows(d), [[[at(9), at(9, 20)]]]);
  // The background names every use of merged apps by the one they are.
  const merged = day([use(at(9), at(9, 10), '聊天'), use(at(9, 11), at(9, 20), '聊天')]);
  assert.deepEqual(ofRows(merged), [[[at(9), at(9, 20)]]]);
});

test('a row that ends or begins at midnight ends or begins with the day', () => {
  const segs = [use(at(0), at(0, 20), 'Editor'), use(at(23, 40), at(24), 'Chat', 'talk')];
  const d = day(segs), next = day(segs, '2026-12-18');
  assert.deepEqual(ofRows(d), [[[0, at(0, 20)]], [[at(23, 40), at(24)]]]);
  const [, late] = rows(d), [start, end] = pieces(d, late!)[0]!;
  assert.equal(end, next.snapshot.zone![0]!.start);
  const c: Correction = { id: 1, start, end, app: '', name: '', made: end + 1 };
  assert.equal(onDay(d, [c]).length, 1);
  assert.equal(onDay(next, [c]).length, 0, 'not a second of it is in the next day');
});

test('on the days the clocks change, a row is the time that passed', () => {
  // 01:30 to 03:30 by the clock: one hour in spring, three in autumn.
  for (const [date, passed] of [['2026-03-08', at(1)], ['2026-11-01', at(3)]] as const) {
    const d = day([use(at(1, 30), at(3, 30), 'Editor')], date, 'America/New_York');
    const [uses] = rows(d), out = pieces(d, uses!);
    assert.equal(out.length, 1, date);
    assert.equal(secondsIn(out), passed, date);
    assert.equal(secondsIn(uses!), passed, date);
  }
});

test('time that is not of this day is not joined over', () => {
  const zone = [{ start: 1000, end: 2000, offset: 0 }, { start: 5000, end: 6000, offset: 0 }];
  const d = { snapshot: { timeline: [], zone } } as unknown as DayModel;
  assert.deepEqual(pieces(d, [[1500, 2000], [5000, 5500]]), [[1500, 2000], [5000, 5500]]);
  assert.deepEqual(pieces(d, [[1500, 1600], [1700, 2000]]), [[1500, 2000]]);
});

test('the running row reaches the last second shown and no further', () => {
  const zoneStart = day([]).snapshot.zone![0]!.start, now = zoneStart + at(9, 25, 7);
  const d = day([use(at(9), at(9, 10), 'Editor'), use(at(9, 12), at(9, 40), 'Editor')], '2026-12-17', 'Asia/Shanghai', now);
  const [uses] = rows(d), out = pieces(d, uses!);
  assert.equal(out.length, 1);
  assert.ok(out[0]![1] <= now, 'not beyond the present');
  assert.equal(out[0]![1], uses!.at(-1)![1]);
});

test('a part is what of the row lies between its two ends', () => {
  const uses: Span[] = [[100, 200], [260, 400]];
  assert.deepEqual(clip(uses, 150, 300), [[150, 200], [260, 300]]);
  assert.deepEqual(clip(uses, 200, 260), [], 'a pause holds nothing');
  // A long row moves by whole minutes, a short one by seconds; an end of the row is a place too.
  assert.equal(moved(605, 2000, 605, 1), 660);
  assert.equal(moved(605, 2000, 660, -1), 605);
  assert.equal(moved(605, 2000, 1980, 10), 2000);
  assert.equal(moved(5, 50, 10, 1), 11);
  assert.equal(placed(605, 2000, 0.5), 1320);
  assert.equal(placed(605, 2000, -1), 605);
  assert.equal(placed(605, 2000, 2), 2000);
  assert.equal(placed(5, 50, 0.5), 28);
});

/** A day as the host brings it, with what was taken out of it. */
const cutDay = (segs: Seg[], taken: [from: number, to: number, was: string][]): DayModel => {
  const d = day(segs), from = d.snapshot.zone![0]!.start;
  return { ...d, snapshot: { ...d.snapshot, corrections: { rev: 1, taken: taken.map(([a, b, was], i) => ({ id: i + 1, start: from + a, end: from + b, was })) } } };
};

test('a row is not joined over time that was taken out of it, so a change does not bring it back', () => {
  // 09:00 to 09:30, with 09:02 to 09:06 deleted: it is no longer counted.
  const d = cutDay([use(at(9), at(9, 2), 'Editor'), use(at(9, 6), at(9, 30), 'Editor')], [[at(9, 2), at(9, 6), 'Editor']]);
  assert.deepEqual(ofRows(d), [[[at(9), at(9, 2)], [at(9, 6), at(9, 30)]]]);
  // A part across it, too; what lay on one side of it stays one.
  const from = d.snapshot.zone![0]!.start, part = clip(rows(d)[0]!, from + at(9, 1), from + at(9, 8));
  assert.deepEqual(since(d, pieces(d, part)), [[at(9, 1), at(9, 2)], [at(9, 6), at(9, 8)]]);
  assert.equal(secondsIn(pieces(d, part)), secondsIn(part));
  // Taken out elsewhere joins nothing and parts nothing.
  const other = cutDay([use(at(9), at(9, 2), 'Editor'), use(at(9, 3), at(9, 30), 'Editor')], [[at(8), at(9), 'Editor'], [at(10), at(11), 'Editor']]);
  assert.deepEqual(ofRows(other), [[[at(9), at(9, 30)]]]);
});

test('a row is marked for time given to it, and for time taken out of it, not for a neighbour taken out', () => {
  const given: Correction = { id: 1, start: 0, end: 0, app: 'editor.exe', name: 'Editor', made: 9000 };
  const marked = (segs: Seg[], taken: [number, number, string][] = [], give?: [number, number]) => {
    const d = cutDay(segs, taken), from = d.snapshot.zone![0]!.start;
    return rows(d).map((uses) => touched(d, uses, ['Editor'], give ? [{ ...given, start: from + give[0], end: from + give[1] }] : []));
  };
  const row = [use(at(9), at(9, 10), 'Editor')];
  assert.deepEqual(marked(row, [], [at(9, 5), at(9, 6)]), [true]);
  assert.deepEqual(marked(row, [], [at(9, 10), at(9, 20)]), [false]);
  // Taken out at its end or its start.
  assert.deepEqual(marked(row, [[at(9, 10), at(9, 12), 'Editor']]), [true]);
  assert.deepEqual(marked(row, [[at(8, 58), at(9), 'Editor']]), [true]);
  assert.deepEqual(marked(row, [[at(9, 10), at(9, 12), 'Chat']]), [false], 'the neighbour was another app’s');
  assert.deepEqual(marked(row, [[at(9, 11), at(9, 12), 'Editor']]), [false], 'and this is not next to it');
  assert.deepEqual(marked(row, [[at(9, 10), at(9, 12), '']]), [false], 'nothing counted was taken');
  // Another app's visit, taken out of the middle of the row: it was this row's.
  const around = [use(at(9), at(9, 14), 'Editor'), use(at(9, 16), at(9, 30), 'Editor')];
  assert.deepEqual(marked(around, [[at(9, 14), at(9, 16), 'Chat']]), [true]);
});

test('what was made together is one change, the latest time of the day first', () => {
  const one = (id: number, start: number, made: number, app = ''): Correction => ({ id, start, end: start + 10, app, name: app, made });
  const list = [one(1, 100, 7), one(2, 300, 7), one(3, 200, 8, 'chat.exe')];
  assert.deepEqual(groups(list).map((g) => [g.entries.map((c) => c.id), g.start, g.end]), [[[1, 2], 100, 310], [[3], 200, 210]]);
  const d = { snapshot: { zone: [{ start: 0, end: 1000, offset: 0 }] } } as unknown as DayModel;
  assert.deepEqual(onDay(d, [...list, one(4, 2000, 9)]).map((g) => g.entries[0]!.id), [3, 1]);
});

test('a change that took time out is told with the app that had most of it, where the day says', () => {
  const one = (id: number, start: number): Correction => ({ id, start, end: start + 100, app: '', name: '', made: 7 });
  const [g] = groups([one(1, 100), one(2, 300)]);
  assert.equal(takenBy(g!, [{ id: 1, start: 100, end: 130, was: 'Chat' }, { id: 2, start: 300, end: 400, was: 'Editor' }, { id: 3, start: 500, end: 900, was: 'Mail' }]), 'Editor');
  assert.equal(takenBy(g!, []), '');
});

test('an answer that does not add up is not taken', () => {
  const good = { id: 1, start: 10, end: 20, app: '', name: '', made: 30 };
  assert.deepEqual(correctionsView({ rev: 2, state: '', corrections: [good] }), { rev: 2, state: '', corrections: [good] });
  for (const bad of [null, {}, { rev: 2, state: '', corrections: [{ ...good, end: 10 }] }, { rev: -1, state: '', corrections: [] }]) assert.throws(() => correctionsView(bad));
  assert.deepEqual(takenParts([{ id: 1, start: 10, end: 20, app: '', was: 'Editor' }, { id: 2, start: 30, end: 40, app: 'x', was: 'y' }, 7]), [{ id: 1, start: 10, end: 20, was: 'Editor' }]);
  // Where none of it had counted, the background names no app.
  assert.deepEqual(takenParts([{ id: 2, start: 30, end: 40, app: '' }]), [{ id: 2, start: 30, end: 40, was: '' }]);
  assert.deepEqual(takenParts(undefined), []);
});
