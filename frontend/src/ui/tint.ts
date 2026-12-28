// The colours of the window as the user likes them. All of them are written
// down once, for lake blue; any other choice turns them to its hue in OKLCH,
// where a colour keeps its lightness, so whatever can be read stays readable.

import { both, words } from '../i18n/words.ts';

/** What was chosen for one of the two themes: a hue of the accent (0–359) and how rich all is, in percent. */
export interface Tint { hue: number; rich: number }

export type Theme = 'day' | 'night';
export const HOME: Tint = { hue: 222, rich: 100 };
export const same = (a: Tint, b: Tint): boolean => a.hue === b.hue && a.rich === b.rich;

/** To choose from without a thought. */
const named = words({
  lake: both('湖蓝', 'Lake'), indigo: both('靛蓝', 'Indigo'), lilac: both('丁香', 'Lilac'), rose: both('玫瑰', 'Rose'),
  apricot: both('杏', 'Apricot'), moss: both('苔绿', 'Moss'), pine: both('松绿', 'Pine'), graphite: both('石墨', 'Graphite'),
});
const preset = (id: keyof typeof named, tint: Tint): [string, Tint] => Object.defineProperty(['', tint] as [string, Tint], 0, { enumerable: true, get: () => named[id] });
/** Each name is in the language of the moment it is read. */
export const PRESETS: readonly (readonly [name: string, tint: Tint])[] = [
  preset('lake', HOME), preset('indigo', { hue: 265, rich: 100 }), preset('lilac', { hue: 300, rich: 100 }), preset('rose', { hue: 350, rich: 100 }),
  preset('apricot', { hue: 60, rich: 100 }), preset('moss', { hue: 125, rich: 100 }), preset('pine', { hue: 160, rich: 100 }), preset('graphite', { hue: 240, rich: 14 }),
];

// ---------- the numbers behind a colour ----------
type Lch = [l: number, c: number, h: number];
const RAD = Math.PI / 180;
const turn = (h: number) => ((h % 360) + 360) % 360;
/** The short way round from one hue to another, -180 to 180. */
const way = (from: number, to: number) => turn(to - from + 180) - 180;

function toLch(hex: string): Lch {
  const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)) as [number, number, number];
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b), m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b), s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
  const x = 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s, y = 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s;
  return [0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s, Math.hypot(x, y), turn(Math.atan2(y, x) / RAD)];
}

/** Red, green and blue as light, 0 to 1; outside of that no screen shows them. */
function light([L, c, h]: Lch): number[] {
  const x = c * Math.cos(h * RAD), y = c * Math.sin(h * RAD);
  const l = (L + 0.3963377774 * x + 0.2158037573 * y) ** 3, m = (L - 0.1055613458 * x - 0.0638541728 * y) ** 3, s = (L - 0.0894841775 * x - 1.291485548 * y) ** 3;
  return [4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s, -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s, -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s];
}
const shown = (x: Lch) => light(x).every((v) => v > -0.0005 && v < 1.0005);

/** As rich as asked for, or as a screen can show it. */
function toHex([l, c, h]: Lch): string {
  let most = c;
  if (!shown([l, c, h])) { most = 0; for (let step = c / 2; step > 0.0005; step /= 2) if (shown([l, most + step, h])) most += step; }
  return `#${light([l, most, h]).map((v) => Math.min(Math.max(v, 0), 1)).map((v) => Math.round((v <= 0.0031308 ? v * 12.92 : 1.055 * v ** (1 / 2.4) - 0.055) * 255).toString(16).padStart(2, '0')).join('')}`;
}

/** Brightness as WCAG has it, 0 to 1. */
export const bright = (hex: string): number => light(toLch(hex)).reduce((n, v, i) => n + v * [0.2126, 0.7152, 0.0722][i]!, 0);

// ---------- one hue instead of another ----------
/**
 * Around the ring of hues: how far the sky leans away from the accent and how
 * rich it is next to lake blue, by day and by night, and the lightness and
 * richness of the accent. In between it goes evenly from one to the next.
 */
const RING: readonly (readonly [hue: number, sky: number, rich: number, l: number, c: number, sky: number, rich: number, l: number, c: number])[] = [
  [25, 7, .75, .55, .105, -10, .7, .74, .1], [60, 10, .85, .56, .095, -10, .5, .77, .095], [125, -4, .85, .545, .085, 14, .5, .77, .085], [160, 8, .9, .54, .08, 20, .62, .75, .085],
  [222, 13, 1, .549, .076, 48, 1, .712, .084], [265, 3, .95, .53, .105, 12, 1.05, .72, .1], [300, 2, .85, .53, .1, -2, .95, .73, .095], [350, -2, .75, .55, .105, -15, .85, .74, .1],
];
function around(hue: number): number[] {
  const i = Math.max(RING.findIndex((r) => r[0] > hue), 0), a = RING.at(i - 1)!, b = RING[i]!, p = turn(hue - a[0]) / turn(b[0] - a[0]);
  return a.map((v, k) => v + (b[k]! - v) * p);
}

/** Lake blue's own sky by day and by night, and the pink it goes through early and late, on its way to a peach at the foot. */
const SKY = { day: 235, night: 270 }, PINK = 330;
/** What the sky colours, and what the accent does. */
const PAINT = {
  day: {
    sky: { ink: '#1f2d38', grey: '#44535f', low: '#35424d', more: '#10222b', wash: '#ffffff', card: '#ffffff', toast: '#1f2d38' },
    accent: { main: '#387b92', bold: '#1d4e61', bolder: '#113442', solid: '#387b92', mark: '#387b92' },
  },
  night: {
    sky: { ink: '#eef3fc', grey: '#d8e0f0', low: '#bfcae0', more: '#f3f9ff', wash: '#b0ceff', card: '#2a3760', toast: '#40507f' },
    accent: { main: '#62aec8', bold: '#cfe8f3', bolder: '#cfe8f3', solid: '#2f7890', mark: '#9fd3e6' },
  },
} as const;

export interface Colours {
  /** Turns a colour of lake blue's sky into this one's. */
  sky(hex: string): string;
  /** All others, by name. */
  paint: Record<string, string>;
}

function make(theme: Theme, { hue, rich }: Tint): Colours {
  const { sky: skies, accent } = PAINT[theme], [, ...at] = around(hue), [lean, full, l, c] = (theme === 'day' ? at.slice(0, 4) : at.slice(4)) as [number, number, number, number];
  const base = SKY[theme], own = turn(hue + lean), k = rich / 100, home = toLch(accent.main);
  // Whatever the noon is, dawn and dusk are those that everyone knows.
  const lies = (h: number): number => { const off = way(base, h), part = off / way(base, PINK); return theme === 'night' || part < 0 ? own + off : part > 1 ? h : own + part * way(own, PINK); };
  const sky = (hex: string): string => { const [L, C, h] = toLch(hex); return toHex([L, C * full * k, lies(h)]); };
  const worn = (hex: string): string => { const [L, C, h] = toLch(hex); return toHex([L + (l - home[0]) * (hex === accent.main ? 1 : 0), C * (c / home[1]) * k, hue + way(home[2], h)]); };
  const paint: Record<string, string> = {};
  for (const [name, hex] of Object.entries(skies)) paint[name] = toLch(hex)[1] < 0.002 ? hex : sky(hex);
  for (const [name, hex] of Object.entries(accent)) paint[name] = worn(hex);
  return { sky, paint };
}

const made = new Map<string, Colours>();
/** The colours of a theme in a tint. */
export function colours(theme: Theme, tint: Tint): Colours {
  if (same(tint, HOME)) return { sky: (hex) => hex, paint: { ...PAINT[theme].sky, ...PAINT[theme].accent } };
  const key = `${theme} ${tint.hue} ${tint.rich}`;
  if (made.size > 64) made.clear();
  if (!made.has(key)) made.set(key, make(theme, tint));
  return made.get(key)!;
}
