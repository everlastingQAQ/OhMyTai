// What a day, a week, a month, a year or any stretch of days adds up to. Pure
// functions over the sums of days (sums.ts) and civil dates; weeks begin on Monday.

import { mostOf, type Kinds } from './categories.ts';
import type { DaySum, Named, Use } from './sums.ts';
import { targetKey } from './target.ts';
import { addDays, clampDate, dayNumber, isDate, weekday } from './time.ts';

/** A day, a week, a month or a year of the calendar. */
export type Unit = 'day' | 'week' | 'month' | 'year';
/** What can be looked at: one of those, or the days from one date through another. */
export type By = Unit | 'range';

export interface Span {
  /** A range of a single day is a day. */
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

/** How many days there are from `from` through `to`. */
export const lengthOf = ({ from, to }: { from: string; to: string }): number => dayNumber(to) - dayNumber(from) + 1;

/** The days from `from` through `to`. */
export function rangeOf(from: string, to: string, today: string): Span {
  return { by: from === to ? 'day' : 'range', from, to, end: to < today ? to : today, now: from <= today && today <= to };
}

/** Short enough that every stretch of use can be listed, not only every day. */
export const listsTimes = (s: Span): boolean => s.by === 'day' || s.by === 'week' || (s.by === 'range' && lengthOf(s) <= 7);

/** What one column of a chart over many days stands for; `whole` unless the span has only a part of it. */
export interface Bucket { from: string; to: string; whole: boolean }

/** A range is drawn by days while they are few, then by weeks, months or years. */
export function unitOf(s: Span): Unit {
  if (s.by !== 'range') return s.by === 'day' ? 'day' : s.by === 'year' ? 'month' : 'day';
  const n = lengthOf(s), months = (Number(s.to.slice(0, 4)) - Number(s.from.slice(0, 4))) * 12 + Number(s.to.slice(5, 7)) - Number(s.from.slice(5, 7)) + 1;
  return n <= 45 ? 'day' : n <= 182 ? 'week' : months <= 60 ? 'month' : 'year';
}

/** The columns of a span longer than a day, cut to it at both ends. */
export function buckets(s: Span, today: string): Bucket[] {
  const unit = unitOf(s), out: Bucket[] = [];
  for (let at = s.from; at <= s.to;) {
    const c = spanOf(unit, at, today);
    out.push({ from: c.from < s.from ? s.from : c.from, to: c.to > s.to ? s.to : c.to, whole: c.from >= s.from && c.to <= s.to });
    at = addDays(c.to, 1);
  }
  return out;
}

/** The day, week, month or year with `at` in it. */
export function spanOf(by: Unit, at: string, today: string): Span {
  const year = at.slice(0, 4), [from, to] = by === 'day' ? [at, at] : by === 'week' ? [monday(at), addDays(monday(at), 6)]
    : by === 'month' ? [monthStart(at), monthEnd(at)] : [`${year}-01-01`, `${year}-12-31`];
  return { by, from, to, end: to < today ? to : today, now: from <= today && today <= to };
}

/**
 * The range as long as this one that comes before or after it, kept between
 * the first recorded day and today; null when there is no further to go.
 */
export function shifted(from: string, to: string, n: 1 | -1, first: string | null, today: string): [string, string] | null {
  if (n > 0 ? to >= today : first !== null && from <= first) return null;
  const long = lengthOf({ from, to });
  let a = addDays(from, n * long), b = addDays(to, n * long);
  if (b > today) [a, b] = [addDays(today, 1 - long), today];
  if (first !== null && a < first) [a, b] = [first, addDays(first, long - 1)];
  return [a, b];
}

/** The same place in the next span or the one before, or today where that lies in it; null when nothing is recorded there. */
export function turned(by: Unit, at: string, n: 1 | -1, first: string | null, today: string): string | null {
  const s = spanOf(by, at, today);
  if (n > 0 ? s.now : first !== null && s.from <= first) return null;
  let to = by === 'day' ? addDays(at, n) : by === 'week' ? addDays(at, 7 * n) : yearsOn(at, n);
  if (by === 'month') {
    const there = spanOf(by, addDays(n > 0 ? s.to : s.from, n), today), same = `${there.from.slice(0, 8)}${at.slice(8)}`;
    to = same <= there.to ? same : there.to;
  }
  return spanOf(by, to, today).now ? today : clampDate(to, first, today);
}

/**
 * The span before, of a range the equally long one; while `s` still runs, only
 * up to the same day of it (`cut`), which then counts up to now.
 */
export function before(s: Span): { from: string; to: string; cut: boolean } {
  const last = addDays(s.from, -1), from = s.by === 'range' ? addDays(s.from, -lengthOf(s)) : spanOf(s.by, last, last).from;
  const same = s.by === 'year' ? yearsOn(s.end, -1) : addDays(from, dayNumber(s.end) - dayNumber(s.from));
  return s.now && same <= last ? { from, to: same, cut: true } : { from, to: last, cut: false };
}

/** Which use counts: a category or a target; null for all of it. */
export type Pick = (u: { category: string; target: { key: string }; app?: string }) => boolean;
export function picker(cat: string | null, target: string | null): Pick | null {
  // The page of an app holds all of its time, the sites looked at in a browser too.
  return cat === null && target === null ? null : (u) => (cat === null || u.category === cat)
    && (target === null || u.target.key === target || (u.app !== undefined && targetKey({ kind: 'app', name: u.app }) === target));
}

export const secondsOf = (uses: readonly Use[], pick: Pick | null = null): number => uses.reduce((n, u) => (!pick || pick(u) ? n + u.seconds : n), 0);
export const totalOf = (days: readonly DaySum[], pick: Pick | null = null): number => days.reduce((n, d) => n + (pick ? secondsOf(d.uses, pick) : d.total), 0);

export interface Site extends Named { seconds: number }
export interface Row extends Named {
  seconds: number;
  /** The one most of the time went to. */
  category: string;
  /** Of a browser with recorded sites: those, the longest first, and the seconds without one. Together they are `seconds`. */
  sites: Site[];
  rest: number;
}

/** The category most of what is picked was in; undefined when nothing is. */
export function categoryOf(uses: readonly Use[], pick: Pick | null): string | undefined {
  const cats = new Map<string, number>();
  for (const u of uses) if (!pick || pick(u)) cats.set(u.category, (cats.get(u.category) ?? 0) + u.seconds);
  return cats.size ? mostOf(cats) : undefined;
}

const longest = (a: Site, b: Site) => b.seconds - a.seconds || (a.key < b.key ? -1 : 1);

/**
 * Apps by time, the most used first. A browser is one row with all of its
 * time; the sites looked at in it are inside that row. The only place where
 * sites and apps are put together: what draws a list takes it as it is.
 */
export function rowsOf(uses: readonly Use[], pick: Pick | null = null): Row[] {
  const rows = new Map<string, Named & { seconds: number; cats: Map<string, number>; sites: Map<string, Site> }>();
  for (const u of uses) {
    if (pick && !pick(u)) continue;
    const app: Named = u.app === undefined ? u.target : { key: targetKey({ kind: 'app', name: u.app }), kind: 'app', name: u.app };
    let r = rows.get(app.key);
    if (!r) rows.set(app.key, (r = { ...app, seconds: 0, cats: new Map(), sites: new Map() }));
    r.seconds += u.seconds;
    r.cats.set(u.category, (r.cats.get(u.category) ?? 0) + u.seconds);
    if (u.app === undefined) continue;
    const site = r.sites.get(u.target.key);
    if (site) site.seconds += u.seconds; else r.sites.set(u.target.key, { ...u.target, seconds: u.seconds });
  }
  return [...rows.values()].map(({ cats, sites, ...r }) => {
    const own = [...sites.values()].sort(longest);
    return { ...r, category: mostOf(cats), sites: own, rest: own.reduce((n, s) => n - s.seconds, r.seconds) };
  }).sort(longest);
}

/** Categories in the order they have. */
export function sharesOf(uses: readonly Use[], k: Kinds): { id: string; seconds: number }[] {
  const out = new Map<string, number>();
  for (const u of uses) out.set(u.category, (out.get(u.category) ?? 0) + u.seconds);
  return [...out].sort(([a], [b]) => k.rank(a) - k.rank(b) || (a < b ? -1 : 1)).map(([id, seconds]) => ({ id, seconds }));
}
