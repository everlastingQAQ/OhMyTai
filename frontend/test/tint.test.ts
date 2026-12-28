// The colours the user can choose (src/ui/tint.ts and light.ts): whatever hue
// and however rich, by day, at dusk and by night, words and bars stand out.
// And the modes of the window, the kept dusk among them.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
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

/** What has to stand out from what, in one light of one tint. */
function readable(l: Light, tint: Tint): void {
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

test('words can be read and bars be seen in every tint, at noon, at dusk and at midnight', () => {
  for (const tint of TINTS) for (const l of at(tint, 12, RISE + 0.01, SET - 0.01, SET + 0.01, 0)) readable(l, tint);
});

/** The dusk that is kept, in a tint for the day. */
const kept = (day: Tint = HOME, hour = 12, t = T, system = false): Light => lightAt(hour, t, { mode: 'dusk', day, night: { hue: 10, rich: 10 } }, system);

test('the kept dusk: every hue and richness the sliders have can be read', () => {
  for (let hue = 0; hue < 360; hue++) for (let rich = 0; rich <= 150; rich++) readable(kept({ hue, rich }), { hue, rich });
});

test('the kept dusk is light, the same at every hour and season, in the colour of the day and not that of noon', () => {
  const is = ({ top, middle, foot, up, stars, dark, paint }: Light) => ({ top, middle, foot, up, stars, dark, paint }), dusk = is(kept());
  assert.deepEqual([dusk.dark, dusk.stars], [false, 0]);
  for (const day of ['2026-12-22', '2026-03-20', '2026-06-21', '2026-09-23']) for (let hour = 0; hour < 24; hour += 0.5) for (const system of [false, true]) {
    assert.deepEqual(is(kept(HOME, hour, Date.parse(`${day}T12:00:00Z`) / 1000, system)), dusk, `${day} ${hour}`);
  }
  // A low sun, and the sky lilac to pink where noon is blue.
  assert.ok(dusk.up > 0 && dusk.up < 0.1, `${dusk.up}`);
  const noon = lightAt(12, T);
  for (const k of ['top', 'middle', 'foot'] as const) assert.ok(apart(lch(dusk[k])[1], lch(noon[k])[1]) > 40, `${k}: ${dusk[k]} beside ${noon[k]}`);
  assert.deepEqual(all(kept()), ['#b8b6e0', '#dbc9dc', '#f2dfde']);
  const tint = { hue: 140, rich: 130 };
  assert.deepEqual(kept(tint).paint, colours('day', tint).paint);
});

const SHEET = readFileSync(new URL('../src/styles.css', import.meta.url), 'utf8');
/** color-mix(in oklab, a, b p), as the window draws it. */
function inOklab(a: string, b: string, p: number): string {
  const lab = (hex: string) => {
    const [r, g, c] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)) as [number, number, number];
    const [l, m, s] = [0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * c, 0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * c, 0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * c].map(Math.cbrt) as [number, number, number];
    return [0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s, 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s, 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s];
  };
  const other = lab(b), [L, A, B] = lab(a).map((v, i) => v + (other[i]! - v) * p) as [number, number, number];
  const [l, m, s] = [L + 0.3963377774 * A + 0.2158037573 * B, L - 0.1055613458 * A - 0.0638541728 * B, L - 0.0894841775 * A - 1.291485548 * B].map((v) => v ** 3) as [number, number, number];
  return `#${[4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s, -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s, -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s]
    .map((v) => Math.min(Math.max(v, 0), 1)).map((v) => Math.round((v <= 0.0031308 ? v * 12.92 : 1.055 * v ** (1 / 2.4) - 0.055) * 255).toString(16).padStart(2, '0')).join('')}`;
}
/** A colour of the light window as styles.css has it: a plain one, or two mixed by how low the sun is. */
function sheet(name: string, l: Light): string {
  const rule = new RegExp(`\\n  --${name}: ([^;]+);`).exec(SHEET)?.[1];
  assert.ok(rule, `--${name}`);
  const paint = (c: string) => c.replace(/^var\(--(\w+)\)$/, (_, n: string) => l.paint[n]!);
  const m = /^color-mix\(in oklab, ([^ ]+), ([^ ]+) (?:var\(--glow\)|min\(100%, var\(--glow\) \* ([\d.]+)\))\)$/.exec(rule);
  const is = m ? inOklab(paint(m[1]!), paint(m[2]!), Math.min(1, (1 - l.up) ** 2.2 * Number(m[3] ?? 1))) : paint(rule);
  assert.match(is, /^#[0-9a-f]{6}$/, rule);
  return is;
}

test('under a low sun the red of what failed can be read and the ring of the focus seen, in every tint', () => {
  // The kept dusk, and by the sky from where its colours begin to turn until the sun is gone. The
  // top of the window is the darkest a line can be scrolled to.
  const low = [0.86, 0.9, 0.94, 0.97, 0.99, 0.9999].map((f) => ({ mode: 'sky' as const, hour: RISE + (SET - RISE) * f }));
  for (const { mode, hour } of [{ mode: 'dusk' as const, hour: 12 }, ...low]) for (let hue = 0; hue < 360; hue++) for (let rich = 0; rich <= 150; rich += 5) {
    const l = lightAt(hour, T, { mode, day: { hue, rich }, night: HOME }), red = sheet('warm', l), what = `${mode} ${hour.toFixed(2)} ${hue}-${rich}`;
    for (const on of all(l)) assert.ok(contrast(red, on) >= 4.5, `${what}: ${red} on ${on}, ${contrast(red, on).toFixed(2)}`);
    if (mode === 'dusk') for (const on of all(l)) assert.ok(contrast(sheet('ring', l), on) >= 3, `${what}: ring on ${on}`);
  }
  // With the sun high neither is anything but what it was.
  const noon = lightAt(12, T);
  assert.deepEqual([sheet('warm', noon), sheet('ring', noon)], ['#a34a26', noon.paint.main]);
});

test('the other four modes are as they were before there was a fifth', () => {
  const is = (hour: number, mode: Style['mode'], system = false) => { const l = lightAt(hour, T, { ...PLAIN, mode }, system); return [...all(l), l.up.toFixed(3), l.stars.toFixed(2), l.dark]; };
  const noon = ['#a5d5f2', '#cee8f7', '#ecf6fc', '1.000', '0.00', false], midnight = ['#131c3e', '#1b274e', '#1b2648', '1.000', '1.00', true];
  assert.deepEqual(is(16.5, 'sky'), ['#babae2', '#ddcddf', '#f3e1e0', '0.140', '0.00', false]);
  assert.deepEqual(is(21, 'sky'), ['#151e43', '#1d2a53', '#1d294d', '0.785', '1.00', true]);
  assert.deepEqual([is(3, 'day', true), is(3, 'night'), is(16.5, 'system'), is(16.5, 'system', true)], [noon, midnight, noon, midnight]);
});

test('before the page is there: the dusk for whoever keeps it, and the night as it was', () => {
  for (const day of [HOME, { hue: 140, rich: 130 }]) {
    const dusk = panes({ mode: 'dusk', day, night: HOME });
    assert.deepEqual(dusk, { day: kept(day).middle, night: '#1b274e' });
    for (const mode of ['sky', 'system', 'day', 'night'] as const) assert.deepEqual(panes({ mode, day, night: HOME }), { day: lightAt(12, T, { mode: 'day', day, night: HOME }).middle, night: '#1b274e' }, mode);
    assert.notEqual(dusk.day, panes({ mode: 'day', day, night: HOME }).day);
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
  assert.deepEqual([dark(21, 'dusk', true), dark(3, 'dusk')], [false, false]);
  // One that stays does not go through dusk either.
  assert.deepEqual(lightAt(3, T, style('day')), lightAt(17, T, style('day')));
  assert.equal(lightAt(12, T, style('night')).stars, 1);
  assert.deepEqual(all(lightAt(20, T, style('day'))), all(lightAt(12, T)));
});

test('the choice in the address: read as it was written, anything else is lake blue by the sky', () => {
  for (const s of [PLAIN, { mode: 'night', day: { hue: 0, rich: 0 }, night: { hue: 359, rich: 150 } }, { mode: 'system', day: { hue: 60, rich: 85 }, night: HOME }, { mode: 'dusk', day: { hue: 300, rich: 150 }, night: { hue: 5, rich: 0 } }] as Style[]) assert.deepEqual(readStyle(styleText(s)), s);
  assert.equal(styleText(PLAIN), 'sky.222-100.222-100');
  for (const bad of [null, '', 'sky', 'noon.222-100.222-100', 'Dusk.222-100.222-100', 'sky.360-100.222-100', 'sky.222-151.222-100', 'sky.222-100.222-151', 'sky.-1-100.222-100', 'sky.222-100', ' sky.222-100.222-100', 'sky.222-100.222-100.1']) assert.deepEqual(readStyle(bad), PLAIN, String(bad));
});
