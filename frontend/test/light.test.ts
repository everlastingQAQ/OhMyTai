// The light of the hour: the sun over the year, the moon over the month, and
// that a window is all day or all night.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { hourAt, lightAt, mix, moonAge, sunTimes, type Light } from '../src/ui/light.ts';

const utc = (s: string) => Date.parse(`${s}Z`) / 1000;
const DAYS = ['2026-12-22', '2026-03-20', '2026-06-21', '2026-09-23'];
/** Brightness as WCAG has it, 0 to 1. */
const bright = (c: string) => [1, 3, 5].map((i) => parseInt(c.slice(i, i + 2), 16) / 255)
  .map((x) => (x <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4)).reduce((n, x, i) => n + x * [0.2126, 0.7152, 0.0722][i]!, 0);

test('sunrise and sunset, the same as the window process has them', () => {
  // desktop/internal/ui/light_test.go has the same reference days.
  const want = [[7.058, 16.942], [5.977, 18.023], [4.79, 19.21], [5.969, 18.031]];
  DAYS.forEach((d, i) => sunTimes(utc(`${d}T12:00:00`)).forEach((x, k) => assert.ok(Math.abs(x - want[i]![k]!) < 0.002, `${d}: ${x}`)));
});

test('the moon is new, half and full when it is', () => {
  for (const [at, age] of [['2026-12-09T00:52:00', 0], ['2026-12-17T05:43:00', 0.25], ['2026-01-03T10:03:00', 0.5], ['2026-12-24T01:28:00', 0.5], ['1999-12-22T17:31:00', 0.5]] as const) {
    const off = Math.abs(moonAge(utc(at)) - age);
    assert.ok(Math.min(off, 1 - off) < 0.025, `${at}: ${moonAge(utc(at))}`);
  }
});

test('one light for the whole window, at every minute of the year', () => {
  for (const d of DAYS) {
    const t = utc(`${d}T12:00:00`), [rise, set] = sunTimes(t);
    let was: Light | null = null, turns = 0;
    for (let min = 0; min <= 1440; min++) {
      const hour = (min / 60) % 24, l = lightAt(hour, t), at = `${d} ${Math.floor(hour)}:${min % 60}`, day = hour >= rise && hour < set;
      assert.equal(l.dark, !day, at);
      for (const c of [l.top, l.middle, l.foot]) {
        assert.match(c, /^#[0-9a-f]{6}$/, at);
        assert.ok(day ? bright(c) > 0.42 : bright(c) < 0.09, `${at}: ${c} is neither day nor night`);
      }
      assert.ok(l.up >= 0 && l.up <= 1 && l.stars >= 0 && l.stars <= 1 && (l.dark || !l.stars), at);
      if (was && was.dark !== l.dark) turns++;
      // Within the day and within the night nothing jumps.
      else if (was) for (const k of ['top', 'middle', 'foot'] as const) for (const i of [1, 3, 5]) assert.ok(Math.abs(parseInt(l[k].slice(i, i + 2), 16) - parseInt(was[k].slice(i, i + 2), 16)) <= 2, `${at}: ${was[k]} to ${l[k]}`);
      was = l;
    }
    assert.equal(turns, 2, 'one dawn and one dusk');
  }
});

test('the sun is highest at noon and on the horizon when it rises and sets, the moon in between', () => {
  const t = utc('2026-12-22T12:00:00'), [rise, set] = sunTimes(t), up = (h: number) => lightAt(h, t).up;
  assert.ok(up(12) > 0.999 && up(0) > 0.999);
  for (const h of [rise, set - 0.001, set]) assert.ok(up(h) < 0.001);
  assert.ok(up(9) < up(10) && up(15) > up(16) && up(18) < up(20) && up(4) > up(6));
  assert.deepEqual([lightAt(set + 0.5, t).stars, lightAt(set + 4, t).stars], [0, 1]);
});

test('colours between two and the hour on a clock', () => {
  assert.deepEqual([mix('#000000', '#ffffff', 0), mix('#000000', '#ffffff', 1), mix('#102030', '#203040', 0.5)], ['#000000', '#ffffff', '#182838']);
  const ms = Date.parse('2026-12-22T12:30:00Z');
  assert.deepEqual([hourAt(ms, 'UTC'), hourAt(ms, 'Asia/Shanghai'), hourAt(ms, 'America/New_York'), hourAt(Date.parse('2026-12-22T16:00:00Z'), 'Asia/Shanghai')], [12.5, 20.5, 7.5, 0]);
});
