// How long something lasted. The rules are those of ui/format.ts, which the
// tests hold this to: to the nearest minute, under a minute in seconds, and
// from a hundred hours on in whole hours. The English units are abbreviations,
// which have no plural.

import { both, words } from './words.ts';

const unit = words({
  seconds: both('秒', 'sec'),
  minutes: both('分钟', 'min'),
  /** Minutes where they follow hours, or stand beside a number set apart. */
  minute: both('分', 'min'),
  hours: both('小时', 'h'),
});

/** From here on sums are in whole hours. */
const LONG = 100 * 60;

export type Part = readonly [value: number, unit: string];

/** The numbers of a duration with their units, for where the two are set apart. `long`: minutes from which on there are whole hours only. */
export function durationParts(sec: number, long: number = LONG): Part[] {
  if (long === LONG && sec > 0 && sec < 60) return [[sec, unit.seconds]];
  const n = Math.round(sec / 60), whole = n >= long;
  const hours = whole ? Math.round(n / 60) : Math.floor(n / 60), minutes = whole ? 0 : n % 60;
  return [...(hours ? [[hours, unit.hours] as const] : []), ...(minutes || !hours ? [[minutes, unit.minute] as const] : [])];
}

/** A duration in words: "3 小时 11 分", "3 h 11 min". */
export function duration(sec: number): string {
  if (sec > 0 && sec < 60) return `${Math.max(Math.round(sec), 1)} ${unit.seconds}`;
  const n = Math.round(sec / 60);
  if (n >= LONG) return `${Math.round(n / 60)} ${unit.hours}`;
  if (n < 60) return `${n} ${unit.minutes}`;
  return n % 60 ? `${Math.floor(n / 60)} ${unit.hours} ${n % 60} ${unit.minute}` : `${n / 60} ${unit.hours}`;
}
