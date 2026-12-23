// The day's own clock and its present, for V1 days. V2 days: v2zone.test.ts.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { parseSnapshot } from '../src/data/contract.ts';
import { byHour } from '../src/data/hours.ts';
import { buildDay, dayRange, emptySnapshot } from '../src/data/model.ts';
import { clockLabel, parseInstant, rangeLabel } from '../src/data/time.ts';
import { at, fixture, snap } from './helpers.ts';

const D = '2026-12-17';

test('the present is on the day it lies in and on no other', () => {
  const now = (date: string, hhmm: string) => { const m = buildDay(snap(D), at(date, hhmm)); return m.now && clockLabel(m.now, D); };
  assert.deepEqual([now(D, '00:00'), now(D, '14:10'), now(D, '23:59')], ['00:00', '14:10', '23:59']);
  assert.deepEqual([now('2026-12-16', '23:59'), now('2026-12-18', '00:00')], [null, null]);
});

test('a day without data has the bounds of the viewer’s day', () => {
  const start = new Date(2026, 11, 10).getTime() / 1000, m = (t: number) => buildDay(emptySnapshot('2026-12-10'), t);
  assert.equal(m(start).now?.wall, 0);
  assert.deepEqual([m(start - 1).now, m(start + 86400).now], [null, null]);
});

test('uses are cut at the hours of the source’s clock, whatever the viewer’s', () => {
  const m = buildDay(snap(D), at('2026-12-18', '12:00')), hours = new Array<number>(24).fill(0);
  for (const x of m.snapshot.timeline) for (const p of byHour(m, x)) hours[p.hour]! += p.to - p.from;
  assert.deepEqual(hours, m.snapshot.hourly);
  assert.equal(dayRange(m, m.at(at(D, '09:33')), m.at(at(D, '10:00'))), '09:33–10:00');
});

test('one-second ranges show seconds', () => {
  const t = (s: string) => parseInstant(`2026-12-01T${s}+08:00`)!;
  assert.equal(rangeLabel(t('09:04:59'), t('09:05:00'), '2026-12-01'), '09:04:59–09:05:00');
  assert.equal(rangeLabel(t('09:04:59'), t('09:15:00'), '2026-12-01'), '09:04–09:15');
});

test('a range across a clock-back shows offsets instead of running backwards', () => {
  const a = parseInstant('2026-11-01T01:45:00-04:00')!, b = parseInstant('2026-11-01T01:15:00-05:00')!;
  assert.equal(rangeLabel(a, b, '2026-11-01'), '01:45 UTC−4–01:15 UTC−5');
  const c = parseInstant('2026-11-01T03:00:00-05:00')!;
  assert.equal(rangeLabel(a, c, '2026-11-01'), '01:45–03:00');
});

test('inside a use across a change of the clock the viewer’s zone tells the time only when it had both offsets', () => {
  const old = process.env.TZ, s = parseSnapshot(fixture('2026-03-08', 'dst'), '2026-03-08');
  const six = Date.parse('2026-03-08T06:00:00-04:00') / 1000, noon = Date.parse('2026-03-08T12:00:00-04:00') / 1000;
  try {
    // To the others it is still an hour earlier there: the offset before the change, never a guess.
    for (const [tz, hour] of [['America/New_York', 6], ['America/Panama', 5], ['UTC', 5]] as const) {
      process.env.TZ = tz;
      const m = buildDay(s, noon);
      assert.equal(m.at(six).wall / 3600, hour, tz);
      assert.equal(m.at(noon).wall / 3600, 12, tz);
    }
  } finally {
    if (old === undefined) delete process.env.TZ; else process.env.TZ = old;
  }
});
