// What a day adds to the statistics (src/data/sums.ts): the sum of a whole
// day, the desktop's answer about many, and the order in which they are read.
// Days come from the V2 demo host; what they add up to is written out by hand.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { parseSnapshot } from '../src/data/contract.ts';
import { buildDay, type DayModel } from '../src/data/model.ts';
import type { DaySource } from '../src/data/source.ts';
import { createSums, daySum, parseSums, type DaySum } from '../src/data/sums.ts';
import { addDays } from '../src/data/time.ts';
import { v2Day, type Seg } from '../src/demo/v2.ts';

const ACTIVE = 6, IDLE = 0;
const at = (hhmm: string) => Number(hhmm.slice(0, 2)) * 60 + Number(hhmm.slice(3));
const seg = (from: string, to: string, app: string, cat: string, domain?: string): Seg => ({ s: at(from), e: at(to), r: ACTIVE, t: { app, cat, ...(domain ? { domain } : {}) } });
const model = (zone: string, date: string, segs: Seg[]): DayModel => buildDay(parseSnapshot(v2Day(zone, date, segs, Number.MAX_SAFE_INTEGER), date, { v2: true }), Number.MAX_SAFE_INTEGER);
/** "app:Editor work 9 1800" */
const uses = (d: DaySum) => d.uses.map((u) => `${u.target.key} ${u.category} ${u.hour} ${u.seconds}`);
const runs = (d: DaySum) => d.runs.map((r) => [r.start, r.end, r.seconds]);

test('a day by hour, target and category; five minutes without use end a stretch', () => {
  const day = model('Asia/Shanghai', '2026-12-17', [
    seg('09:00', '09:30', 'Editor', 'work'), seg('09:34', '10:10', 'Editor', 'work'),
    { s: at('10:10'), e: at('10:15'), r: IDLE }, seg('10:15', '10:20', 'Browser', 'study', 'docs.example.com'),
  ]);
  const sum = daySum(day);
  assert.equal(sum.date, '2026-12-17');
  assert.equal(sum.total, 71 * 60);
  assert.deepEqual(runs(sum), [[at('09:00') * 60, at('10:10') * 60, 66 * 60], [at('10:15') * 60, at('10:20') * 60, 300]]);
  assert.deepEqual(uses(sum), ['app:Editor work 9 3360', 'app:Editor work 10 600', 'site:docs.example.com study 10 300']);
  assert.deepEqual(sum.uses[2]!.target, { key: 'site:docs.example.com', kind: 'site', name: 'docs.example.com' });
});

test('one target under two categories stays two uses', () => {
  const day = model('Asia/Shanghai', '2026-12-17', [seg('09:00', '09:10', 'Editor', 'work'), seg('09:10', '09:15', 'Editor', 'study'), seg('09:15', '09:20', 'Editor', 'work')]);
  assert.deepEqual(uses(daySum(day)), ['app:Editor work 9 900', 'app:Editor study 9 300']);
  assert.deepEqual(runs(daySum(day)), [[32400, 33600, 1200]]);
});

test('up to a time on the clock: what is under way then counts up to it', () => {
  const day = model('Asia/Shanghai', '2026-12-17', [seg('09:00', '11:00', 'Editor', 'work'), seg('13:00', '14:00', 'Editor', 'work')]);
  const half = daySum(day, at('10:30') * 60);
  assert.equal(half.total, 90 * 60);
  assert.deepEqual(runs(half), [[32400, 37800, 5400]]);
  assert.deepEqual(uses(half), ['app:Editor work 9 3600', 'app:Editor work 10 1800']);
  assert.equal(daySum(day, at('08:00') * 60).total, 0);
  assert.deepEqual(daySum(day), daySum(day, 86400));
});

test('an hour that comes twice counts twice, a skipped one not at all', () => {
  const twice = daySum(model('America/New_York', '2026-11-01', [seg('00:30', '03:00', 'Editor', 'work')]));
  assert.equal(twice.total, 3.5 * 3600);
  assert.deepEqual(uses(twice), ['app:Editor work 0 1800', 'app:Editor work 1 7200', 'app:Editor work 2 3600']);
  assert.deepEqual(runs(twice), [[1800, 10800, 12600]], 'one stretch, by the clock two and a half hours');
  const never = daySum(model('America/New_York', '2026-03-08', [seg('01:30', '03:30', 'Editor', 'work')]));
  assert.deepEqual(uses(never), ['app:Editor work 1 1800', 'app:Editor work 3 1800']);
  assert.deepEqual(runs(never), [[5400, 12600, 3600]]);
});

// ---------- the desktop's answer ----------

const answer = () => ({
  zoneRev: 3, dataRev: 9, storeGen: 1, from: '2026-12-14', categories: ['work', 'study'],
  targets: [{ Kind: 'app', Name: 'Editor' }, { Kind: 'site', Name: 'docs.example.com', App: 'Browser' }],
  days: [
    { date: '2026-12-17', runs: [32400, 36600, 3960, 36900, 37200, 300], uses: [0, 0, 9, 3360, 0, 0, 10, 600, 1, 1, 10, 300] },
    { date: '2026-12-15', runs: [0, 60, 60], uses: [1, 0, 0, 60] },
  ],
});

test('days.read: numbers become days, and unused ones are not named', () => {
  const part = parseSums(answer(), '2026-12-10', '2026-12-17');
  assert.equal(part.from, '2026-12-14');
  assert.deepEqual(part.days.map((d) => [d.date, d.total]), [['2026-12-17', 4260], ['2026-12-15', 60]]);
  assert.deepEqual(uses(part.days[0]!), ['app:Editor work 9 3360', 'app:Editor work 10 600', 'site:docs.example.com study 10 300']);
  assert.deepEqual(runs(part.days[0]!), [[32400, 36600, 3960], [36900, 37200, 300]]);
  assert.deepEqual(parseSums({ ...answer(), days: [] }, '2026-12-10', '2026-12-17').days, []);
});

test('days.read: whatever does not add up is refused as a whole', () => {
  // deno-lint-ignore no-explicit-any
  const bad: [string, (a: any) => void][] = [
    ['begins before it was asked to', (a) => { a.from = '2026-12-09'; }],
    ['begins after its end', (a) => { a.from = '2026-12-18'; a.days = []; }],
    ['no such date', (a) => { a.from = '2026-02-30'; }],
    ['a day before its own beginning', (a) => { a.days[1].date = '2026-12-13'; }],
    ['a day twice', (a) => { a.days[1].date = '2026-12-17'; }],
    ['the oldest day first', (a) => { a.days.reverse(); }],
    ['a day after the last one asked for', (a) => { a.days[0].date = '2026-12-18'; }],
    ['a list cut short', (a) => { a.days[0].uses.pop(); }],
    ['two totals', (a) => { a.days[0].runs[2]++; }],
    ['an unknown target', (a) => { a.days[1].uses[0] = 2; }],
    ['an unknown category', (a) => { a.days[1].uses[1] = 2; }],
    ['hour 24', (a) => { a.days[1].uses[2] = 24; }],
    ['no seconds', (a) => { a.days[1].uses[3] = 0; a.days[1].runs[2] = 0; }],
    ['half a second', (a) => { a.days[1].uses[3] = 60.5; a.days[1].runs[2] = 60.5; }],
    ['a stretch before midnight', (a) => { a.days[1].runs[0] = -1; }],
    ['a stretch after midnight', (a) => { a.days[1].runs[1] = 86401; }],
    ['a stretch that begins at 24 o’clock', (a) => { a.days[1].runs[0] = a.days[1].runs[1] = 86400; }],
    ['a day without use', (a) => { a.days[1].runs = []; a.days[1].uses = []; }],
    ['a name with a line in it', (a) => { a.targets[0].Name = 'a\nb'; }],
    ['another kind', (a) => { a.targets[0].Kind = 'window'; }],
    ['a site that is none', (a) => { a.targets[1].Name = 'https://docs.example.com/a'; }],
    ['a site in no app', (a) => { delete a.targets[1].App; }],
    ['an app looked at in an app', (a) => { a.targets[0].App = 'Browser'; }],
    ['a category nobody can have', (a) => { a.categories[0] = 'Work!'; }],
    ['nothing', (a) => { delete a.days; }],
  ];
  for (const [why, spoil] of bad) {
    const a = structuredClone(answer());
    spoil(a);
    assert.throws(() => parseSums(a, '2026-12-10', '2026-12-17'), why);
  }
  assert.throws(() => parseSums(null, '2026-12-10', '2026-12-17'));
});

// ---------- reading ----------

const turns = async (n = 6) => { for (let i = 0; i < n; i++) await Promise.resolve(); };
/** A day.read answer with `seconds` of one app on each of the days. */
const plain = (from: string, days: Record<string, number>) => ({
  from, categories: ['work'], targets: [{ Kind: 'app', Name: 'Editor' }],
  days: Object.entries(days).sort(([a], [b]) => (a < b ? 1 : -1)).map(([date, n]) => ({ date, runs: [0, n, n], uses: [0, 0, 0, n] })),
});

/** A source whose answers wait until the test gives them. */
function rig(zone?: () => number) {
  const asked: { from: string; to: string; signal: AbortSignal; give(x: unknown): Promise<void>; fail(): Promise<void> }[] = [], told: boolean[] = [];
  const source: DaySource = {
    kind: 'host', readDay: async () => { throw new Error('not one by one'); }, ...(zone ? { zoneRules: zone } : {}),
    readSums: (from, to, signal) => new Promise((give, fail) => asked.push({ from, to, signal: signal!, give: (x) => { give(x); return turns(); }, fail: () => { fail(new Error('no')); return turns(); } })),
  };
  const sums = createSums(source, () => 0, (moved) => told.push(moved));
  return { asked, told, sums, spans: () => asked.map((a) => `${a.from} ${a.to}`), total: (d: string) => sums.get(d)?.total };
}

test('missing days are read from the newest back, one answer at a time', async () => {
  const { asked, told, sums, spans, total } = rig();
  sums.want('2026-12-01', '2026-12-10', true);
  sums.want('2026-12-01', '2026-12-10', false);
  assert.deepEqual(spans(), ['2026-12-01 2026-12-10'], 'asked once');
  // The answer stops early: what it has is shown, the rest is asked for.
  await asked[0]!.give(plain('2026-12-06', { '2026-12-08': 60 }));
  assert.deepEqual(told, [false]);
  assert.deepEqual([total('2026-12-08'), total('2026-12-07'), total('2026-12-05')], [60, 0, undefined], 'read without use, and not read');
  assert.deepEqual(spans()[1], '2026-12-01 2026-12-05');
  await asked[1]!.give(plain('2026-12-01', { '2026-12-01': 5 }));
  assert.equal(total('2026-12-01'), 5);
  assert.equal(asked.length, 2);
  // Another span needs only what is not there yet.
  sums.want('2026-11-28', '2026-12-10', true);
  assert.deepEqual(spans()[2], '2026-11-28 2026-11-30');
});

test('a changed day stays as it was until it has been read again', async () => {
  const { asked, sums, spans, total } = rig();
  sums.want('2026-12-01', '2026-12-10', true);
  await asked[0]!.give(plain('2026-12-01', { '2026-12-03': 30, '2026-12-10': 60 }));
  sums.changed(['2026-12-10', '2026-12-03', '2025-01-01']);
  assert.deepEqual([total('2026-12-10'), total('2026-12-03')], [60, 30]);
  assert.deepEqual(spans().slice(1), ['2026-12-10 2026-12-10'], 'days between them are known');
  // It changes once more while it is read.
  sums.changed(['2026-12-10']);
  await asked[1]!.give(plain('2026-12-10', { '2026-12-10': 90 }));
  assert.equal(total('2026-12-10'), 90);
  assert.equal(spans()[2], '2026-12-10 2026-12-10');
  await asked[2]!.give(plain('2026-12-10', { '2026-12-10': 120 }));
  assert.equal(spans()[3], '2026-12-03 2026-12-03');
  await asked[3]!.give(plain('2026-12-03', {}));
  assert.deepEqual([total('2026-12-10'), total('2026-12-03'), asked.length], [120, 0, 4], 'a day may have lost its use');
});

test('a day that changes while it is read for the first time, or was not reached, is read once more', async () => {
  const { asked, sums, spans, total } = rig();
  sums.want('2026-12-01', '2026-12-10', true);
  sums.changed(['2026-12-10']);
  await asked[0]!.give(plain('2026-12-01', { '2026-12-02': 5, '2026-12-10': 60 }));
  assert.deepEqual([total('2026-12-10'), spans()[1]], [60, '2026-12-10 2026-12-10']);
  await asked[1]!.give(plain('2026-12-10', { '2026-12-10': 90 }));
  // Ten days change, and the answer stops halfway.
  sums.changed(Array.from({ length: 10 }, (_, i) => addDays('2026-12-01', i)));
  await asked[2]!.give(plain('2026-12-06', { '2026-12-10': 120 }));
  assert.deepEqual([total('2026-12-10'), total('2026-12-02')], [120, 5]);
  assert.deepEqual(spans().slice(2), ['2026-12-01 2026-12-10', '2026-12-01 2026-12-05']);
});

test('while nobody looks nothing is read, and what changed then is read later', async () => {
  const { asked, sums, spans, total } = rig();
  sums.want('2026-12-09', '2026-12-10', true);
  sums.rest();
  await asked[0]!.give(plain('2026-12-10', { '2026-12-10': 60 }));
  assert.equal(total('2026-12-10'), 60, 'what was on its way is kept');
  sums.changed(['2026-12-10']);
  assert.equal(asked.length, 1);
  sums.want('2026-12-09', '2026-12-10', false);
  assert.equal(spans()[1], '2026-12-09 2026-12-10');
});

test('after a failure nothing is asked again until someone wants it or something changed', async (t) => {
  const said = t.mock.method(console, 'warn', () => {});
  const { asked, told, sums, spans, total } = rig();
  sums.want('2026-12-01', '2026-12-10', true);
  await asked[0]!.give(plain('2026-12-06', { '2026-12-08': 60 }));
  await asked[1]!.fail();
  assert.deepEqual([sums.failed, told.length, asked.length, total('2026-12-08')], [true, 2, 2, 60]);
  sums.want('2026-12-01', '2026-12-10', false);
  assert.equal(asked.length, 2, 'a mere redraw does not ask');
  sums.want('2026-12-01', '2026-12-10', true);
  assert.deepEqual([sums.failed, spans()[2]], [false, '2026-12-01 2026-12-05']);
  await asked[2]!.give({ from: '2026-12-01' });
  assert.equal(sums.failed, true, 'an answer that makes no sense is no answer');
  sums.changed(['2026-12-10']);
  assert.equal(spans()[3], '2026-12-10 2026-12-10');
  await asked[3]!.give(plain('2026-12-10', { '2026-12-10': 1 }));
  assert.deepEqual([sums.failed, spans()[4]], [false, '2026-12-01 2026-12-05']);
  // Neither names nor the source's words: only the dates.
  for (const c of said.mock.calls) assert.match(c.arguments.join(' '), /^OhMyTai: sums not shown [\d-]+ [\d-]+$/);
});

test('everything changed: an answer on its way no longer counts, old days stay meanwhile', async () => {
  const { asked, sums, spans, total } = rig();
  sums.want('2026-12-09', '2026-12-10', true);
  await asked[0]!.give(plain('2026-12-10', { '2026-12-10': 60 }));
  sums.changed('all');
  assert.ok(asked[1]!.signal.aborted);
  await asked[1]!.give(plain('2026-12-09', { '2026-12-09': 1 }));
  assert.deepEqual([total('2026-12-10'), total('2026-12-09')], [60, undefined]);
  assert.equal(spans()[2], '2026-12-09 2026-12-10');
  sums.clear();
  assert.ok(asked[2]!.signal.aborted);
  assert.equal(total('2026-12-10'), undefined);
});

test("days read while the zone's rule changed belong to no day of ours", async () => {
  let rule = 1;
  const { asked, told, sums, total } = rig(() => rule);
  sums.want('2026-12-09', '2026-12-10', true);
  rule = 2;
  await asked[0]!.give(plain('2026-12-09', { '2026-12-10': 60 }));
  assert.deepEqual([told, total('2026-12-10'), asked.length], [[true], undefined, 1], 'whoever reads clears it first');
});

test('a source with whole days only: each is summed up here', async (t) => {
  const read: string[] = [];
  const source: DaySource = {
    kind: 'demo', version: 2, zoneRules: () => 1, today: () => '2026-12-17',
    readDay: async (date) => { read.push(date); return v2Day('Asia/Shanghai', date, date === '2026-12-16' ? [] : [seg('09:00', '10:00', 'Editor', 'work')], Number.MAX_SAFE_INTEGER); },
  };
  await new Promise<void>((done) => {
    const sums = createSums(source, () => Date.parse('2026-12-17T12:00:00+08:00'), () => {
      if (!sums.get('2026-12-15')) return;
      assert.deepEqual(['2026-12-17', '2026-12-16', '2026-12-15'].map((d) => sums.get(d)!.total), [3600, 0, 3600]);
      assert.deepEqual(read, ['2026-12-17', '2026-12-16', '2026-12-15']);
      done();
    });
    sums.want(addDays('2026-12-17', -2), '2026-12-17', true);
  });
  // A V1 source says null for a day without data; a V2 one never does.
  const said = t.mock.method(console, 'warn', () => {});
  for (const [version, failed] of [[undefined, false], [2, true]] as const) {
    await new Promise<void>((done) => {
      const sums = createSums({ kind: 'files', readDay: async () => null, ...(version ? { version, zoneRules: () => 1, today: () => '2026-12-17' } : {}) }, () => 0, () => {
        assert.deepEqual([sums.failed, sums.get('2026-12-17')?.total], [failed, failed ? undefined : 0]);
        done();
      });
      sums.want('2026-12-17', '2026-12-17', true);
    });
  }
  assert.equal(said.mock.callCount(), 1);
});
