// S5: the source names today; offered dates and the day model then agree with
// the data even when the viewer's zone (or its zone table) disagrees.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';
import { parseSnapshot } from '../src/data/contract.ts';
import { buildDay } from '../src/data/model.ts';
import { sourceToday, type DaySource } from '../src/data/source.ts';
import { localDate, selectable } from '../src/data/time.ts';
import { demoSource } from '../src/demo/synthetic.ts';

const root = join(import.meta.dirname, '..');
const go = (name: string, date: string) => parseSnapshot(JSON.parse(readFileSync(join(root, 'test/fixtures/go325/current', name), 'utf8')), date);
const host = (today: DaySource['today']): DaySource => ({ kind: 'host', readDay: async () => null, ...(today ? { today } : {}) });
/** Civil date of a fixed UTC offset, standing in for a host's zone. */
const atOffset = (hours: number) => (ms: number) => new Date(ms + hours * 3600e3).toISOString().slice(0, 10);

async function withTZ<T>(tz: string, fn: () => T | Promise<T>): Promise<T> {
  const old = process.env.TZ;
  process.env.TZ = tz;
  try { return await fn(); } finally { if (old === undefined) delete process.env.TZ; else process.env.TZ = old; }
}

test('sourceToday: the source decides; old sources fall back to the viewer; bad answers are null', async () => {
  await withTZ('UTC', () => {
    const now = Date.parse('2026-12-01T17:30:00Z');
    assert.equal(sourceToday(host(undefined), now), '2026-12-01');
    assert.equal(sourceToday(null, now), '2026-12-01');
    assert.equal(sourceToday(host(atOffset(8)), now), '2026-12-02');
    assert.equal(sourceToday(host(() => '2026-02-30'), now), null);
    assert.equal(sourceToday(host(() => '2026-12-2'), now), null);
    assert.equal(sourceToday(host(() => 20261202 as unknown as string), now), null);
    assert.equal(sourceToday(host(() => { throw new Error('MockMarker'); }), now), null);
    // The demo writes days in the viewer's zone and says so.
    assert.equal(sourceToday(demoSource(() => now), now), '2026-12-01');
  });
});

test('UTC viewer, +08:00 host past midnight: 2 Dec with 1800 s is today and offered', async () => {
  await withTZ('UTC', () => {
    const now = Date.parse('2026-12-01T17:30:00Z');
    const viewer = localDate(now), today = sourceToday(host(atOffset(8)), now)!;
    assert.equal(viewer, '2026-12-01', 'the viewer alone would stop at 1 Dec');
    assert.equal(today, '2026-12-02');
    assert.equal(selectable('2026-12-02', null, today), true);
    const d2 = buildDay(go('zone-2026-12-02.json', '2026-12-02'), now / 1000);
    assert.equal(d2.now?.date, '2026-12-02');
    assert.equal(d2.snapshot.total, 1800);
    assert.equal(buildDay(go('zone-2026-12-01.json', '2026-12-01'), now / 1000).now, null);
  });
});

test('America/Havana: Go names 10 Dec; the date stays offered whatever this zone table says', async (t) => {
  await withTZ('America/Havana', () => {
    const now = Date.parse('2026-12-10T04:30:00Z');
    const viewer = localDate(now);
    // Recorded, not asserted: it depends on this runtime's zone table.
    t.diagnostic(`node ${process.versions.node} tz ${process.versions.tz} viewer localDate ${viewer}`);
    const goToday = '2026-12-10'; // ReadDay's own day for this instant (verification/havana-empty.txt).
    const today = sourceToday(host(() => goToday), now)!;
    assert.equal(today, goToday);
    assert.equal(selectable(goToday, null, today), true);
    const m = buildDay(go('havana-empty-2026-12-10.json', goToday), now / 1000);
    assert.equal(m.now?.date, goToday);
    assert.equal(m.snapshot.total, 0);
    // The old rule (viewer's zone) disagrees with the snapshot whenever the tables differ.
    if (viewer !== goToday) assert.equal(selectable(goToday, null, viewer), false);
  });
});

test('dayBounds: a same-date zone change moves the bounds; no today(), or a today() that ignores the instant, gives none', async () => {
  const { dayBounds } = await import('../src/data/source.ts');
  const b = (today: DaySource['today'], d: string) => dayBounds(host(today), d);
  const s = (iso: string) => Date.parse(iso) / 1000;
  assert.equal(b(atOffset(0), '2026-12-07'), `${s('2026-12-07T00:00:00Z')}/${s('2026-12-08T00:00:00Z')}`);
  assert.equal(b(atOffset(8), '2026-12-07'), `${s('2026-12-06T16:00:00Z')}/${s('2026-12-07T16:00:00Z')}`);
  assert.equal(b(atOffset(14), '2026-12-07'), `${s('2026-12-06T10:00:00Z')}/${s('2026-12-07T10:00:00Z')}`);
  assert.equal(b(atOffset(-12), '2026-12-07'), `${s('2026-12-07T12:00:00Z')}/${s('2026-12-08T12:00:00Z')}`);
  // Same date at 2026-12-08T10:00Z under both rules, different bounds.
  const now = Date.parse('2026-12-08T10:00:00Z');
  assert.equal(atOffset(0)(now), atOffset(8)(now));
  assert.notEqual(b(atOffset(0), '2026-12-08'), b(atOffset(8), '2026-12-08'));
  // A host zone with a DST change: a 23-hour day.
  await withTZ('America/New_York', () => {
    const ny = (ms: number) => localDate(ms);
    const [a, z] = b(ny, '2026-03-08')!.split('/').map(Number) as [number, number];
    assert.equal(z - a, 23 * 3600);
  });
  assert.equal(dayBounds(host(undefined), '2026-12-07'), null);
  assert.equal(b(() => '2026-12-08', '2026-12-07'), null);
  assert.equal(b(() => 'nonsense', '2026-12-07'), null);
});
