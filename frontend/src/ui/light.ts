// The light outside, in which every page lies from top to foot. It follows the
// clock and the season: one family of colours at a time, dark from sunset to
// sunrise, and stars once the last glow is gone; or it stays as it was told:
// at noon, shortly before sunset, or at midnight.
// styles.css turns what is set here into sky, sun and moon.

import { css, reducedMotion } from './dom.ts';
import { colours, HOME, type Theme, type Tint } from './tint.ts';

/** How the user wants the window: light and dark by the sun, as Windows has it, or always the one; and the colours of both. 'dusk' is light and wears the day's. */
export type Mode = 'sky' | 'system' | 'day' | 'dusk' | 'night';
export interface Style { mode: Mode; day: Tint; night: Tint }
export const PLAIN: Style = { mode: 'sky', day: HOME, night: HOME };

/** As it stands in the address, where the window process puts it: "sky.222-100.222-100". */
export const styleText = (s: Style): string => [s.mode, ...[s.day, s.night].map((t) => `${t.hue}-${t.rich}`)].join('.');
export function readStyle(text: string | null): Style {
  const m = /^(sky|system|day|dusk|night)\.(\d{1,3})-(\d{1,3})\.(\d{1,3})-(\d{1,3})$/.exec(text ?? ''), n = m ? m.slice(2).map(Number) as [number, number, number, number] : null;
  if (!n || n[0] > 359 || n[2] > 359 || n[1] > 150 || n[3] > 150) return PLAIN;
  return { mode: m![1] as Mode, day: { hue: n[0], rich: n[1] }, night: { hue: n[2], rich: n[3] } };
}

const RAD = Math.PI / 180, DAY = 86400, YEAR = 365.2422 * DAY, MONTH = 29.530588853 * DAY;
/** A winter solstice and a new moon to count from. */
const SOLSTICE = Date.UTC(2000, 11, 21, 13, 37) / 1000, NEW_MOON = Date.UTC(2000, 0, 6, 18, 14) / 1000;

/**
 * Sunrise and sunset in hours. Where the window stands is not known, so they
 * are those of 34° north with noon at twelve; the window process has the same
 * (desktop/internal/ui/light.go) for its first moment.
 */
export function sunTimes(t: number): [rise: number, set: number] {
  const tilt = -23.44 * RAD * Math.cos((2 * Math.PI * (t - SOLSTICE)) / YEAR), lat = 34 * RAD;
  const half = Math.acos((Math.sin(-0.83 * RAD) - Math.sin(lat) * Math.sin(tilt)) / (Math.cos(lat) * Math.cos(tilt))) / RAD / 15;
  return [12 - half, 12 + half];
}

/** How far the moon is on its way: 0 new, .25 first quarter, .5 full. */
export const moonAge = (t: number): number => (((t - NEW_MOON) % MONTH) + MONTH) % MONTH / MONTH;

/** When, and the colours at the top, in the middle and at the foot of the window. */
type Stop = readonly [at: number, top: string, middle: string, foot: string];
/** By the part of the day that has passed. */
const BY_DAY: readonly Stop[] = [
  [0, '#b9bfe5', '#d9d2e6', '#ecdfe8'], [0.07, '#b6c9ec', '#dadcee', '#f0e7ee'], [0.18, '#abd6f1', '#d5ebf7', '#f1f8fb'], [0.45, '#a4d5f3', '#cde8f8', '#ebf6fd'],
  [0.72, '#a8d5f0', '#d2e8f4', '#eef6fa'], [0.86, '#b3cbea', '#d9ddeb', '#f1ecee'], [0.94, '#bdbfe5', '#dfd1e2', '#f4e4e3'], [1, '#b3addb', '#d7c1d6', '#efd9d8'],
];
/** How much of the day has passed in the light that 'dusk' keeps. Not much earlier: test/tint.test.ts would count the sun as high and ask for noon's grey, which is not what is drawn there. */
const DUSK = 0.97;
/** By the hours since sunset, and backwards towards sunrise. */
const BY_NIGHT: readonly Stop[] = [
  [0, '#36437b', '#414577', '#454872'], [0.6, '#2b386b', '#384173', '#3b426f'], [1.5, '#212d5b', '#2c3868', '#2f3a65'], [3, '#172149', '#202d58', '#202c53'], [5, '#131c3e', '#1b274e', '#1b2648'],
];

/** `p` of the way from one #rrggbb to another. */
export function mix(a: string, b: string, p: number): string {
  const at = (c: string, i: number) => parseInt(c.slice(i, i + 2), 16);
  return `#${[1, 3, 5].map((i) => Math.round(at(a, i) + (at(b, i) - at(a, i)) * p).toString(16).padStart(2, '0')).join('')}`;
}

function between(stops: readonly Stop[], x: number): [string, string, string] {
  const next = stops.findIndex((s) => s[0] >= x), i = next < 0 ? stops.length - 1 : next, a = stops[Math.max(i - 1, 0)]!, b = stops[i]!;
  const p = b === a ? 0 : Math.min((x - a[0]) / (b[0] - a[0]), 1);
  return [mix(a[1], b[1], p), mix(a[2], b[2], p), mix(a[3], b[3], p)];
}

export interface Light {
  dark: boolean;
  /** Colours of the window; the title bar takes the first. */
  top: string; middle: string; foot: string;
  rise: number; set: number;
  /** How high the sun stands, or by night the moon: 0 at the horizon, 1 at its highest. */
  up: number;
  /** 0 none, 1 all of them. */
  stars: number;
  /** The colours of all that lies in it, by name. */
  paint: Record<string, string>;
}

/** The light at an hour of the clock (0–24) on the day of epoch second `t`; `system`: Windows is set to dark. */
export function lightAt(hour: number, t: number, style: Style = PLAIN, system = false): Light {
  const [rise, set] = sunTimes(t), dark = style.mode === 'sky' ? hour < rise || hour >= set : style.mode === 'system' ? system : style.mode === 'night';
  // Told to stay, a day stays at noon and a night at midnight.
  if (style.mode !== 'sky') hour = dark ? 0 : 12;
  const since = (hour - set + 24) % 24, until = (rise - hour + 24) % 24, day = style.mode === 'dusk' ? DUSK : (hour - rise) / (set - rise), theme: Theme = dark ? 'night' : 'day', { sky, paint } = colours(theme, style[theme]);
  const [top, middle, foot] = (dark ? between(BY_NIGHT, Math.min(since, until)) : between(BY_DAY, day)).map(sky) as [string, string, string];
  return {
    dark, top, middle, foot, rise, set, paint,
    up: Math.sin(Math.PI * (dark ? since / (since + until) : day)),
    stars: dark ? Math.min(Math.max((Math.min(since, until) - 0.7) / 1.6, 0), 1) : 0,
  };
}

/** The hour the clock shows at an epoch millisecond, in a time zone or here. */
export function hourAt(ms: number, zone?: string): number {
  const [h, m] = new Date(ms).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23', ...(zone ? { timeZone: zone } : {}) }).split(':').map(Number);
  return h! + m! / 60;
}

/** Lays the page in a light, or a picture of it. */
export function shine(l: Light, el: HTMLElement = document.documentElement): void {
  el.classList.toggle('dark', l.dark);
  el.classList.toggle('light', !l.dark);
  css(el, {
    ...Object.fromEntries(Object.entries(l.paint).map(([name, c]) => [`--${name}`, c])),
    '--top': l.top, '--middle': l.middle, '--foot': l.foot, '--rise': l.rise.toFixed(3), '--set': l.set.toFixed(3),
    // The low sun is warm, and rises and sinks faster than it crosses the noon.
    '--up': Math.pow(l.up, 0.8).toFixed(3), '--glow': `${l.dark ? 0 : (Math.pow(1 - l.up, 2.2) * 100).toFixed(1)}%`, '--stars': l.stars.toFixed(2),
  });
}

/** Hears of the colour at the top of the window, for what lies outside the page. */
export type Tell = (top: string, dark: boolean) => void;

export interface Sky {
  readonly style: Style;
  /** Another style, at once. */
  wear(style: Style): void;
  /** Takes one listener, told now and at every change. */
  tell(cb: Tell): void;
}

/** Keeps the window in the light of the present: at once, and from then on by the clock. */
export function follow(style: Style, clock: () => number = Date.now, zone?: string): Sky {
  let is: Light | null = null, listener: Tell | null = null;
  const system = matchMedia('(prefers-color-scheme: dark)');
  const look = (own = false) => {
    const ms = clock(), was = is, l = lightAt(hourAt(ms, zone), ms / 1000, style, system.matches);
    if (!own && was && was.top === l.top && was.foot === l.foot && was.up === l.up) return;
    is = l;
    // Dusk and dawn themselves: the whole window turns slowly, whatever is on it.
    if (was && was.dark !== l.dark && document.startViewTransition && !reducedMotion()) {
      css(document.documentElement, { '--turn': own ? '.3s' : '1.2s' });
      const turn = document.startViewTransition(() => shine(is!));
      for (const p of [turn.ready, turn.finished]) p.catch(() => {});
    } else shine(l);
    if (l.top !== was?.top || l.dark !== was.dark) listener?.(l.top, l.dark);
  };
  look();
  const seen = () => { if (document.visibilityState === 'visible') look(); };
  window.setInterval(seen, 60000);
  document.addEventListener('visibilitychange', seen);
  system.addEventListener('change', () => look(style.mode === 'system'));
  return {
    get style() { return style; },
    wear(next) { style = next; look(true); },
    tell(cb) { listener = cb; cb(is!.top, is!.dark); },
  };
}

/** The window before its page is there: its colour when light, which is that of dusk for one who keeps it, and when dark. */
export const panes = (s: Style): Record<Theme, string> => ({ day: lightAt(12, 0, { ...s, mode: s.mode === 'dusk' ? 'dusk' : 'day' }).middle, night: lightAt(0, 0, { ...s, mode: 'night' }).middle });
