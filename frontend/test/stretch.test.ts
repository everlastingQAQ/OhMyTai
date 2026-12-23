import assert from 'node:assert/strict';
import { test } from 'node:test';
import { parseSnapshot, Reason } from '../src/data/contract.ts';
import { buildDay } from '../src/data/model.ts';
import { stretches } from '../src/data/stretch.ts';
import { daySum } from '../src/data/sums.ts';
import { addDays, clockLabel } from '../src/data/time.ts';
import { demoSegments, snapshotFrom } from '../src/demo/synthetic.ts';

const D = '2026-12-22';
/** The sample days are written in the viewer's zone. */
const at = (date: string, hhmm: string) => new Date(`${date}T${hhmm}:00`).getTime() / 1000;
/** "09:00 Editor 40" lines: start, app (or !reason) and minutes. */
function day(lines: string) {
  const segs = lines.trim().split('\n').map((l) => {
    const [t, what, n] = l.trim().split(/\s+/) as [string, string, string];
    const [h, m] = t.split(':').map(Number) as [number, number];
    const s = h * 60 + m;
    return what[0] === '!' ? { s, e: s + Number(n), r: Number(what.slice(1)) } : { s, e: s + Number(n), r: Reason.Active, t: { app: what, cat: 'work' } };
  });
  return buildDay(parseSnapshot(snapshotFrom(D, segs, at(D, '23:59')), D), at(D, '23:59'));
}
const show = (lines: string) => stretches(day(lines).snapshot.timeline)
  .map((s) => `${clockLabel(s.start, D)}-${clockLabel(s.end, D)} ${s.parts.map((p) => `${p.name}:${p.seconds / 60}`).join('+')}`);

test('a visit shorter than five minutes joins the stretch around it', () => {
  assert.deepEqual(show(`
    09:00 Editor 10
    09:10 Chat 1
    09:11 Editor 20
    09:31 Chat 6
    09:37 Mail 2
    09:39 Browser 30`), ['09:00-09:31 Editor:30+Chat:1', '09:31-09:37 Chat:6', '09:37-10:09 Browser:30+Mail:2']);
});

test('quick switching back and forth is one stretch, what took longest first', () => {
  assert.deepEqual(show(`
    09:00 Chat 1
    09:01 Editor 2
    09:03 Chat 1
    09:04 Editor 3
    09:07 Chat 2
    09:09 Editor 2`), ['09:00-09:11 Editor:7+Chat:4']);
});

test('a short pause inside a use neither splits it nor counts; one of five minutes ends it', () => {
  assert.deepEqual(show(`
    09:00 Editor 20
    09:20 !2 4
    09:24 Editor 20
    09:44 !2 5
    09:49 Editor 3
    11:08 !5 2
    11:10 Chat 3`), ['09:00-09:44 Editor:40', '09:49-09:52 Editor:3', '11:10-11:13 Chat:3']);
  assert.deepEqual(show('09:00 !5 300'), []);
});

test('every counted second is in exactly one stretch, in order, on every sample day', () => {
  const now = at(D, '23:59');
  for (let back = 0, seen = 0; back < 14 || assert.ok(seen > 7); back++) {
    const date = addDays(D, -back), segs = demoSegments(date, D);
    if (!segs) continue;
    seen++;
    const m = buildDay(parseSnapshot(snapshotFrom(date, segs, now), date), now), list = stretches(m.snapshot.timeline);
    assert.equal(list.reduce((a, s) => a + s.seconds, 0), m.snapshot.total);
    for (const s of list) assert.equal(s.parts.reduce((a, p) => a + p.seconds, 0), s.seconds);
    // The pauses are those of the sums, whatever was used in between.
    const runs = list.filter((s, i) => !i || s.start.t - list[i - 1]!.end.t >= 300).map((s) => s.start.wall);
    assert.deepEqual(runs, daySum(m).runs.map((r) => r.start));
    for (let i = 1; i < list.length; i++) {
      const a = list[i - 1]!, b = list[i]!;
      assert.ok(b.start.t >= a.end.t);
      if (a.end.t === b.start.t) assert.notEqual(a.parts[0]!.key, b.parts[0]!.key);
    }
  }
});
