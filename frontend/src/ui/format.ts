// Display formatting. Durations round to the nearest minute; under a minute they show seconds.

import { lengthOf, spanOf, type Span } from '../data/stats.ts';
import { safeText } from '../data/text.ts';
import { addDays, monthDay, pad } from '../data/time.ts';
import { dayName, monthName, monthOfYear, weekdayName, yearName } from '../i18n/date.ts';
import { duration, durationParts } from '../i18n/duration.ts';
import { language } from '../i18n/lang.ts';
import { plural } from '../i18n/plural.ts';
import { both, words } from '../i18n/words.ts';
import { h } from './dom.ts';

export { dayName, monthName, safeText, weekdayName };

const minutes = (sec: number) => Math.round(sec / 60);

/** The number a page is about stays in minutes up to here. */
const BIG = 1000 * 60;

export const fmtDur: (sec: number) => string = duration;

/** The same duration with its numbers set apart from the units. */
export function dur(sec: number): HTMLElement {
  return h('span', { class: 'dur' }, durationParts(sec).map(([v, u]) => [h('b', null, v), h('i', null, u)]));
}

/** The number a page is about. */
export function big(sec: number): HTMLElement {
  const short = sec > 0 && !minutes(sec);
  return h('strong', null, durationParts(sec, BIG).map(([v, u]) => [short ? '<1' : v, h('i', null, u)]));
}

/** Largest-remainder percentages that always sum to 100 (or 0). */
export function percents(vals: number[]): number[] {
  const tot = vals.reduce((a, b) => a + b, 0);
  if (!tot) return vals.map(() => 0);
  const raw = vals.map((v) => (v * 100) / tot);
  const fl = raw.map(Math.floor);
  let left = 100 - fl.reduce((a, b) => a + b, 0);
  raw.map((v, i) => [v - fl[i]!, i] as const).sort((a, b) => b[0] - a[0]).forEach(([, i]) => { if (left > 0) { fl[i]!++; left--; } });
  return fl;
}

/**
 * The seconds to tell for the parts of a whole, so that their minutes do not
 * add up to something else than the whole's: each part keeps the minute below
 * or above its own, those with the most left over the one above. A part under a
 * minute is told in seconds, as it is.
 */
export function apportion(parts: readonly number[]): number[] {
  const whole = parts.reduce((a, b) => a + b, 0), brief = parts.reduce((a, b) => (b < 60 ? a + b : a), 0);
  const out = parts.map((s) => (s < 60 ? s : s - (s % 60)));
  let left = minutes(minutes(whole) * 60 - brief) - out.reduce((a, b) => (b < 60 ? a : a + b / 60), 0);
  parts.map((s, i) => [s < 60 ? 0 : s % 60, i] as const).sort((a, b) => b[0] - a[0]).forEach(([over, i]) => { if (left > 0 && over) { out[i]! += 60; left--; } });
  return out;
}

/** "09:06" of seconds on a day's clock. */
export const clock = (sec: number): string => `${pad(Math.floor(sec / 3600))}:${pad(Math.floor(sec / 60) % 60)}`;

const t = words({
  through: both((a: string, b: string) => `${a}到${b}`, (a: string, b: string) => `${a} – ${b}`),
  dated: both((day: string, week: string) => `${day} ${week}`, (day: string, week: string) => `${week}, ${day}`),
  days: both((n: number) => `${n}天`, (n: number) => plural(n, 'day', 'days')),
  daysBefore: both((n: number) => `前${n}天`, (n: number) => `the ${plural(n, 'day', 'days')} before`),
  /** Of a day, a week, a month and a year: the one with today in it, and the one before. */
  present: both((at: number) => ['今天', '这周', '这个月', '今年'][at]!, (at: number) => ['Today', 'This week', 'This month', 'This year'][at]!),
  last: both((at: number) => ['昨天', '上周', '上个月', '去年'][at]!, (at: number) => ['Yesterday', 'Last week', 'Last month', 'Last year'][at]!),
  /** The span before, as it is said in the middle of a sentence. */
  previous: both((at: number) => ['昨天', '上周', '上个月', '去年'][at]!, (at: number) => ['yesterday', 'last week', 'last month', 'last year'][at]!),
  before: both((at: number) => ['前一天', '前一周', '前一个月', '前一年'][at]!, (at: number) => ['the day before', 'the week before', 'the month before', 'the year before'][at]!),
});

/** "12月22日到1月3日", "Dec 22 – Jan 3". */
export const through = (from: string, to: string): string => t.through(from, to);

/** "12月22日 周二", "Tue, Dec 22". */
export const datedDay = (date: string, today: string): string => t.dated(dayName(date, today), weekdayName(date));

/**
 * The first and last day of a span: "10月27日到11月2日", "Oct 27 – Nov 2".
 * `first` and `last`: the days whose years theirs are held against. English
 * tells a year both share once, after the end: "Oct 27 – Nov 2, 2025".
 */
export function fromTo(from: string, to: string, first: string, last: string): string {
  if (language() === 'en' && from.slice(0, 4) === to.slice(0, 4)) return through(dayName(from, from), dayName(to, first));
  return through(dayName(from, first), dayName(to, last));
}

/** Two days, the month told once where they share it: "12月22日到28日", "Dec 22–28". `first` and `last` as for `fromTo`. */
function stretch(from: string, to: string, first: string, last: string): string {
  if (from.slice(0, 7) !== to.slice(0, 7)) return fromTo(from, to, first, last);
  const head = dayName(from, first), day = monthDay(to).day;
  if (language() !== 'en') return through(head, `${day}日`);
  const [date, year] = head.split(', ');
  return `${date}–${day}${year ? `, ${year}` : ''}`;
}

/** What a span is called, its dates where that does not say them, and what the one before it is called. */
export function spanName(span: Span, today: string): { name: string; more: string; then: string } {
  const { by, from, to, now } = span;
  if (by === 'range') {
    // With both years where they differ: one alone would seem to hold for both.
    const years = from.slice(0, 4) !== to.slice(0, 4);
    return { name: stretch(from, to, years ? '' : today, years ? '' : to), more: t.days(lengthOf(span)), then: t.daysBefore(lengthOf(span)) };
  }
  const last = addDays(to, 1) === spanOf(by, today, today).from;
  const at = ['day', 'week', 'month', 'year'].indexOf(by);
  const dates = by === 'day' ? datedDay(from, today) : by === 'week' ? stretch(from, to, today, to) : by === 'month' ? monthOfYear(from) : yearName(from);
  const word = now ? t.present(at) : last ? t.last(at) : '';
  return { name: word || dates, more: word ? dates : '', then: now ? t.previous(at) : t.before(at) };
}

/** One or two characters for a name's tile. */
export function monogram(name: string, kind: 'app' | 'site'): string {
  const t = safeText(name);
  if (kind === 'site') {
    const labels = t.split('.').filter((l) => l && l !== 'www');
    const main = labels[0] ?? t;
    return ([...main][0] ?? '?').toUpperCase();
  }
  const words = t.split(/\s+/).filter((w) => /^[A-Za-z0-9]/.test(w));
  if (words.length >= 2) return (words[0]![0]! + words[1]![0]!).toUpperCase();
  return ([...t][0] ?? '?').toUpperCase();
}
