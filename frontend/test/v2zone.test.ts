// V2 day clock from Zone, on Go's own output (backend 3fd74ac dayview,
// test/fixtures/v2/zones, copied unchanged). Expected readings are written out
// by hand from the zones' published rules, not computed by the frontend.
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';
import { parseSnapshot, reconcile } from '../src/data/contract.ts';
import { buildDay, dayRange, type DayModel } from '../src/data/model.ts';
import { daySum } from '../src/data/sums.ts';
import { clockLabel } from '../src/data/time.ts';

const dir = join(import.meta.dirname, 'fixtures/v2/zones');
const raw = (f: string) => JSON.parse(readFileSync(join(dir, f), 'utf8'));
const date = (f: string) => f.slice(-15, -5);
const H = 3600;
const day = (f: string, now = 0) => buildDay(parseSnapshot(raw(f), date(f)), now);
/** The day's first instant. */
const start = (f: string): number => raw(f).Zone[0].Start;
/** What the day's clock reads so many hours after that. */
const reads = (f: string, ...hours: number[]) => { const m = day(f); return hours.map((h) => m.at(start(f) + h * H).wall / H); };
const labels = (m: DayModel) => m.snapshot.timeline.map((x) => dayRange(m, x.start, x.end));
const total = (f: string) => daySum(day(f)).total / H;

test('every copied Go zone sample reconciles', () => {
  for (const f of readdirSync(dir)) assert.deepEqual(reconcile(parseSnapshot(raw(f), date(f))), [], f);
});

test('New York 2026: 23 h with no 02:00, 25 h with 01:00 twice', () => {
  const spring = 'America-New_York-2026-03-08.json', fall = 'America-New_York-2026-11-01.json';
  assert.deepEqual([total(spring), reads(spring, 0, 1, 2, 22)], [23, [0, 1, 3, 23]]);
  assert.deepEqual([total(fall), reads(fall, 0, 1, 2, 3, 24)], [25, [0, 1, 1, 2, 23]]);
  assert.deepEqual([labels(day(spring)), labels(day(fall))], [['00:00–24:00'], ['00:00–24:00']]);
  const byHour = (f: string) => daySum(day(f)).uses.map((u) => [u.hour, u.seconds / H]);
  assert.deepEqual(byHour(spring).slice(0, 3), [[0, 1], [1, 1], [3, 1]]);
  assert.deepEqual(byHour(fall).slice(0, 3), [[0, 1], [1, 2], [2, 1]]);
  // The repeated half hour reads with its offset; the day itself does not need one.
  const m = day(fall);
  assert.equal(dayRange(m, m.at(start(fall) + 1.5 * H), m.at(start(fall) + 2.5 * H)), '01:30 UTC−4–01:30 UTC−5');
});

test('Lord Howe: half-hour shifts back (01:30–02:00 twice) and forward (no 02:00–02:30)', () => {
  const back = 'Australia-Lord_Howe-2026-04-05.json', fwd = 'Australia-Lord_Howe-2026-10-04.json';
  assert.deepEqual([total(back), reads(back, 1.75, 2, 2.25, 2.5, 3.5)], [24.5, [1.75, 1.5, 1.75, 2, 3]]);
  assert.deepEqual([total(fwd), reads(fwd, 1.75, 2, 2.5)], [23.5, [1.75, 2.5, 3]]);
});

test('St Johns 2010: a minute lent to the other date is in neither sum twice', () => {
  const a = 'America-St_Johns-2010-11-06.json', b = 'America-St_Johns-2010-11-07.json', zone = raw(a).Zone;
  assert.equal(zone[1].Start - zone[0].End, 60);
  assert.deepEqual(labels(day(a)), ['00:00–24:00 UTC−2:30', '23:01–24:00 UTC−3:30']);
  assert.deepEqual(labels(day(b)), ['00:00–00:01 UTC−2:30', '00:00–24:00 UTC−3:30']);
  const runs = (f: string) => daySum(day(f)).runs.map((r) => [r.start, r.end, r.seconds]);
  assert.deepEqual(runs(a), [[0, 86400, 86400 + 59 * 60]], 'one minute is no pause');
  assert.deepEqual(runs(b), [[0, 60, 60], [0, 86400, 86400]], 'an hour is');
});

test('St Johns 2010: the present shows only on the date that owns the instant', () => {
  const mark = (f: string, t: number) => { const m = day(f, t); return m.now && clockLabel(m.now, m.date); };
  // In from Go's Zone: [Start, End) of any stretch. The ends of the lent time are written out.
  const six = 'America-St_Johns-2010-11-06.json', z6 = raw(six).Zone;
  assert.deepEqual([z6[0].End, z6[1].Start], [1289097000, 1289097060]);
  assert.deepEqual([1289096999, 1289097000, 1289097030, 1289097059, 1289097060].map((t) => mark(six, t)), ['23:59', null, null, null, '23:01']);
  assert.deepEqual([z6[0].Start, z6[1].End - 1, z6[1].End].map((t) => mark(six, t)), ['00:00', '23:59', null]);
  for (const seven of ['America-St_Johns-2010-11-07.json', 'empty-America-St_Johns-2010-11-07.json']) {
    const z7 = raw(seven).Zone;
    assert.deepEqual([z7[0].End, z7[1].Start], [1289097060, 1289100600]);
    assert.deepEqual([z7[0].Start - 1, 1289097059, 1289097060, 1289097090, 1289100599, 1289100600].map((t) => mark(seven, t)), [null, '00:00', null, null, null, '00:00'], seven);
  }
  // A continuous switch of offset keeps the present: New York 2026-11-01 at 01:00 EST, its second stretch's first second.
  const ny = 'America-New_York-2026-11-01.json', s = raw(ny).Zone[1].Start;
  assert.equal(raw(ny).Zone[0].End, s);
  assert.deepEqual([s - 1, s].map((t) => mark(ny, t)), ['01:59', '01:00']);
});

test('New York and Havana on 9 March 2025: same first instant, different clocks', () => {
  const ny = 'America-New_York-2025-03-09.json', hav = 'America-Havana-2025-03-09.json';
  assert.equal(start(ny), start(hav));
  assert.deepEqual([reads(ny, 0, 1, 2), reads(hav, 0, 1, 2)], [[0, 1, 3], [1, 2, 3]]);
  assert.deepEqual([labels(day(ny)), labels(day(hav))], [['00:00–24:00'], ['01:00–24:00']]);
  assert.deepEqual([total('empty-' + hav), reads('empty-' + hav, 0)], [0, [1]]);
});

test('a window end reads 24:00 on the day it closes: São Paulo, Apia, Lisbon, Amman', () => {
  const of = (f: string) => [...labels(day(f)), total(f)];
  assert.deepEqual(of('America-Sao_Paulo-2018-11-03.json'), ['00:00–24:00', 24]);
  assert.deepEqual(of('America-Sao_Paulo-2018-11-04.json'), ['01:00–24:00', 23]);
  assert.deepEqual(of('Pacific-Apia-2011-12-29.json'), ['00:00–24:00', 24]);
  assert.deepEqual(of('Pacific-Apia-2011-12-31.json'), ['00:00–24:00', 24]);
  assert.deepEqual(of('Europe-Lisbon-1992-09-27.json'), ['00:00–24:00', 24]);
  assert.deepEqual(of('Asia-Amman-2021-10-29.json'), ['00:00 UTC+3–24:00 UTC+2', 25]);
  assert.deepEqual(reads('Asia-Amman-2021-10-29.json', 0, 1, 2), [0, 0, 1]);
});

test("the viewer's zone changes nothing on a V2 day", () => {
  const sign = () => readdirSync(dir).map((f) => {
    const m = day(f, start(f) + 5 * H);
    return [f, labels(m), reads(f, 0, 3, 6, 9, 12, 15, 18, 21), daySum(m), m.now?.wall];
  });
  const tz = process.env.TZ;
  try {
    const zones = ['UTC', 'Asia/Shanghai', 'America/Los_Angeles', 'Pacific/Chatham'];
    const out = zones.map((z) => { process.env.TZ = z; return JSON.stringify(sign()); });
    assert.equal(new Set(out).size, 1);
    // The switch is real: the viewer's offset differs between those zones.
    assert.equal(new Set(zones.map((z) => { process.env.TZ = z; return new Date(0).getTimezoneOffset(); })).size, 4);
  } finally {
    if (tz === undefined) delete process.env.TZ; else process.env.TZ = tz;
  }
});
