// Display formatting. Durations round to the nearest minute; under a minute they show seconds.

import { spanOf, type Span } from '../data/stats.ts';
import { safeText } from '../data/text.ts';
import { addDays, monthDay, pad, weekday } from '../data/time.ts';
import { h } from './dom.ts';

export { safeText };

const minutes = (sec: number) => Math.round(sec / 60);

/** From here on sums are in whole hours: nobody counts the minutes of a month. */
const LONG = 100 * 60;

export function fmtDur(sec: number): string {
  if (sec > 0 && sec < 60) return `${Math.max(Math.round(sec), 1)} 秒`;
  const n = minutes(sec);
  if (n >= LONG) return `${Math.round(n / 60)} 小时`;
  if (n < 60) return `${n} 分钟`;
  return n % 60 ? `${Math.floor(n / 60)} 小时 ${n % 60} 分` : `${n / 60} 小时`;
}

/** The same duration with its numbers set apart from the units. */
export function dur(sec: number): HTMLElement {
  const n = minutes(sec), long = n >= LONG, hh = long ? Math.round(n / 60) : Math.floor(n / 60), mm = long ? 0 : n % 60;
  const pairs: [number, string][] = sec > 0 && sec < 60 ? [[sec, '秒']] : [...(hh ? [[hh, '小时'] as [number, string]] : []), ...(mm || !hh ? [[mm, '分'] as [number, string]] : [])];
  return h('span', { class: 'dur' }, pairs.map(([v, u]) => [h('b', null, v), h('i', null, u)]));
}

/** The number a page is about. */
export function big(sec: number): HTMLElement {
  const n = minutes(sec), long = n >= 10 * LONG, hh = long ? Math.round(n / 60) : Math.floor(n / 60), mm = long ? 0 : n % 60;
  return h('strong', null, hh ? [hh, h('i', null, '小时')] : null, mm || !hh ? [sec > 0 && !n ? '<1' : mm, h('i', null, '分')] : null);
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

/** "周二". */
export const weekdayName = (date: string): string => `周${'日一二三四五六'[weekday(date)]}`;

/** "12月22日", with the year when it is not `today`'s. */
export function dayName(date: string, today: string): string {
  const { month, day } = monthDay(date);
  return `${date.slice(0, 4) === today.slice(0, 4) ? '' : `${date.slice(0, 4)}年`}${month}月${day}日`;
}
export const monthName = (date: string): string => `${monthDay(date).month}月`;

/** "09:06" of seconds on a day's clock. */
export const clock = (sec: number): string => `${pad(Math.floor(sec / 3600))}:${pad(Math.floor(sec / 60) % 60)}`;

/** What a span is called, its dates where that does not say them, and what the one before it is called. */
export function spanName({ by, from, to, now }: Span, today: string): { name: string; more: string; then: string } {
  const last = addDays(to, 1) === spanOf(by, today, today).from;
  const year = from.slice(0, 4), own = year === today.slice(0, 4) ? '' : `${year}年`;
  const [words, dates] = by === 'day' ? [['今天', '昨天'], `${dayName(from, today)} ${weekdayName(from)}`]
    : by === 'week' ? [['这周', '上周'], `${dayName(from, today)}到${from.slice(0, 7) === to.slice(0, 7) ? `${monthDay(to).day}日` : dayName(to, to)}`]
      : by === 'month' ? [['这个月', '上个月'], `${own}${monthName(from)}`] : [['今年', '去年'], `${year}年`];
  const word = now ? words[0]! : last ? words[1]! : '';
  return { name: word || dates, more: word ? dates : '', then: now ? words[1]! : { day: '前一天', week: '前一周', month: '前一个月', year: '前一年' }[by] };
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
