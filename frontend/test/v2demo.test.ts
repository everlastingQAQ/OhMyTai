// The V2 demo host (src/demo/v2.ts) is a producer of its own: Intl for the
// zone rule, its own ownership and byte order. Its stretches are compared with
// Go's (fixtures/v2/zones) and its days must pass the page's V2 checks.
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';
import { parseSnapshot, reconcile } from '../src/data/contract.ts';
import { demoSourceV2, stretches, v2Day, zoneTime } from '../src/demo/v2.ts';
import { demoSegments } from '../src/demo/synthetic.ts';

const dir = join(import.meta.dirname, 'fixtures/v2/zones');

test("the demo host's stretches equal Go's Zone for every copied zone sample", () => {
  for (const f of readdirSync(dir).filter((f) => !f.startsWith('empty-'))) {
    const name = f.slice(0, -16), zone = name.replace('-', '/'), date = f.slice(-15, -5);
    assert.deepEqual(stretches(zone, date), JSON.parse(readFileSync(join(dir, f), 'utf8')).Zone, f);
  }
});

test('demo V2 days pass the V2 checks in zones with 23, 23.5, 24.5 and 25 hour days and a split day', () => {
  const cases: [string, string][] = [['Asia/Shanghai', '2026-12-17'], ['America/New_York', '2026-03-08'], ['America/New_York', '2026-11-01'],
    ['Australia/Lord_Howe', '2026-04-05'], ['Australia/Lord_Howe', '2026-10-04'], ['America/St_Johns', '2010-11-07'], ['America/Havana', '2025-03-09']];
  for (const [zone, today] of cases) {
    for (let back = 0; back < 14; back++) {
      const date = new Date(Date.parse(`${today}T00:00:00Z`) - back * 864e5).toISOString().slice(0, 10);
      const raw = v2Day(zone, date, demoSegments(date, today) ?? [], Number.MAX_SAFE_INTEGER);
      const s = parseSnapshot(raw, date, { v2: true });
      assert.deepEqual(reconcile(s), [], `${zone} ${date}`);
    }
  }
});

test('demo V2: its own tie order is UTF-8 bytes', () => {
  const seg = (s: number, e: number, app: string) => ({ s, e, r: 6, t: { app, cat: 'work' } });
  const raw = v2Day('UTC', '2026-12-04', [seg(540, 550, '𝐀pp'), seg(550, 560, 'Ａpp')], Number.MAX_SAFE_INTEGER) as { Targets: { Name: string }[] };
  assert.deepEqual(raw.Targets.map((t) => t.Name), ['Ａpp', '𝐀pp']);
  assert.deepEqual(parseSnapshot(raw, '2026-12-04', { v2: true }).ranking.map((r) => r.name), ['Ａpp', '𝐀pp']);
});

test('demo V2 source: today by its rule, a marker that moves with the rule even when today does not', async () => {
  const ms = zoneTime('America/New_York', '2026-11-01T12:00:00');
  const src = demoSourceV2(() => ms, 'America/New_York');
  assert.equal(src.version, 2);
  assert.equal(src.today!(ms), '2026-11-01');
  assert.equal(src.zoneRules!(), 1);
  src.setZone('America/Toronto');
  assert.deepEqual([src.today!(ms), src.zoneRules!()], ['2026-11-01', 2]);
  // An empty day is still a whole V2 day, never null.
  const empty = await src.readDay('2026-10-10');
  assert.equal(parseSnapshot(empty, '2026-10-10', { v2: true }).timeline.length, 0);
});
