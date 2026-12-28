// Corrections of recorded time, as the page reads them: which stretches a row
// stands for, which corrections touch a day, and which were made as one.
// Pure: times are epoch seconds, [start, end). The background keeps the list
// and applies it (corrections.read, corrections.update).

import type { Interval } from './contract.ts';
import type { DayModel } from './model.ts';

export type Span = readonly [start: number, end: number];

/** `app` is what the time was given to and `name` what that is called; both empty: taken out. */
export interface Correction { id: number; start: number; end: number; app: string; name: string; made: number }
export interface CorrectionsView { rev: number; state: string; corrections: Correction[] }

const object = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);
const count = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v) && v >= 0;
const text = (v: unknown): v is string => typeof v === 'string' && v.length <= 1024;

/** A corrections.read answer; throws on one that does not add up. */
export function correctionsView(raw: unknown): CorrectionsView {
  const { rev, state, corrections } = object(raw) ? raw : {};
  if (!count(rev) || !text(state) || !Array.isArray(corrections)) throw new Error('Invalid corrections');
  return {
    rev, state,
    corrections: corrections.map((c: unknown): Correction => {
      const { id, start, end, app, name, made } = object(c) ? c : {};
      if (!count(id) || !count(start) || !count(end) || end <= start || !text(app) || !text(name) || !count(made)) throw new Error('Invalid correction');
      return { id, start, end, app, name, made };
    }),
  };
}

/**
 * A stretch of a day that the correction `id` took out, and the name of the app
 * most of it was; "" where none of it had counted.
 */
export interface Taken { id: number; start: number; end: number; was: string }

/**
 * What one day.read answer says of corrections, to go with the day it answered:
 * the list's revision it was read at, or an earlier one, and what was taken out,
 * in order of time.
 */
export interface DayCorrections { rev: number; taken: readonly Taken[] }

/** Of day.read's "corrected" stretches, those taken out; what does not add up is left out. */
export const takenParts = (raw: unknown): Taken[] => (Array.isArray(raw) ? raw : []).flatMap((p: unknown): Taken[] => {
  const { id, start, end, app, was } = object(p) ? p : {};
  return count(id) && count(start) && count(end) && end > start && app === '' && (was === undefined || text(was)) ? [{ id, start, end, was: was ?? '' }] : [];
});

export const secondsIn = (spans: readonly Span[]): number => spans.reduce((n, [a, b]) => n + b - a, 0);

/** What of these lies within [from, to). */
export const clip = (spans: readonly Span[], from: number, to: number): Span[] =>
  spans.flatMap(([a, b]): Span[] => (Math.max(a, from) < Math.min(b, to) ? [[Math.max(a, from), Math.min(b, to)]] : []));

export const overlaps = (spans: readonly Span[], from: number, to: number): boolean => spans.some(([a, b]) => a < to && b > from);

/** The day's own time: one stretch, or two where another date lies between. */
export const dayWindows = (day: DayModel): Span[] => {
  const out: [number, number][] = [];
  for (const z of day.snapshot.zone ?? []) {
    const last = out[out.length - 1];
    if (last && last[1] === z.start) last[1] = z.end; else out.push([z.start, z.end]);
  }
  return out;
};

/** The counted time a row shows, of the time of the day its rows are made of. */
export const usesOf = (own: readonly Interval[], row: { start: { t: number }; end: { t: number } }): Interval[] =>
  own.filter((x) => x.start.t >= row.start.t && x.end.t <= row.end.t);

/** One of these, which are in order of time and apart, has a second in [a, b). */
function meets<T>(all: readonly T[], of: (x: T) => Span, a: number, b: number): boolean {
  let lo = 0, hi = all.length;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (of(all[mid]!)[1] <= a) lo = mid + 1; else hi = mid;
  }
  return lo < all.length && of(all[lo]!)[0] < b;
}
/** Counted time of the day lies in [a, b). */
const counted = (day: DayModel, a: number, b: number) => meets(day.snapshot.timeline, (x) => [x.start.t, x.end.t], a, b);
/** Time that was taken out of the day lies in [a, b): it was recorded, and a later correction would have it. */
const takenOut = (day: DayModel, a: number, b: number) => meets(day.snapshot.corrections?.taken ?? [], (t) => [t.start, t.end], a, b);

/**
 * The stretches a correction of these uses has to be made on, so that it holds
 * exactly their time. `uses` are in order, and lie within uses of the day.
 * They are joined across pauses and gaps, which do not count and so stay what
 * they are, but not across time of the day that is counted and not among them
 * (what a picked category hides), nor across time that was taken out (the
 * latest correction wins, so it would come back), nor across time that is not
 * of this day.
 */
export function pieces(day: DayModel, uses: readonly Span[]): Span[] {
  const windows = dayWindows(day);
  const whole = (a: number, b: number) => !windows.length || windows.some(([from, to]) => a >= from && b <= to);
  const out: [number, number][] = [];
  for (const [a, b] of uses) {
    const last = out[out.length - 1];
    if (last && whole(last[0], b) && (a <= last[1] || (!counted(day, last[1], a) && !takenOut(day, last[1], a)))) last[1] = Math.max(last[1], b);
    else out.push([a, b]);
  }
  return out;
}

/** Corrections made in one go: a row that had other time between its own needs several. */
export interface Group { entries: Correction[]; start: number; end: number; app: string; name: string }

export function groups(list: readonly Correction[]): Group[] {
  const by = new Map<string, Group>();
  for (const c of list) {
    const key = `${c.made}\n${c.app}`, g = by.get(key);
    if (!g) by.set(key, { entries: [c], start: c.start, end: c.end, app: c.app, name: c.name });
    else { g.entries.push(c); g.start = Math.min(g.start, c.start); g.end = Math.max(g.end, c.end); }
  }
  return [...by.values()];
}

/** The changes that touch a day, the latest time first, as the timeline lists it. */
export function onDay(day: DayModel, list: readonly Correction[]): Group[] {
  const windows = dayWindows(day);
  return groups(list).filter((g) => g.entries.some((c) => overlaps(windows, c.start, c.end))).sort((a, b) => b.start - a.start || b.end - a.end);
}

/** Whose time a change took out, the app with most of it; "" where the day does not say. */
export function takenBy(g: Group, taken: readonly Taken[]): string {
  const seconds = new Map<string, number>(), ids = new Set(g.entries.map((c) => c.id));
  for (const t of taken) if (t.was && ids.has(t.id)) seconds.set(t.was, (seconds.get(t.was) ?? 0) + t.end - t.start);
  return [...seconds].reduce((most, x) => (x[1] > most[1] ? x : most), ['', 0])[0];
}

/**
 * Whether a row was changed. Time given to an app is among the row's uses;
 * time taken out is no longer there, and marks the row it was cut from: the one
 * it was taken from the middle of, or one of that app which it ends against.
 * `apps` are those of the row.
 */
export function touched(day: DayModel, uses: readonly Span[], apps: readonly string[], list: readonly Correction[]): boolean {
  const first = uses[0]?.[0], last = uses[uses.length - 1]?.[1];
  if (first === undefined || last === undefined) return false;
  /** Between two uses of the row, with nothing else counted around it there. */
  const within = (t: Taken) => uses.some(([, end], i) => {
    const next = uses[i + 1]?.[0];
    return next !== undefined && t.start >= end && t.end <= next && !counted(day, end, next);
  });
  return list.some((c) => !!c.app && overlaps(uses, c.start, c.end))
    || (day.snapshot.corrections?.taken ?? []).some((t) => !!t.was && t.start <= last && t.end >= first && (apps.includes(t.was) || within(t)));
}

// ---------- the two ends of a part ----------

/** A stretch this long is moved along in whole minutes, a shorter one second by second. */
export const LONG = 600;
export const stepOf = (length: number): number => (length >= LONG ? 60 : 1);

/**
 * The next place for an end of [first, last] from `t`, `by` steps later or
 * earlier: a whole step of the clock, or an end of the row.
 */
export function moved(first: number, last: number, t: number, by: number): number {
  const unit = stepOf(last - first), whole = by > 0 ? Math.floor(t / unit) + by : Math.ceil(t / unit) + by;
  return Math.min(last, Math.max(first, whole * unit));
}

/** Where a pointer at this share of the way from `first` to `last` puts an end. */
export function placed(first: number, last: number, share: number): number {
  if (share <= 0) return first;
  if (share >= 1) return last;
  const unit = stepOf(last - first), t = Math.round((first + share * (last - first)) / unit) * unit;
  return Math.min(last, Math.max(first, t));
}
