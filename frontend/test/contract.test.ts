import assert from 'node:assert/strict';
import { test } from 'node:test';
import { ContractError, parseSnapshot, reconcile, validAppName, validHostname } from '../src/data/contract.ts';
import { fixture, snap } from './helpers.ts';

test('valid fixture parses and every aggregate reconciles', () => {
  const s = snap('2026-12-17');
  assert.equal(s.total, 11460);
  assert.equal(s.timeline.length, 7);
  assert.equal(s.details.length, 17);
  assert.deepEqual(reconcile(s), []);
});

test('empty day with null slices parses', () => {
  const s = snap('2026-12-16');
  assert.equal(s.total, 0);
  assert.deepEqual(s.appsRanking, []);
  assert.deepEqual(reconcile(s), []);
});

test('markup in names, bidi domains and unknown category ids are rejected', () => {
  assert.throws(() => snap('2026-12-15'), (e: unknown) => e instanceof ContractError && /invalid app name|hostname|category/.test(e.message));
});

test('backend samples parse and reconcile unchanged', () => {
  for (const d of ['2026-12-01', '2026-12-02']) assert.deepEqual(reconcile(snap(d, 'backend')), [], d);
  assert.deepEqual(reconcile(snap('2026-12-01', 'long')), []);
});

test('a URL where a hostname belongs is refused without echoing it', () => {
  assert.throws(() => snap('2026-12-01', 'url'), (e: unknown) => e instanceof ContractError && !/MARKER|learn|https/.test(e.message));
});

test('an identity inside an anonymous Detail is a contradiction', () => {
  assert.throws(() => snap('2026-12-01', 'mismatch'), /identity outside a counted Detail/);
});

test('name rules follow the published format', () => {
  for (const ok of ['Inkbird Lab', 'Beacon_Notes+2', '飞书', 'Code.exe', 'A'.repeat(96)]) assert.ok(validAppName(ok), ok);
  for (const bad of ['', ' lead', 'a/b', '<b>', 'x'.repeat(97), 'Tab\tName']) assert.ok(!validAppName(bad), bad);
  for (const ok of ['learn.example', 'a-b.example.org', 'xn--fiq228c.example']) assert.ok(validHostname(ok), ok);
  for (const bad of ['example', 'Learn.example', 'a..b', '-a.example', 'a.example/path', 'https://a.example', 'a.123', 'exe.txt.example\u202e.com']) assert.ok(!validHostname(bad), bad);
});

test('the contradiction check is linear in the input size', () => {
  const s = structuredClone(fixture('2026-12-01', 'backend')) as any;
  const n = 40000, start = Date.parse('2026-12-01T00:00:00+08:00') / 1000;
  const iso = (t: number) => new Date((t + 8 * 3600) * 1000).toISOString().slice(0, 19) + '+08:00';
  s.Details = Array.from({ length: n }, (_, i) => ({ Start: iso(start + i * 2), End: iso(start + i * 2 + 2), Reason: 6 }));
  s.Unified.Timeline = Array.from({ length: n }, (_, i) => ({ Start: iso(start + i * 2), End: iso(start + i * 2 + 2), App: 'Inkbird Lab', Domain: '', Category: 'work' }));
  const total = 2 * n;
  s.Unified.TotalSeconds = total;
  s.Unified.HourlySeconds = Array.from({ length: 24 }, (_, h) => Math.max(0, Math.min(3600, total - h * 3600)));
  s.Unified.CategorySeconds = { work: total };
  s.Unified.Ranking = [{ Kind: 'app', Name: 'Inkbird Lab', Seconds: total }];
  s.AppsRanking = [{ Kind: 'app', Name: 'Inkbird Lab', Seconds: total }];
  const t0 = performance.now();
  parseSnapshot(s, '2026-12-01');
  assert.ok(performance.now() - t0 < 1500, 'parse of 40k + 40k entries stays fast');
});

test('broken contract is rejected with a path', () => {
  assert.throws(() => parseSnapshot(fixture('2026-12-14'), '2026-12-14'), (e: unknown) => e instanceof ContractError && e.path.startsWith('$.'));
});

test('rejects wrong date, bad reason, overlap and bad kind', () => {
  const base = () => structuredClone(fixture('2026-12-17')) as any;
  assert.throws(() => parseSnapshot(base(), '2026-12-16'), /not the requested date/);
  let r = base(); r.Details[1].Reason = 12;
  assert.throws(() => parseSnapshot(r, '2026-12-17'), /Reason/);
  r = base(); r.Details[2].Start = r.Details[1].Start;
  assert.throws(() => parseSnapshot(r, '2026-12-17'), /overlap/);
  r = base(); r.Unified.Ranking[0].Kind = 'window';
  assert.throws(() => parseSnapshot(r, '2026-12-17'), /Kind/);
  r = base(); r.Unified.HourlySeconds.pop();
  assert.throws(() => parseSnapshot(r, '2026-12-17'), /24 entries/);
  r = base(); r.Unified.Timeline[0].End = r.Unified.Timeline[0].Start;
  assert.throws(() => parseSnapshot(r, '2026-12-17'), /after Start/);
});

test('reconcile reports mismatches instead of fixing them', () => {
  const s = snap('2026-12-17');
  const was = s.ranking[0]!.seconds;
  s.ranking[0]!.seconds += 60;
  assert.deepEqual(reconcile(s), ['$.Unified.Ranking[0]: does not match Timeline']);
  assert.equal(s.ranking[0]!.seconds, was + 60);
});
