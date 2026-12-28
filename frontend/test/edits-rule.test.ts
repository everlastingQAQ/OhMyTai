// The rule of correcting from a row, on random days and chains of changes: a
// change alters exactly the seconds the row showed, and its message says their
// time. The page's own row code runs over a small model of how the background
// lays corrections over the record (activity/correction); edits-e2e holds the
// same rule, with undo, against the real background.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { parseSnapshot, type Interval } from '../src/data/contract.ts';
import { clip, pieces, secondsIn, usesOf, type Span, type Taken } from '../src/data/edits.ts';
import { buildDay, type DayModel } from '../src/data/model.ts';
import { stretches } from '../src/data/stretch.ts';
import { cut } from '../src/data/within.ts';
import { v2Day, type Seg } from '../src/demo/v2.ts';

const DAYS = 150, CHANGES = 14;
const APPS = [['A', 'work'], ['B', 'work'], ['C', 'talk'], ['D', 'study']] as const;
/** Days with an ordinary night, with midnight in use, and with the clocks put forward and back. */
const SCENES = [
  ['Asia/Shanghai', '2026-12-17', 9 * 60], ['Asia/Shanghai', '2026-12-17', 0],
  ['America/New_York', '2026-03-08', 60], ['America/New_York', '2026-11-01', 0],
] as const;
type Scene = (typeof SCENES)[number];

let seed = 7;
const random = () => {
  seed = (seed + 0x6d2b79f5) >>> 0;
  let t = seed;
  t = Math.imul(t ^ (t >>> 15), t | 1);
  t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
};
const int = (a: number, b: number) => a + Math.floor(random() * (b - a + 1));
const one = <T>(all: readonly T[]) => all[int(0, all.length - 1)]!;

/** Some hours of switching between a few apps, in quarter minutes: brief visits, long stays, gaps. */
function recorded(zone: string, date: string, from: number): DayModel {
  const segs: Seg[] = [];
  let at = from * 4, app = one(APPS);
  const end = at + int(240, 960);
  while (at < end) {
    const r = random(), length = r < 0.5 ? int(1, 4) : r < 0.8 ? int(4, 30) : int(20, 120);
    if (random() < 0.55) app = one(APPS);
    if (random() > 0.1) segs.push({ s: at / 4, e: (at + length) / 4, r: 6, t: { app: app[0], cat: app[1] } });
    at += length;
  }
  return buildDay(parseSnapshot(v2Day(zone, date, segs, Number.MAX_SAFE_INTEGER), date, { v2: true }), Number.MAX_SAFE_INTEGER);
}

/** One stretch of one change; `app` "" takes the time out. A later `id` wins. */
interface Made { id: number; start: number; end: number; app: string; made: number }

/** The day as these corrections leave it. */
function corrected(base: DayModel, list: readonly Made[]): DayModel {
  const edges = [...new Set(list.flatMap((c) => [c.start, c.end]))].sort((a, b) => a - b);
  const inForce = (t: number) => list.reduce<Made | null>((last, c) => (c.start <= t && t < c.end && (!last || c.id > last.id) ? c : last), null);
  const all = base.snapshot.timeline, byName = new Map(all.map((x) => [x.own.app.name, x]));
  const timeline: Interval[] = all.flatMap((x) => {
    const ends = [x.start.t, ...edges.filter((t) => t > x.start.t && t < x.end.t), x.end.t];
    return ends.slice(0, -1).flatMap((from, i): Interval[] => {
      const c = inForce(from), span = { start: base.at(from), end: base.at(ends[i + 1]!) };
      if (!c || c.app === x.own.app.name) return [{ ...x, ...span }];
      const to = byName.get(c.app);
      return to ? [{ ...to, ...span }] : [];
    });
  });
  const taken: Taken[] = [];
  edges.slice(0, -1).forEach((from, i) => {
    const c = inForce(from), last = taken[taken.length - 1];
    if (!c || c.app) return;
    if (last && last.id === c.id && last.end === from) last.end = edges[i + 1]!;
    else taken.push({ id: c.id, start: from, end: edges[i + 1]!, was: '' });
  });
  for (const t of taken) {
    const seconds = new Map<string, number>();
    for (const x of all) {
      const n = Math.min(t.end, x.end.t) - Math.max(t.start, x.start.t);
      if (n > 0) seconds.set(x.own.app.name, (seconds.get(x.own.app.name) ?? 0) + n);
    }
    t.was = [...seconds].reduce((most, x) => (x[1] > most[1] ? x : most), ['', 0])[0];
  }
  return { ...base, snapshot: { ...base.snapshot, timeline, corrections: { rev: 1, taken } } };
}

/** Every counted second of the day and whose it is. */
function seconds(day: DayModel): Map<number, string> {
  const out = new Map<number, string>();
  for (const x of day.snapshot.timeline) for (let t = x.start.t; t < x.end.t; t++) out.set(t, x.own.app.name);
  return out;
}

test('random days and chains of changes: each change alters exactly what its row showed', () => {
  let changes = 0, aroundDeleted = 0;
  for (let run = 0; run < DAYS; run++) {
    const [zone, date, from]: Scene = one<Scene>(SCENES);
    const base = recorded(zone, date, from);
    let list: Made[] = [], id = 0, made = 0, day = corrected(base, list);
    for (let step = 0; step < CHANGES; step++) {
      // As the page draws them: a picked category, a stretch zoomed into.
      const only = random() < 0.2 ? one(APPS)[1] : null;
      let own = day.snapshot.timeline.filter((x) => !only || x.category === only);
      if (random() < 0.2 && own.length) {
        const from = Math.max(0, Math.floor((day.at(one(own).start.t).wall - int(0, 3600)) / 60) * 60);
        own = cut(day, own, { from, to: Math.min(86400, from + int(5, 90) * 60), zoomed: true });
      }
      const rows = stretches(own);
      if (!rows.length) continue;
      const row = one(rows);
      let uses = usesOf(own, row).map((x): Span => [x.start.t, x.end.t]);
      assert.equal(secondsIn(uses), row.seconds, 'the row says the time it stands for');
      // Often a part, which is how time comes to be taken out of the inside of a row.
      if (random() < 0.5) {
        const first = uses[0]![0], last = uses[uses.length - 1]![1], a = int(first, last - 1);
        uses = clip(uses, a, Math.min(last, a + (random() < 0.6 ? int(1, 280) : int(1, last - a))));
        if (!uses.length) continue;
      }
      const to = random() < 0.5 ? '' : one(APPS)[0], send = pieces(day, uses);
      // An app the day never had cannot be picked in the model.
      if (to && !base.snapshot.timeline.some((x) => x.own.app.name === to)) continue;
      const before = seconds(day), want = new Map(before);
      for (const [a, b] of uses) for (let t = a; t < b; t++) if (to) want.set(t, to); else want.delete(t);
      made++;
      list = [...list, ...send.map(([start, end]) => ({ id: ++id, start, end, app: to, made }))];
      day = corrected(base, list);
      const got = seconds(day), wrong = [...new Set([...want.keys(), ...got.keys()])].filter((t) => want.get(t) !== got.get(t));
      assert.equal(wrong.length, 0, `day ${run}, change ${step}: ${wrong.length} seconds other than the row showed, from ${wrong[0]}`);
      if (!to) assert.equal(before.size - got.size, secondsIn(uses), 'the message says the time that went');
      changes++;
      if (send.some(([, b], i) => i + 1 < send.length && (day.snapshot.corrections!.taken).some((t) => t.start >= b && t.end <= send[i + 1]![0]))) aroundDeleted++;
      // An earlier change is undone, whichever; the next one is made on what is left.
      if (random() < 0.1) {
        const gone = one(list).made;
        list = list.filter((c) => c.made !== gone);
        day = corrected(base, list);
      }
    }
  }
  assert.ok(changes > DAYS * CHANGES / 2, `${changes} changes`);
  assert.ok(aroundDeleted > 20, `${aroundDeleted} of them went around deleted time`);
});
