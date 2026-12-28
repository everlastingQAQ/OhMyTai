// Time with a site is the browser's: it is in the browser's category, on the
// browser's page and one with it in 时间轴. Only the ranking tells sites apart,
// and only inside the browser's row.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { kinds, sorter } from '../src/data/categories.ts';
import { parseSnapshot } from '../src/data/contract.ts';
import { hoursOfDay } from '../src/data/habit.ts';
import { buildDay, sortedDay, type DayModel } from '../src/data/model.ts';
import { categoryOf, picker, rowsOf, sharesOf, totalOf } from '../src/data/stats.ts';
import { stretches, visits } from '../src/data/stretch.ts';
import { daySum, parseSums, sorted, useOf, type DaySum } from '../src/data/sums.ts';
import { v2Day, type Seg } from '../src/demo/v2.ts';
import { apportion } from '../src/ui/format.ts';

const at = (hhmm: string) => Number(hhmm.slice(0, 2)) * 60 + Number(hhmm.slice(3));
const seg = (from: string, to: string, app: string, domain?: string): Seg => ({ s: at(from), e: at(to), r: 6, t: { app, cat: 'other', ...(domain ? { domain } : {}) } });
const DATE = '2026-12-17';
const day: DayModel = buildDay(parseSnapshot(v2Day('Asia/Shanghai', DATE, [
  seg('09:00', '09:12', 'Chrome'), seg('09:12', '09:26', 'Chrome', 'a.example'), seg('09:26', '09:40', 'Chrome', 'b.example'),
  seg('09:40', '09:52', 'Chrome'), seg('10:30', '10:40', 'Edge', 'a.example'), seg('11:00', '11:05', 'Editor'),
], Number.MAX_SAFE_INTEGER), DATE, { v2: true }), Number.MAX_SAFE_INTEGER);

const OWN = 'k0000000a';
const k = kinds([...kinds().all, { id: OWN, name: '查资料', colour: 'lake' }]);
/** The categories the apps are in now; the days were stored with "other". */
const inThese = (of: Record<string, string>) => sorter(k, (name) => of[name] ?? null);
const share = (d: DaySum) => Object.fromEntries(sharesOf(d.uses, k).map((s) => [s.id, s.seconds / 60]));

test("a site's time is in the category its browser is in now", () => {
  for (const [chrome, edge] of [[OWN, 'Study'], ['Uncategorized', 'Work'], ['Entertainment', 'Entertainment']] as const) {
    const sort = inThese({ Chrome: chrome, Edge: edge, Editor: 'Work' }), sum = sorted(daySum(day), sort);
    const want: Record<string, number> = {};
    for (const [id, minutes] of [[chrome, 52], [edge, 10], ['Work', 5]] as const) want[id] = (want[id] ?? 0) + minutes;
    assert.deepEqual(share(sum), want);
    // The day view says the same as the sums, interval by interval.
    assert.deepEqual(daySum(sortedDay(day, sort)), sum);
    // A picked category holds all of the browser's time.
    assert.equal(totalOf([sum], picker(chrome, null)), want[chrome]! * 60);
  }
});

/** Rows as "name minutes", a browser's sites and the time without one under it. */
const listed = (sum: DaySum, pick = picker(null, null)) => rowsOf(sum.uses, pick).map((r) => [`${r.name} ${r.seconds / 60}`, ...r.sites.map((s) => `${s.name} ${s.seconds / 60}`), ...(r.sites.length ? [`rest ${r.rest / 60}`] : [])]);

test('a browser is one row, with its sites inside it and what has none last', () => {
  assert.deepEqual(listed(daySum(day)), [
    ['Chrome 52', 'a.example 14', 'b.example 14', 'rest 24'],
    ['Edge 10', 'a.example 10', 'rest 0'],
    ['Editor 5'],
  ]);
  for (const r of rowsOf(daySum(day).uses)) if (r.sites.length) assert.equal(r.sites.reduce((n, s) => n + s.seconds, r.rest), r.seconds, 'to the second');
});

test('one site in two browsers is one under each, and its own page holds both', () => {
  const sum = sorted(daySum(day), inThese({ Chrome: OWN, Edge: 'Study' }));
  // Each browser's site is in that browser's category, and so is its row.
  assert.deepEqual(rowsOf(sum.uses).map((r) => [r.name, r.category]), [['Chrome', OWN], ['Edge', 'Study'], ['Editor', 'Other']]);
  assert.deepEqual(listed(sum, picker('Study', null)), [['Edge 10', 'a.example 10', 'rest 0']]);
  assert.equal(totalOf([sum], picker('Study', 'site:a.example')), 10 * 60);
  assert.equal(totalOf([sum], picker(OWN, 'site:a.example')), 14 * 60);
  assert.equal(categoryOf(sum.uses, picker(null, 'site:a.example')), OWN);
});

test("a browser's page holds all of its time, its hours too", () => {
  const sum = daySum(day), chrome = picker(null, 'app:Chrome')!;
  assert.equal(totalOf([sum], chrome), 52 * 60);
  assert.equal(totalOf([sum], picker(null, 'app:Edge')), 10 * 60);
  assert.equal(hoursOfDay(sum, chrome)[9], 52 * 60);
  assert.equal(day.snapshot.timeline.filter((x) => chrome(useOf(x))).reduce((n, x) => n + x.end.t - x.start.t, 0), 52 * 60);
  assert.equal(day.snapshot.appsRanking.find((r) => r.name === 'Chrome')!.seconds, 52 * 60, 'as the list of apps says');
  // A site's own page holds only the site, from whichever browser.
  assert.equal(totalOf([sum], picker(null, 'site:a.example')), 24 * 60);
  // And so does its row.
  assert.equal(rowsOf(sum.uses).find((r) => r.key === 'app:Chrome')!.seconds, 52 * 60);
});

test('one stay in a browser is one stretch and one visit, whatever sites were looked at', () => {
  const chrome = day.snapshot.timeline.filter((x) => x.app === 'Chrome');
  assert.deepEqual(stretches(chrome).map((s) => [s.seconds / 60, s.parts.map((p) => p.key)]), [[52, ['app:Chrome']]]);
  assert.equal(visits(chrome, (x) => x.own.app).length, 1);
  assert.deepEqual(stretches(day.snapshot.timeline).map((s) => s.parts[0]!.key), ['app:Chrome', 'app:Edge', 'app:Editor']);
});

test("the background's sums say which browser a site was looked at in", () => {
  const part = parseSums({
    from: DATE, categories: ['other'],
    targets: [{ Kind: 'site', Name: 'a.example', App: 'Chrome' }, { Kind: 'site', Name: 'a.example', App: 'Edge' }],
    days: [{ date: DATE, runs: [0, 180, 180], uses: [0, 0, 0, 60, 1, 0, 0, 120] }],
  }, DATE, DATE);
  const sum = sorted(part.days[0]!, inThese({ Chrome: OWN, Edge: 'Study' }));
  assert.deepEqual(share(sum), { [OWN]: 1, Study: 2 });
  assert.equal(totalOf([sum], picker(null, 'app:Edge')), 120);
  assert.deepEqual(listed(sum), [['Edge 2', 'a.example 2', 'rest 0'], ['Chrome 1', 'a.example 1', 'rest 0']]);
});

test('two names that are one browser are one row with one of each site', () => {
  // The background gives both the name they are called by.
  const part = parseSums({
    from: DATE, categories: ['other'],
    targets: [{ Kind: 'site', Name: 'a.example', App: 'Chrome' }, { Kind: 'site', Name: 'a.example', App: 'Chrome' }, { Kind: 'app', Name: 'Chrome' }],
    days: [{ date: DATE, runs: [0, 420, 420], uses: [0, 0, 0, 60, 1, 0, 0, 120, 2, 0, 0, 240] }],
  }, DATE, DATE);
  assert.deepEqual(listed(part.days[0]!), [['Chrome 7', 'a.example 3', 'rest 4']]);
});

test('time given to another app or left out by hand leaves the sum of what remains', () => {
  // As the background answers it: the middle of the stay on a.example went to the Editor, without its site; a part of b.example is gone.
  const corrected = buildDay(parseSnapshot(v2Day('Asia/Shanghai', DATE, [
    seg('09:00', '09:12', 'Chrome'), seg('09:12', '09:15', 'Chrome', 'a.example'), seg('09:15', '09:19', 'Editor'), seg('09:19', '09:26', 'Chrome', 'a.example'),
    seg('09:26', '09:31', 'Chrome', 'b.example'),
  ], Number.MAX_SAFE_INTEGER), DATE, { v2: true }), Number.MAX_SAFE_INTEGER);
  assert.deepEqual(listed(daySum(corrected)), [['Chrome 27', 'a.example 10', 'b.example 5', 'rest 12'], ['Editor 4']]);
});

test('a browser with no site, a left-out one among them, is a row like any other', () => {
  // What is left out is recorded as the browser's, without a name.
  const none = buildDay(parseSnapshot(v2Day('Asia/Shanghai', DATE, [seg('09:00', '09:12', 'Chrome'), seg('09:12', '09:20', 'Editor')], Number.MAX_SAFE_INTEGER), DATE, { v2: true }), Number.MAX_SAFE_INTEGER);
  assert.deepEqual(rowsOf(daySum(none).uses).map((r) => [r.key, r.seconds, r.sites, r.rest]), [['app:Chrome', 720, [], 720], ['app:Editor', 480, [], 480]]);
});

test('the minutes told of the parts add up to those of the whole', () => {
  const minutes = (sec: number) => Math.round(sec / 60);
  /** What stands there, in seconds: the minutes of what is a minute or longer, the seconds of what is shorter. */
  const shown = (parts: number[]) => apportion(parts).reduce((n, s) => n + (s < 60 ? s : minutes(s) * 60), 0);
  // Three of two and a half minutes are not told as three threes beside eight.
  assert.deepEqual(apportion([150, 150, 150]).map(minutes), [3, 3, 2]);
  assert.deepEqual(apportion([3600, 600, 0]), [3600, 600, 0]);
  assert.deepEqual(apportion([40, 30]), [40, 30]);
  assert.deepEqual(apportion([90, 40]), [60, 40]);
  let seed = 7;
  const next = (n: number) => (seed = (seed * 48271) % 2147483647) % n;
  for (let i = 0; i < 2000; i++) {
    const parts = Array.from({ length: 1 + next(12) }, () => (next(4) ? next(5000) : next(60)));
    const whole = parts.reduce((a, b) => a + b, 0), told = apportion(parts);
    told.forEach((t, k) => assert.ok(parts[k]! < 60 ? t === parts[k] : t % 60 === 0 && Math.abs(t - parts[k]!) < 60, `${parts} -> ${told}`));
    // Where every part is told in minutes they add up to the whole's; seconds beside them leave half a minute at most.
    assert.ok(Math.abs(shown(parts) - minutes(whole) * 60) <= (parts.some((s) => s < 60) ? 30 : 0), `${parts} -> ${told}`);
  }
});
