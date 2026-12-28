// S3/S4: one ownership rule, checked against snapshots Go produced
// (test/fixtures/go325, copied from the item 325 archive) and small
// hand-written ones in the same shape (test/fixtures/ties).
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';
import { diagnostic, parseSnapshot, type Snapshot } from '../src/data/contract.ts';
import { buildDay } from '../src/data/model.ts';
import { picker, rowsOf } from '../src/data/stats.ts';
import { daySum } from '../src/data/sums.ts';

const root = join(import.meta.dirname, '..');
const read = (rel: string) => JSON.parse(readFileSync(join(root, 'test/fixtures', rel), 'utf8'));
const load = (rel: string): Snapshot => parseSnapshot(read(rel), rel.slice(-15, -5));
const rows = (s: Snapshot, cat: string | null) => rowsOf(daySum(buildDay(s, 0)).uses, picker(cat, null)).flatMap((r) => [`${r.key}:${r.seconds}`, ...r.sites.map((x) => `  ${x.key}:${x.seconds}`)]);

test('a site belongs to nobody, everything else to its app; www. is a site of its own', () => {
  const s = load('go325/current/rank-2026-12-01.json');
  assert.deepEqual(s.timeline.map((x) => [x.own.merged.key, x.own.app.key]), s.timeline.map((x) => [`site:${x.domain}`, `app:${x.app}`]));
  assert.deepEqual(rows(s, null), ['app:Browser:1800', '  site:www.learn.example:1200', '  site:learn.example:600']);
  assert.deepEqual(rows(load('ties/www-2026-12-04.json'), 'study'), ['app:Browser:1200', '  site:learn.example:600', '  site:www.learn.example:600']);
});

test('what is as long as another keeps one order, whichever came first', () => {
  const s = load('ties/newtie-2026-12-03.json');
  assert.deepEqual(rows(s, null), ['app:𝐀pp:1200', 'app:Ａpp:600']);
  assert.deepEqual(rows(s, 'work'), ['app:𝐀pp:600', 'app:Ａpp:600']);
  assert.deepEqual(rows(load('go325/current/tie-2026-12-01.json'), 'work'), ['app:𝐀pp:600', 'app:Ａpp:600']);
});

test('rule variants stay refused: www. merged by the backend, a dotted app name, reason 12', () => {
  // These are outputs of deliberately changed backend rules, not the current format.
  assert.throws(() => load('go325/variant/rank-www-2026-12-01.json'), (e) => diagnostic(e) === '$.Unified.Ranking[0]: does not match Timeline');
  assert.throws(() => load('go325/variant/name-dot-2026-12-01.json'), (e) => diagnostic(e) === '$.Unified.Timeline[0].App: invalid app name');
  assert.throws(() => load('go325/invalid/reason12-2026-12-01.json'), (e) => diagnostic(e) === '$.Details[0].Reason: expected 0..11');
});

test('check-sample reads directories and compares file dates', () => {
  const run = (...a: string[]) => spawnSync(process.execPath, ['--experimental-strip-types', 'scripts/check-sample.ts', ...a], { cwd: root, encoding: 'utf8' });
  const ok = run('test/fixtures/go325/current', 'test/fixtures/ties');
  assert.equal(ok.status, 0, ok.stdout);
  assert.match(ok.stdout, /summary: files=7 accepted=7 rejected=0 unreadableDirs=0\n$/);
  assert.ok(!/fixtures|\.json|learn|Ａ|𝐀|Browser/u.test(ok.stdout), 'no paths or names');
  const bad = run('test/fixtures/go325/variant');
  assert.equal(bad.status, 1);
  assert.match(bad.stdout, /#1: REJECTED \$\.Unified\.Timeline\[0\]\.App: invalid app name/);
  assert.match(bad.stdout, /MISMATCH \$\.Unified\.Ranking\[0\]: does not match Timeline/);
});
