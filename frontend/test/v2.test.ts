// V2 days (activity/dayview): strict shape, Go's keys and tie order, Zone.
// Expectations are written out by hand from the shared contract; no frontend
// algorithm produces both an input and its expected value.
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';
import { diagnostic, parseShape, parseSnapshot, reconcile } from '../src/data/contract.ts';
import { buildDay } from '../src/data/model.ts';
import { picker, rowsOf } from '../src/data/stats.ts';
import { stretches } from '../src/data/stretch.ts';
import { daySum } from '../src/data/sums.ts';

const root = join(import.meta.dirname, '..');
// deno-lint-ignore no-explicit-any
type J = any;
const ex = (name: string): J => JSON.parse(readFileSync(join(root, 'test/fixtures/v2/examples', name), 'utf8'));
const dateOf = (name: string) => name.slice(-15, -5);
const EXAMPLES = ['UTC-2026-12-07.json', 'UTC-2026-12-08.json', 'east-2026-12-07.json', 'east-2026-12-08.json', 'empty-2026-12-02.json',
  'filtered-apps-2026-12-04.json', 'filtered-sites-2026-12-05.json', 'tie-2026-12-03.json', 'www-2026-12-06.json'];
const names = (rows: { name: string; seconds: number }[]) => rows.map((r) => `${r.name}:${r.seconds}`);
const refused = (x: J, date: string, why: string) =>
  assert.throws(() => parseSnapshot(x, date), (e: unknown) => diagnostic(e) === why, why);
/** What the page lists of a day, or of one category in it. */
const rows = (x: J, date: string, cat: string | null = null) => names(rowsOf(daySum(buildDay(parseSnapshot(x, date), 0)).uses, picker(cat, null)));
const T = (Name: string) => ({ Kind: 'app', Name });
const S = (Name: string) => ({ Kind: 'site', Name });

test('the nine shared examples parse as V2 and reconcile', () => {
  for (const f of EXAMPLES) {
    const s = parseSnapshot(ex(f), dateOf(f));
    assert.equal(s.version, 2, f);
    assert.deepEqual(reconcile(s), [], f);
    assert.ok(s.zone && s.zone.length === 1, f);
  }
});

test('filtered-apps: Go’s order among equals is kept, and a site is told by its key', () => {
  const s = parseSnapshot(ex('filtered-apps-2026-12-04.json'), '2026-12-04');
  assert.deepEqual(s.targets.map((t) => t.name), ['Ａpp', '𝐀pp', 'learn.example']);
  assert.ok('𝐀pp' < 'Ａpp', 'a JavaScript sort would put 𝐀pp first');
  assert.deepEqual(names(s.ranking), ['Ａpp:600', '𝐀pp:600', 'learn.example:600']);
  assert.deepEqual(names(s.appsRanking), ['𝐀pp:1200', 'Ａpp:600']);
  // Keys, not the domain field, decide the site: entry 2 is learn.example with sites, 𝐀pp by apps only.
  assert.deepEqual(s.timeline.map((t) => t.own.merged.key), ['app:Ａpp', 'app:𝐀pp', 'site:learn.example']);
  assert.deepEqual(s.timeline.map((t) => t.own.app.key), ['app:Ａpp', 'app:𝐀pp', 'app:𝐀pp']);
});

test('filtered-sites and www: a site belongs to nobody, and www. stays apart', () => {
  const sites = ex('filtered-sites-2026-12-05.json'), www = ex('www-2026-12-06.json');
  const within = (x: J, date: string, cat: string | null = null) => rowsOf(daySum(buildDay(parseSnapshot(x, date), 0)).uses, picker(cat, null)).map((r) => [r.name, names(r.sites)]);
  assert.deepEqual(within(sites, '2026-12-05', 'work'), [['𝐀pp', ['b.example:600']], ['Ａpp', ['a.example:600']]]);
  assert.deepEqual(within(www, '2026-12-06'), [['Blue Orbit', ['www.learn.example:1200', 'learn.example:600']]]);
  assert.deepEqual(within(www, '2026-12-06', 'study'), [['Blue Orbit', ['www.learn.example:1200', 'learn.example:600']]]);
});

test('UTC and east pairs: 35/0 and 5/30 minutes', () => {
  const tot = (f: string) => parseSnapshot(ex(f), dateOf(f)).total / 60;
  assert.deepEqual([tot('UTC-2026-12-07.json'), tot('UTC-2026-12-08.json')], [35, 0]);
  assert.deepEqual([tot('east-2026-12-07.json'), tot('east-2026-12-08.json')], [5, 30]);
});

test('an empty V2 day is a real day: full Zone, anonymous unobserved detail, nothing counted', () => {
  const s = parseSnapshot(ex('empty-2026-12-02.json'), '2026-12-02');
  assert.deepEqual([s.timeline.length, s.ranking.length, s.targets.length, s.categories.size, s.details.length], [0, 0, 0, 0, 1]);
  assert.deepEqual([s.total, s.zone![0]!.end - s.zone![0]!.start], [0, 86400]);
});

// ---------- the client follows Go's rules (self-consistent variants) ----------

/** Go changed its tie rule to Name descending: Targets, keys and rankings all follow. */
function tieVariant(): J {
  const x = ex('filtered-apps-2026-12-04.json');
  x.Targets = [T('𝐀pp'), T('Ａpp'), S('learn.example')];
  x.Keys = { Unified: [1, 0, 2], Apps: [1, 0, 0] };
  x.Snapshot.Unified.Ranking = [{ ...T('𝐀pp'), Seconds: 600 }, { ...T('Ａpp'), Seconds: 600 }, { ...S('learn.example'), Seconds: 600 }];
  return x;
}
/** Go changed ownership: the unified view keeps the app even with a domain. */
function ownerVariant(): J {
  const x = ex('filtered-sites-2026-12-05.json');
  x.Targets = [T('Reader'), T('Ａpp'), T('𝐀pp')];
  x.Keys = { Unified: [1, 2, 0], Apps: [1, 2, 0] };
  x.Snapshot.Unified.Ranking = [{ ...T('Reader'), Seconds: 600 }, { ...T('Ａpp'), Seconds: 600 }, { ...T('𝐀pp'), Seconds: 600 }];
  return x;
}
const asV1 = (x: J) => x.Snapshot;

test('a changed Go ownership rule is followed by V2, in lists and stretches; V1 refuses it', () => {
  const x = ownerVariant(), D = '2026-12-05';
  assert.deepEqual(rows(x, D, 'work'), ['Ａpp:600', '𝐀pp:600'].sort());
  assert.deepEqual(rows(x, D), ['Reader:600', 'Ａpp:600', '𝐀pp:600'].sort());
  assert.deepEqual(stretches(parseSnapshot(x, D).timeline).map((s) => s.parts.map((p) => p.key)), [['app:Ａpp'], ['app:𝐀pp'], ['app:Reader']]);
  assert.throws(() => parseSnapshot(asV1(ownerVariant()), D), (e: unknown) => diagnostic(e) === '$.Unified.Ranking[0]: does not match Timeline');
});

test('what is picked out is known by its name, whatever place the targets give it', () => {
  const seconds = (x: J) => rowsOf(daySum(buildDay(parseSnapshot(x, '2026-12-04'), 0)).uses, picker('work', 'app:Ａpp')).map((r) => [r.key, r.seconds]);
  assert.deepEqual([ex('filtered-apps-2026-12-04.json'), tieVariant()].map((x) => parseSnapshot(x, '2026-12-04').targets.find((t) => t.key === 'app:Ａpp')!.rank), [0, 1]);
  assert.deepEqual(seconds(tieVariant()), [['app:Ａpp', 600]]);
  assert.deepEqual(seconds(ex('filtered-apps-2026-12-04.json')), seconds(tieVariant()));
});

test('rankings out of Targets order are refused; a consistent reorder is accepted', () => {
  const x = ex('filtered-apps-2026-12-04.json');
  const r = x.Snapshot.Unified.Ranking;
  [r[0], r[1]] = [r[1], r[0]];
  refused(x, '2026-12-04', '$.Snapshot.Unified.Ranking[1]: order differs from Targets');
  const y = ex('filtered-apps-2026-12-04.json');
  y.Targets = [T('𝐀pp'), T('Ａpp'), S('learn.example')];
  y.Keys = { Unified: [1, 0, 2], Apps: [1, 0, 0] };
  refused(y, '2026-12-04', '$.Snapshot.Unified.Ranking[1]: order differs from Targets');
  assert.deepEqual(reconcile(parseShape(tieVariant(), '2026-12-04')), []);
});

// ---------- refused V2 ----------

test('version and mixing: no Version, other versions, V2 with V1 fields, case variants', () => {
  const D = '2026-12-04', f = 'filtered-apps-2026-12-04.json';
  const noVersion = ex(f); delete noVersion.Version;
  refused(noVersion, D, '$.Version: missing');
  for (const v of [1, 3, '2', null]) { const x = ex(f); x.Version = v; refused(x, D, '$.Version: unsupported version'); }
  const mixed = ex(f); mixed.Unified = mixed.Snapshot.Unified; mixed.AppsRanking = mixed.Snapshot.AppsRanking; mixed.Details = mixed.Snapshot.Details;
  refused(mixed, D, '$: unexpected field');
  const lower = asV1(ex(f)); lower.version = 2;
  refused(lower, D, '$.Version: missing');
  const zoneOnly = asV1(ex(f)); zoneOnly.Zone = ex(f).Zone;
  refused(zoneOnly, D, '$.Version: missing');
  for (const k of ['Snapshot', 'Targets', 'Keys', 'Zone']) { const x = ex(f); delete x[k]; refused(x, D, `$.${k}: missing`); }
  // A source that declares V2 accepts nothing else.
  assert.throws(() => parseSnapshot(asV1(ex(f)), D, { v2: true }), (e: unknown) => diagnostic(e) === '$.Version: missing');
  assert.equal(parseSnapshot(asV1(ex(f)), D).version, 1);
});

test('keys: count, range, integers, identity of this entry only, unused or duplicate targets', () => {
  const D = '2026-12-04', f = 'filtered-apps-2026-12-04.json';
  const edit = (fn: (x: J) => void) => { const x = ex(f); fn(x); return x; };
  refused(edit((x) => x.Keys.Unified.pop()), D, '$.Keys.Unified: expected one key per Timeline entry');
  refused(edit((x) => { x.Keys.Apps[0] = 3; }), D, '$.Keys.Apps[0]: index out of range');
  refused(edit((x) => { x.Keys.Apps[0] = -1; }), D, '$.Keys.Apps[0]: index out of range');
  refused(edit((x) => { x.Keys.Unified[0] = 0.5; }), D, '$.Keys.Unified[0]: expected integer');
  refused(edit((x) => { x.Keys.Unified[0] = '0'; }), D, '$.Keys.Unified[0]: expected integer');
  refused(edit((x) => { x.Keys.Extra = []; }), D, '$.Keys: unexpected field');
  // Another entry's app, a site for an entry without a domain, a site in the apps view.
  refused(edit((x) => { x.Keys.Unified[0] = 1; }), D, "$.Keys.Unified[0]: not this entry's app or site");
  refused(edit((x) => { x.Keys.Unified[0] = 2; }), D, "$.Keys.Unified[0]: not this entry's app or site");
  refused(edit((x) => { x.Keys.Apps[2] = 2; }), D, "$.Keys.Apps[2]: not this entry's app");
  refused(edit((x) => { x.Targets.push(T('Spare')); }), D, '$.Targets[3]: not used by any key');
  refused(edit((x) => { x.Targets[1] = T('Ａpp'); }), D, '$.Targets[1]: duplicate target');
  refused(edit((x) => { x.Targets[0].Url = 'x'; }), D, '$.Targets[0]: unexpected field');
  refused(edit((x) => { x.Targets[2] = S('https://learn.example/a'); }), D, '$.Targets[2].Name: expected a hostname');
  refused(edit((x) => { x.Targets[2] = { Kind: 'url', Name: 'learn.example' }; }), D, '$.Targets[2].Kind: expected "app" or "site"');
  refused(edit((x) => { x.Snapshot.AppsRanking[0].Seconds = 1100; }), D, '$.Snapshot.AppsRanking[0]: does not match Timeline');
});

test('snapshot inside V2: every field, no nulls, no extra identity, whole seconds, privacy and reasons kept', () => {
  const D = '2026-12-04', f = 'filtered-apps-2026-12-04.json';
  const edit = (fn: (x: J) => void) => { const x = ex(f); fn(x); return x; };
  refused(edit((x) => { x.Snapshot.Details[0].App = 'Ａpp'; }), D, '$.Snapshot.Details[0]: unexpected field');
  refused(edit((x) => { x.Snapshot.Unified.Timeline[0].Title = 't'; }), D, '$.Snapshot.Unified.Timeline[0]: unexpected field');
  refused(edit((x) => { x.Snapshot.Unified.Ranking[0].Url = 'u'; }), D, '$.Snapshot.Unified.Ranking[0]: unexpected field');
  refused(edit((x) => { x.Snapshot.Host = 'h'; }), D, '$.Snapshot: unexpected field');
  refused(edit((x) => { x.Snapshot.Unified.Timeline = null; }), D, '$.Snapshot.Unified.Timeline: expected array');
  refused(edit((x) => { x.Snapshot.Unified.CategorySeconds = null; }), D, '$.Snapshot.Unified.CategorySeconds: expected object');
  refused(edit((x) => { delete x.Snapshot.AppsRanking; }), D, '$.Snapshot.AppsRanking: missing');
  refused(edit((x) => { x.Snapshot.Details[1].Start = '2026-12-04T09:00:00.5+08:00'; }), D, '$.Snapshot.Details[1].Start: expected whole seconds');
  refused(edit((x) => { x.Snapshot.Details[1].Reason = 12; }), D, '$.Snapshot.Details[1].Reason: expected 0..11');
  refused(edit((x) => { x.Snapshot.Details[1].Reason = 11; }), D, '$.Snapshot.Unified.Timeline[0]: identity outside a counted Detail');
  refused(edit((x) => { x.Snapshot.Unified.Timeline[0].App = 'a.b'; }), D, '$.Snapshot.Unified.Timeline[0].App: invalid app name');
  refused(edit((x) => { x.Snapshot.Unified.Date = '2026-12-05'; }), D, '$.Snapshot.Unified.Date: not the requested date');
});

test('hours are checked bucket by bucket on V2 (Zone offsets); V1 checks only the sum', () => {
  const D = '2026-12-04', f = 'filtered-apps-2026-12-04.json';
  const x = ex(f); x.Snapshot.Unified.HourlySeconds[9] = 1200; x.Snapshot.Unified.HourlySeconds[10] = 600;
  refused(x, D, '$.Snapshot.Unified.HourlySeconds[9]: does not match Timeline');
  assert.deepEqual(reconcile(parseShape(x, D)), ['$.Snapshot.Unified.HourlySeconds[9]: does not match Timeline', '$.Snapshot.Unified.HourlySeconds[10]: does not match Timeline']);
  assert.equal(parseSnapshot(asV1(x), D).version, 1);
});

test('zone: stretches, offsets, date, cover, and times that must carry the stretch offset', () => {
  const D = '2026-12-04', f = 'filtered-apps-2026-12-04.json';
  const edit = (fn: (x: J) => void) => { const x = ex(f); fn(x); return x; };
  const Z0 = 1796313600, Z1 = 1796400000;
  refused(edit((x) => { x.Zone = []; }), D, '$.Zone: expected at least one stretch');
  refused(edit((x) => { x.Zone = null; }), D, '$.Zone: expected array');
  refused(edit((x) => { x.Zone[0].Name = 'Asia/Shanghai'; }), D, '$.Zone[0]: unexpected field');
  refused(edit((x) => { x.Zone[0].Offset = 28830; }), D, '$.Zone[0].Offset: not a whole-minute offset');
  refused(edit((x) => { x.Zone[0].Offset = 86400; }), D, '$.Zone[0].Offset: not a whole-minute offset');
  refused(edit((x) => { x.Zone[0].Start = 1796313600.5; }), D, '$.Zone[0].Start: expected integer');
  refused(edit((x) => { x.Zone[0].End = Z0; }), D, '$.Zone[0]: End must be after Start');
  refused(edit((x) => { x.Zone = [{ Start: Z0, End: Z0 + 3600, Offset: 28800 }, { Start: Z0 + 3600, End: Z1, Offset: 28800 }]; }), D, '$.Zone[1]: adjacent stretch with the same offset');
  refused(edit((x) => { x.Zone = [{ Start: Z0, End: Z0 + 7200, Offset: 28800 }, { Start: Z0 + 3600, End: Z1, Offset: 32400 }]; }), D, '$.Zone[1]: stretches overlap or are out of order');
  refused(edit((x) => { x.Zone[0].End = Z1 - 60; }), D, '$.Zone: does not cover exactly the Details');
  refused(edit((x) => { x.Zone[0].Offset = 25200; }), D, '$.Zone[0]: not on the requested date');
  // A split the times do not show: the 09:00–09:30 part carries +08:00, not +09:00.
  const split = (x: J) => { x.Zone = [{ Start: Z0, End: Z0 + 9 * 3600, Offset: 28800 }, { Start: Z0 + 9 * 3600, End: Z1, Offset: 25200 }]; };
  // The boundary itself is in the second stretch, so the first Detail's End must carry +07:00 too.
  assert.deepEqual(reconcile(parseShape(edit(split), D)).slice(0, 2), ['$.Snapshot.Details[0].End: offset differs from Zone', '$.Snapshot.Details[1].Start: offset differs from Zone']);
});

test('check-sample: V2 directory, --v2 refuses V1, output names files by position only', () => {
  const run = (...a: string[]) => spawnSync(process.execPath, ['--experimental-strip-types', 'scripts/check-sample.ts', ...a], { cwd: root, encoding: 'utf8' });
  const ok = run('test/fixtures/v2/examples');
  assert.equal(ok.status, 0, ok.stdout);
  assert.match(ok.stdout, /summary: files=9 accepted=9 rejected=0 unreadableDirs=0 v2=9\n$/);
  assert.ok(!/fixtures|\.json|learn|Ａ|𝐀|Inkbird/u.test(ok.stdout), 'no paths or names');
  const strict = run('--v2', 'test/fixtures/backend');
  assert.equal(strict.status, 1);
  assert.match(strict.stdout, /#1: REJECTED \$\.Version: missing/);
  const v1 = run('test/fixtures/backend');
  assert.equal(v1.status, 0);
  assert.ok(!v1.stdout.includes('v2'), 'V1 output unchanged');
});
