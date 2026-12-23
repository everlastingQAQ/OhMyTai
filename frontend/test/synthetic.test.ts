import assert from 'node:assert/strict';
import { test } from 'node:test';
import { parseSnapshot, reconcile } from '../src/data/contract.ts';
import { buildDay } from '../src/data/model.ts';
import { daySum } from '../src/data/sums.ts';
import { addDays } from '../src/data/time.ts';
import { demoSegments, demoSource, snapshotFrom } from '../src/demo/synthetic.ts';

async function withTZ<T>(tz: string, fn: () => T | Promise<T>): Promise<T> {
  const old = process.env.TZ;
  process.env.TZ = tz;
  try { return await fn(); } finally { if (old === undefined) delete process.env.TZ; else process.env.TZ = old; }
}

for (const tz of ['Asia/Shanghai', 'UTC', 'America/New_York']) {
  test(`demo snapshots reconcile for 14 days (${tz})`, async () => {
    await withTZ(tz, async () => {
      const now = new Date(2026, 11, 17, 20, 43).getTime();
      const src = demoSource(() => now);
      let days = 0;
      for (let i = 0; i < 16; i++) {
        const date = addDays('2026-12-17', -i);
        const raw = await src.readDay(date);
        if (raw === null) continue;
        days++;
        const s = parseSnapshot(raw, date);
        assert.deepEqual(reconcile(s), [], date);
        const sum = daySum(buildDay(s, Math.floor(now / 1000)));
        assert.deepEqual([sum.total, sum.uses.reduce((a, u) => a + u.seconds, 0), sum.runs.reduce((a, r) => a + r.seconds, 0)], [s.total, s.total, s.total], date);
      }
      assert.equal(days, 12);
    });
  });
}

test('23- and 25-hour days keep every second and read by the wall clock', async () => {
  await withTZ('America/New_York', () => {
    for (const [date, hours] of [['2026-03-08', 23], ['2026-11-01', 25]] as const) {
      const segs = demoSegments(date, addDays(date, 2))!;
      const raw = snapshotFrom(date, segs, Date.parse('2027-01-01T00:00:00Z') / 1000);
      const s = parseSnapshot(raw, date);
      assert.deepEqual(reconcile(s), [], date);
      assert.equal(s.details.at(-1)!.end.t - s.details[0]!.start.t, hours * 3600, date);
      // 06:00 wall clock is after the 02:00 transition on both days.
      const m = buildDay(s, 0), six = new Date(2026, Number(date.slice(5, 7)) - 1, Number(date.slice(8)), 6).getTime() / 1000;
      assert.equal(m.at(six).wall, 6 * 3600);
      assert.equal(daySum(m).total, s.total);
    }
  });
});
