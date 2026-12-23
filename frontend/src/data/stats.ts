// What a day, a week, a month or a year adds up to. Pure functions over the
// sums of days (sums.ts) and civil dates; weeks begin on Monday.

import { mostOf, type Kinds } from './categories.ts';
import type { DaySum, Named, Use } from './sums.ts';
import { addDays, clampDate, dayNumber, isDate, weekday } from './time.ts';

export type By = 'day' | 'week' | 'month' | 'year';

export interface Span {
  by: By;
  from: string;
  to: string;
  /** The last of its days that has come. */
  end: string;
  /** Today is one of its days. */
  now: boolean;
}

/** 0 = Monday. */
export const dayOfWeek = (date: string): number => (weekday(date) + 6) % 7;
export const monday = (date: string): string => addDays(date, -dayOfWeek(date));
const monthStart = (date: string) => `${date.slice(0, 8)}01`;
const monthEnd = (date: string) => addDays(monthStart(addDays(monthStart(date), 31)), -1);
/** The same date `n` years on; of 29 February the day before. */
function yearsOn(date: string, n: number): string {
  const there = `${Number(date.slice(0, 4)) + n}${date.slice(4)}`;
  return isDate(there) ? there : `${there.slice(0, 8)}28`;
}

/** Every date from `from` through `to`. */
export function dates(from: string, to: string): string[] {
  return Array.from({ length: Math.max(0, dayNumber(to) - dayNumber(from) + 1) }, (_, i) => addDays(from, i));
}

/** The day, week, month or year with `at` in it. */
export function spanOf(by: By, at: string, today: string): Span {
  const year = at.slice(0, 4), [from, to] = by === 'day' ? [at, at] : by === 'week' ? [monday(at), addDays(monday(at), 6)]
    : by === 'month' ? [monthStart(at), monthEnd(at)] : [`${year}-01-01`, `${year}-12-31`];
  return { by, from, to, end: to < today ? to : today, now: from <= today && today <= to };
}

/** The same place in the next span or the one before, or today where that lies in it; null when nothing is recorded there. */
export function turned(by: By, at: string, n: 1 | -1, first: string | null, today: string): string | null {
  const s = spanOf(by, at, today);
  if (n > 0 ? s.now : first !== null && s.from <= first) return null;
  let to = by === 'day' ? addDays(at, n) : by === 'week' ? addDays(at, 7 * n) : yearsOn(at, n);
  if (by === 'month') {
    const there = spanOf(by, addDays(n > 0 ? s.to : s.from, n), today), same = `${there.from.slice(0, 8)}${at.slice(8)}`;
    to = same <= there.to ? same : there.to;
  }
  return spanOf(by, to, today).now ? today : clampDate(to, first, today);
}

/** The span before; while `s` still runs, only up to the same day of it (`cut`), which then counts up to now. */
export function before(s: Span): { from: string; to: string; cut: boolean } {
  const last = addDays(s.from, -1), { from } = spanOf(s.by, last, last);
  const same = s.by === 'year' ? yearsOn(s.end, -1) : addDays(from, dayNumber(s.end) - dayNumber(s.from));
  return s.now && same <= last ? { from, to: same, cut: true } : { from, to: last, cut: false };
}

/** Which use counts: a category or a target; null for all of it. */
export type Pick = (u: { category: string; target: { key: string } }) => boolean;
export function picker(cat: string | null, target: string | null): Pick | null {
  return cat === null && target === null ? null : (u) => (cat === null || u.category === cat) && (target === null || u.target.key === target);
}

export const secondsOf = (uses: readonly Use[], pick: Pick | null = null): number => uses.reduce((n, u) => (!pick || pick(u) ? n + u.seconds : n), 0);
export const totalOf = (days: readonly DaySum[], pick: Pick | null = null): number => days.reduce((n, d) => n + (pick ? secondsOf(d.uses, pick) : d.total), 0);

export interface Row extends Named {
  seconds: number;
  /** The one most of the time went to. */
  category: string;
}

/** Targets by time, the most used first. */
export function rowsOf(uses: readonly Use[], pick: Pick | null = null): Row[] {
  const rows = new Map<string, Named & { seconds: number; cats: Map<string, number> }>();
  for (const u of uses) {
    if (pick && !pick(u)) continue;
    let r = rows.get(u.target.key);
    if (!r) rows.set(u.target.key, (r = { ...u.target, seconds: 0, cats: new Map() }));
    r.seconds += u.seconds;
    r.cats.set(u.category, (r.cats.get(u.category) ?? 0) + u.seconds);
  }
  return [...rows.values()].map(({ cats, ...r }) => ({ ...r, category: mostOf(cats) }))
    .sort((a, b) => b.seconds - a.seconds || (a.key < b.key ? -1 : 1));
}

/** Categories in the order they have. */
export function sharesOf(uses: readonly Use[], k: Kinds): { id: string; seconds: number }[] {
  const out = new Map<string, number>();
  for (const u of uses) out.set(u.category, (out.get(u.category) ?? 0) + u.seconds);
  return [...out].sort(([a], [b]) => k.rank(a) - k.rank(b) || (a < b ? -1 : 1)).map(([id, seconds]) => ({ id, seconds }));
}

/** Average seconds by day of the week and hour, over all days given, used or not. */
export function hoursOf(days: readonly DaySum[], pick: Pick | null): number[][] {
  const out = Array.from({ length: 7 }, () => new Array<number>(24).fill(0)), n = new Array<number>(7).fill(0);
  for (const d of days) {
    const i = dayOfWeek(d.date);
    n[i]!++;
    for (const u of d.uses) if (!pick || pick(u)) out[i]![u.hour]! += u.seconds;
  }
  return out.map((row, i) => row.map((v) => v / (n[i] || 1)));
}
