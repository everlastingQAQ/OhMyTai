// Regressions from the independent re-check of 6ab84e2.
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { chmodSync, copyFileSync, mkdirSync, mkdtempSync, readdirSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { ContractError, diagnostic, parseSnapshot } from '../src/data/contract.ts';
import { clampDate, selectable } from '../src/data/time.ts';
import { fixture } from './helpers.ts';

test('one date range: empty when first is after today, everything lands on today', () => {
  const today = '2026-12-02';
  for (const d of ['2026-11-30', '2026-12-02', '2026-12-03', '2026-12-09']) {
    assert.equal(selectable(d, '2026-12-03', today), false, d);
    assert.equal(clampDate(d, '2026-12-03', today), today, d);
  }
  assert.equal(selectable(today, today, today), true);
  assert.equal(clampDate('2026-12-01', today, today), today);
  assert.equal(selectable('2026-12-01', '2026-11-20', today), true);
  assert.equal(clampDate('2026-11-01', '2026-11-20', today), '2026-11-20');
  assert.equal(clampDate('2026-12-05', null, today), today);
});

test('only errors raised by the contract are reported with their path', () => {
  const x = structuredClone(fixture('2026-12-01', 'backend')) as any;
  x.Unified.Ranking[0].Name = 'https://mockmarker.example/MockMarker';
  let err: unknown;
  try { parseSnapshot(x, '2026-12-01'); } catch (e) { err = e; }
  assert.equal(diagnostic(err), '$.Unified.Ranking[0].Name: invalid app name');
  assert.equal(diagnostic(new ContractError('$.MockMarker', 'MockMarker')), 'invalid data');
  assert.equal(diagnostic(new Error('MockMarker')), 'invalid data');
  assert.equal(diagnostic('MockMarker'), 'invalid data');
});

const root = join(import.meta.dirname, '..');
const dir = 'test/fixtures/checker';
function check(...files: string[]) {
  const r = spawnSync(process.execPath, ['--experimental-strip-types', 'scripts/check-sample.ts', ...files], { cwd: root, encoding: 'utf8' });
  const all = r.stdout + r.stderr;
  assert.ok(!/MockMarker|mockmarker|fixtures|\.json|Error|Unexpected|20261201|2026-02-30/.test(all), all);
  return { status: r.status, lines: r.stdout.trim().split('\n') };
}

test('check-sample refuses broken input without echoing it', () => {
  const cases: [string, string][] = [
    ['broken-json.json', '#1: REJECTED not valid JSON'],
    ['date-not-string.json', '#1: REJECTED $.Unified.Date: expected string'],
    ['date-made-up.json', '#1: REJECTED $.Unified.Date: not a calendar date'],
    ['date-nonexistent.json', '#1: REJECTED $.Unified.Date: not a calendar date'],
    ['bad-name.json', '#1: REJECTED $.Unified.Ranking[0].Name: invalid app name'],
    ['MockMarker-missing.json', '#1: REJECTED cannot read file'],
  ];
  for (const [f, want] of cases) {
    const r = check(join(dir, f));
    assert.equal(r.status, 1, f);
    assert.deepEqual(r.lines, [want], f);
  }
  // A directory stands for its files; names without a date are refused, never echoed.
  const d = check(dir);
  assert.equal(d.status, 1);
  assert.deepEqual(d.lines, [...[1, 2, 3, 4, 5, 6].map((i) => `#${i}: REJECTED file name does not end in a date`),
    'summary: files=6 accepted=0 rejected=6 unreadableDirs=0']);
});

test('check-sample keeps summaries, lists every disagreement and checks several files', () => {
  const ok = check('test/fixtures/backend/2026-12-01.json', 'test/fixtures/backend/2026-12-02.json');
  assert.equal(ok.status, 0);
  assert.deepEqual(ok.lines, [
    '#1: 2026-12-01 total=15719s timeline=9 details=20 ranking=5 apps=4 span=24h', '  reconciled',
    '#2: 2026-12-02 total=0s timeline=0 details=1 ranking=0 apps=0 span=24h', '  reconciled',
  ]);
  const three = check(join(dir, 'three-issues.json'));
  assert.equal(three.status, 1);
  assert.deepEqual(three.lines.slice(1), [
    '  MISMATCH $.Unified.TotalSeconds: does not match Timeline',
    '  MISMATCH $.Unified.Ranking[2]: does not match Timeline',
    '  MISMATCH $.AppsRanking: missing a Timeline identity',
  ]);
  const mixed = check('test/fixtures/backend/2026-12-01.json', join(dir, 'broken-json.json'));
  assert.equal(mixed.status, 1);
  assert.deepEqual(mixed.lines.slice(1), ['  reconciled', '#2: REJECTED not valid JSON']);
  const none = spawnSync(process.execPath, ['--experimental-strip-types', 'scripts/check-sample.ts'], { cwd: root, encoding: 'utf8' });
  assert.equal(none.status, 2);
});

test('check-sample reports a directory it cannot list by position only, and keeps checking', (t) => {
  const tmp = mkdtempSync(join(tmpdir(), 'MockMarker-'));
  const good = join(tmp, 'MockMarker-good');
  const shut = join(tmp, 'MockMarker-shut');
  const empty = join(tmp, 'MockMarker-empty');
  for (const d of [good, shut, empty]) mkdirSync(d);
  copyFileSync(join(root, 'test/fixtures/backend/2026-12-01.json'), join(good, '2026-12-01.json'));
  copyFileSync(join(root, 'test/fixtures/backend/2026-12-02.json'), join(good, '2026-12-02.json'));
  copyFileSync(join(root, 'test/fixtures/backend/2026-12-01.json'), join(shut, '2026-12-01.json'));
  const locked = [join(good, '2026-12-02.json'), shut];
  try {
    for (const x of locked) chmodSync(x, 0o000);
    let open = true;
    try { readdirSync(shut); } catch { open = false; }
    if (open) { t.skip('permissions are not enforced for this user'); return; }
    const r = check(good, shut, 'test/fixtures/backend/2026-12-02.json', empty);
    const all = r.lines.join('\n');
    assert.ok(!all.includes(tmp) && !/scandir|EACCES|at |MockMarker/.test(all), all);
    assert.equal(r.status, 1);
    assert.deepEqual(r.lines.map((x) => x.split(' total=')[0]), [
      '#1: 2026-12-01', '  reconciled',
      '#2: REJECTED cannot read file',
      '#3: REJECTED cannot read directory',
      '#4: 2026-12-02', '  reconciled',
      'summary: files=3 accepted=2 rejected=1 unreadableDirs=1',
    ]);
    // An empty directory is no error and counts no file.
    const none = check(empty);
    assert.equal(none.status, 0);
    assert.deepEqual(none.lines, ['summary: files=0 accepted=0 rejected=0 unreadableDirs=0']);
  } finally {
    chmodSync(shut, 0o700);
    chmodSync(locked[0]!, 0o600);
    rmSync(tmp, { recursive: true });
  }
});
