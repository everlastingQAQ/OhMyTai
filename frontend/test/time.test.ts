import assert from 'node:assert/strict';
import { test } from 'node:test';
import { addDays, clockLabel, isDate, parseInstant, weekday } from '../src/data/time.ts';

test('parseInstant keeps the producer wall clock and offset', () => {
  const i = parseInstant('2026-12-17T09:14:05+08:00')!;
  assert.equal(i.t, Date.parse('2026-12-17T01:14:05Z') / 1000);
  assert.equal(i.date, '2026-12-17');
  assert.equal(i.wall, 9 * 3600 + 14 * 60 + 5);
  assert.equal(i.offset, 8 * 3600);
  assert.equal(parseInstant('2026-03-08T03:00:00-04:00')!.offset, -4 * 3600);
  assert.equal(parseInstant('2026-12-17T01:00:00.123456789Z')!.t, Date.parse('2026-12-17T01:00:00Z') / 1000);
});

test('parseInstant rejects times without offset or out of range', () => {
  for (const s of ['2026-12-17T09:14:05', '2026-12-17 09:14:05+08:00', '2026-02-30T00:00:00Z', '2026-12-17T24:00:00Z', 'x']) {
    assert.equal(parseInstant(s), null, s);
  }
});

test('clockLabel reads the end of the day as 24:00', () => {
  assert.equal(clockLabel(parseInstant('2026-12-18T00:00:00+08:00')!, '2026-12-17'), '24:00');
  assert.equal(clockLabel(parseInstant('2026-12-17T08:52:59+08:00')!, '2026-12-17'), '08:52');
});

test('civil date helpers', () => {
  assert.equal(addDays('2026-12-31', 1), '2027-01-01');
  assert.equal(addDays('2026-03-01', -1), '2026-02-28');
  assert.equal(weekday('2026-12-17'), 4);
  assert.ok(isDate('2028-02-29'));
  assert.ok(!isDate('2026-02-29'));
});
