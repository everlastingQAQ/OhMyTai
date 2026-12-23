// Regressions from the independent re-check of 22c358c.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { ContractError, parseShape, parseSnapshot, reconcile } from '../src/data/contract.ts';
import { fixture } from './helpers.ts';

const D = '2026-12-01';
const day = () => structuredClone(fixture(D, 'backend')) as any;
const pausedDay = () => {
  const x = structuredClone(fixture('2026-12-02', 'backend')) as any;
  x.Details[0].Reason = 5;
  return x;
};

const refused: [string, () => any][] = [
  ['site renamed, total unchanged', () => { const x = day(); x.Unified.Ranking[1].Name = 'extra.example'; return x; }],
  ['app renamed, total unchanged', () => { const x = day(); x.AppsRanking[1].Name = 'Extra Lab'; return x; }],
  ['duplicate app', () => { const x = day(); x.AppsRanking[1].Name = x.AppsRanking[0].Name; return x; }],
  ['missing ranking entry', () => { const x = day(); x.Unified.Ranking.pop(); return x; }],
  ['missing apps entry', () => { const x = day(); x.AppsRanking.pop(); return x; }],
  ['zero-second extra', () => { const x = day(); x.Unified.Ranking.push({ Kind: 'site', Name: 'extra.example', Seconds: 0 }); return x; }],
  ['kind swapped', () => { const x = day(); const r = x.Unified.Ranking.find((u: any) => u.Kind === 'app'); r.Kind = 'site'; r.Name = 'extra.example'; return x; }],
  ['seconds moved between rows', () => { const x = day(); x.Unified.Ranking[0].Seconds += 60; x.Unified.Ranking[1].Seconds -= 60; return x; }],
  ['total off', () => { const x = day(); x.Unified.TotalSeconds += 1; return x; }],
  ['hourly off', () => { const x = day(); x.Unified.HourlySeconds[3] += 60; return x; }],
  ['category renamed', () => { const x = day(); const c = x.Unified.CategorySeconds; c.extra = c.other; delete c.other; return x; }],
  ['counted detail without identity', () => { const x = day(); const i = x.Details.findIndex((d: any) => d.Reason === 9); x.Details[i].Reason = 6; return x; }],
  ['paused day with a site', () => { const x = pausedDay(); x.Unified.Ranking = [{ Kind: 'site', Name: 'extra.example', Seconds: 60 }]; return x; }],
  ['paused day with an app', () => { const x = pausedDay(); x.AppsRanking = [{ Kind: 'app', Name: 'Extra Lab', Seconds: 60 }]; return x; }],
];

test('rankings and totals must agree with the counted Timeline', () => {
  for (const [name, make] of refused) {
    const x = make();
    assert.throws(() => parseSnapshot(x, x.Unified.Date), (e: unknown) =>
      e instanceof ContractError && /^\$[.\[{\w\]}]*$/.test(e.path) && !/extra|Extra|Orbit|Inkbird|learn/.test(e.message), name);
    // The checker sees the same disagreement through the shared check.
    assert.ok(reconcile(parseShape(x, x.Unified.Date)).length > 0, name);
  }
  assert.deepEqual(reconcile(parseSnapshot(pausedDay(), '2026-12-02')), []);
});

test('Go order and values are kept as they are', () => {
  const x = day();
  const s = parseSnapshot(x, D);
  assert.deepEqual(s.ranking.map((u) => [u.kind, u.name, u.seconds]), x.Unified.Ranking.map((u: any) => [u.Kind, u.Name, u.Seconds]));
  assert.deepEqual(s.appsRanking.map((u) => u.name), x.AppsRanking.map((u: any) => u.Name));
});
