// The colours the user can choose (src/ui/tint.ts and light.ts): whatever hue
// and however rich, by day, at dusk and by night, words and bars stand out.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { lightAt, panes, PLAIN, readStyle, styleText, sunTimes, type Light, type Style } from '../src/ui/light.ts';
import { bright, colours, HOME, PRESETS, type Tint } from '../src/ui/tint.ts';

const T = Date.parse('2026-12-22T12:00:00Z') / 1000, [RISE, SET] = sunTimes(T);
const contrast = (a: string, b: string) => { const [x, y] = [bright(a), bright(b)].sort((p, q) => q - p) as [number, number]; return (x + 0.05) / (y + 0.05); };
const TINTS: Tint[] = Array.from({ length: 72 }, (_, i) => i * 5).flatMap((hue) => [0, 40, 100, 150].map((rich) => ({ hue, rich })));
/** Lightness and hue in OKLCH. */
function lch(hex: string): [l: number, h: number] {
  const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)) as [number, number, number];
  const [l, m, s] = [0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b, 0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b, 0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b].map(Math.cbrt) as [number, number, number];
  return [0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s, (Math.atan2(0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s, 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s) * 180) / Math.PI];
}
const apart = (a: number, b: number) => Math.abs((((a - b) % 360) + 540) % 360 - 180);
const grey = (hex: string) => { const v = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16)); return Math.max(...v) - Math.min(...v); };
/** The window in a tint at these hours. */
const at = (tint: Tint, ...hours: number[]): Light[] => hours.map((h) => lightAt(h, T, { mode: 'sky', day: tint, night: tint }));
const all = (l: Light) => [l.top, l.middle, l.foot];

test('nothing chosen is lake blue, as it always was', () => {
  for (const hour of [0, 3, 7.2, 9, 12, 15, SET - 0.05, SET + 0.05, 18, 21]) {
    const l = lightAt(hour, T);
    assert.deepEqual(lightAt(hour, T, PLAIN), l);
    assert.deepEqual(l.paint, colours(l.dark ? 'night' : 'day', HOME).paint);
  }
  const { main, ink } = lightAt(12, T).paint;
  assert.deepEqual([main, ink, lightAt(12, T).top.slice(0, 1)], ['#387b92', '#1f2d38', '#']);
  assert.deepEqual([lightAt(0, T).paint.main, PRESETS[0]![1]], ['#62aec8', HOME]);
  // The window process has #cde8f8 and #1b274e for its first moment.
  assert.deepEqual(panes(PLAIN), { day: '#cee8f7', night: '#1b274e' });
});

test('every colour is one a screen can show, and the light stays day or night', () => {
  for (const tint of TINTS) for (const l of at(tint, 0, 6, RISE + 0.01, 9, 12, SET - 0.01, SET + 0.01, 18.5)) {
    const what = `${JSON.stringify(tint)} ${l.dark ? 'night' : 'day'} ${all(l)}`;
    for (const c of [...all(l), ...Object.values(l.paint)]) assert.match(c, /^#[0-9a-f]{6}$/, what);
    for (const c of all(l)) assert.ok(l.dark ? bright(c) < 0.1 : bright(c) > 0.4, what);
  }
});

test('words can be read and bars be seen in every tint, at noon, at dusk and at midnight', () => {
  for (const tint of TINTS) {
    for (const l of at(tint, 12, RISE + 0.01, SET - 0.01, SET + 0.01, 0)) {
      // styles.css has the stronger ones where the sun is low, and the calmer grey where there are stars.
      const { paint } = l, low = !l.dark && l.up < 0.1, words = [low ? 'bolder' : 'bold', low || l.stars ? 'low' : 'grey'];
      const what = (name: string, on: string) => `${JSON.stringify(tint)}, ${l.dark ? 'dark' : 'light'}: ${name} ${paint[name]} on ${on}`;
      for (const on of all(l)) {
        assert.ok(contrast(paint.ink!, on) >= (low ? 6 : 7), what('ink', on));
        for (const word of words) assert.ok(contrast(paint[word]!, on) >= 4.5, what(word, on));
      }
      assert.ok(contrast(paint.main!, l.foot) >= 3, what('main', l.foot));
      assert.ok(contrast(paint.ink!, paint.card!) >= 7 && contrast(paint.bold!, paint.card!) >= 4.5, what('ink', paint.card!));
      assert.ok(contrast('#ffffff', paint.solid!) >= 4.5, what('solid', '#ffffff'));
      assert.ok(contrast('#ffffff', paint.toast!) >= 4.5, what('toast', '#ffffff'));
    }
  }
});

test('the hue is the one asked for, and without richness there is none', () => {
  const main = (hue: number, rich = 100) => colours('day', { hue, rich }).paint.main!, part = (hex: string, i: number) => parseInt(hex.slice(1 + 2 * i, 3 + 2 * i), 16);
  const strongest = (hex: string) => [0, 1, 2].reduce((a, b) => (part(hex, b) > part(hex, a) ? b : a));
  assert.deepEqual([main(25), main(145), main(265)].map(strongest), [0, 1, 2], 'red, green and blue');
  assert.equal(new Set(PRESETS.map(([, t]) => colours('day', t).paint.main)).size, PRESETS.length);
  for (const hue of [0, 90, 222, 300]) {
    for (const theme of ['day', 'night'] as const) assert.ok(grey(colours(theme, { hue, rich: 0 }).paint.main!) <= 2, `${theme} ${hue}`);
    assert.ok(grey(main(hue, 40)) < grey(main(hue, 100)) && grey(main(hue, 100)) <= grey(main(hue, 150)), `${hue}`);
  }
});

test('richer than a screen can show: the same hue and lightness, only less rich', () => {
  for (const theme of ['day', 'night'] as const) for (let hue = 0; hue < 360; hue += 10) {
    const { main, bold } = colours(theme, { hue, rich: 150 }).paint, calm = colours(theme, { hue, rich: 60 }).paint, what = `${theme} ${hue}: ${main} ${bold}`;
    assert.ok(apart(lch(main!)[1], hue) < 3, what);
    for (const [a, b] of [[main, calm.main], [bold, calm.bold]]) assert.ok(Math.abs(lch(a!)[0] - lch(b!)[0]) < 0.006, what);
  }
});

test('noon is in the colour that was chosen; the foot of dawn and dusk is as warm as ever', () => {
  const home = at(HOME, 12, RISE + 0.01, SET - 0.01).map((l) => lch(l.foot)[1]);
  for (let hue = 0; hue < 360; hue += 15) {
    const [noon, dawn, dusk] = at({ hue, rich: 100 }, 12, RISE + 0.01, SET - 0.01) as [Light, Light, Light];
    assert.ok(apart(lch(noon.top)[1], hue) < 25, `noon ${hue}: ${noon.top}`);
    for (const [l, was] of [[dawn, home[1]], [dusk, home[2]]] as const) assert.ok(apart(lch(l.foot)[1], was!) < 6, `${hue}: ${l.foot}`);
  }
});

test('by the sky, as Windows has it, or always the one', () => {
  const style = (mode: Style['mode']): Style => ({ ...PLAIN, mode }), dark = (hour: number, mode: Style['mode'], system = false) => lightAt(hour, T, style(mode), system).dark;
  assert.deepEqual([dark(12, 'sky', true), dark(21, 'sky'), dark(12, 'system', true), dark(21, 'system'), dark(21, 'day', true), dark(12, 'night')], [false, true, true, false, false, true]);
  // One that stays does not go through dusk either.
  assert.deepEqual(lightAt(3, T, style('day')), lightAt(17, T, style('day')));
  assert.equal(lightAt(12, T, style('night')).stars, 1);
  assert.deepEqual(all(lightAt(20, T, style('day'))), all(lightAt(12, T)));
});

test('the choice in the address: read as it was written, anything else is lake blue by the sky', () => {
  for (const s of [PLAIN, { mode: 'night', day: { hue: 0, rich: 0 }, night: { hue: 359, rich: 150 } }, { mode: 'system', day: { hue: 60, rich: 85 }, night: HOME }] as Style[]) assert.deepEqual(readStyle(styleText(s)), s);
  assert.equal(styleText(PLAIN), 'sky.222-100.222-100');
  for (const bad of [null, '', 'sky', 'dusk.222-100.222-100', 'sky.360-100.222-100', 'sky.222-151.222-100', 'sky.222-100.222-151', 'sky.-1-100.222-100', 'sky.222-100', ' sky.222-100.222-100', 'sky.222-100.222-100.1']) assert.deepEqual(readStyle(bad), PLAIN, String(bad));
});
