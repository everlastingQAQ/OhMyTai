// The window within a day that is looked at: an hour picked out of it, or a
// stretch zoomed into. Its ends are seconds on the day's own clock, so it means
// the same right across a clock change; on a day that reads an hour twice it
// holds both, and time itself is what lies side by side in it.

import type { Interval } from './contract.ts';
import { byHour } from './hours.ts';
import type { DayModel } from './model.ts';
import { dayNumber } from './time.ts';

export interface Within {
  from: number;
  to: number;
  /** The page shows the stretch by itself; else it is an hour picked out of the day. */
  zoomed: boolean;
}

/** No window is narrower than this. */
export const LEAST = 300;
const DAY = 86400;

export const hourWithin = (hour: number): Within => ({ from: hour * 3600, to: (hour + 1) * 3600, zoomed: false });
export const pickedHour = (w: Within | null): number | null => (w && !w.zoomed ? w.from / 3600 : null);

// ---------- moving it ----------

/** A stretch to zoom into: whole minutes, five of them at least, none before `first` nor past midnight. */
export function zoomOn(a: number, b: number, first: number): Within {
  let from = Math.round(Math.min(a, b) / 60) * 60, to = Math.round(Math.max(a, b) / 60) * 60;
  if (to - from < LEAST) {
    from = Math.round(((from + to) / 2 - LEAST / 2) / 60) * 60;
    to = from + LEAST;
  }
  const over = Math.max(0, first - from) - Math.max(0, to - DAY);
  return { from: Math.max(first, from + over), to: Math.min(DAY, to + over), zoomed: true };
}

/** One step closer (1) or back out (-1), around the middle or the picked hour; null when that is the whole day again. */
export function stepped(w: Within | null, way: -1 | 1, first: number): Within | null {
  const now = w?.zoomed ? w : null, from = now?.from ?? first, to = now?.to ?? DAY, wide = (to - from) * (way > 0 ? 0.5 : 2);
  if (way < 0 && (!now || wide >= DAY - first)) return null;
  const middle = w && !w.zoomed ? (w.from + w.to) / 2 : (from + to) / 2;
  return zoomOn(middle - wide / 2, middle + wide / 2, first);
}

/** The same width, a quarter of it earlier or later. */
export function along(w: Within, way: -1 | 1, first: number): Within {
  const wide = w.to - w.from, by = Math.max(60, Math.round(wide / 240) * 60), from = Math.max(first, Math.min(DAY - wide, w.from + way * by));
  return { from, to: from + wide, zoomed: true };
}

// ---------- what lies in it ----------

/** A piece of time in the window over which the clock runs evenly: epoch seconds, and what the clock reads at `from`. */
export interface Span { from: number; to: number; wall: number }

export function clockSpans(day: DayModel, w: Within): Span[] {
  const midnight = dayNumber(day.date) * DAY, out: Span[] = [];
  // No clock is more than a day from the one of UTC.
  for (const p of byHour(day, { start: { t: midnight - DAY }, end: { t: midnight + 2 * DAY } })) {
    const wall = day.at(p.from).wall, from = p.from + Math.max(0, w.from - wall), to = Math.min(p.to, p.from + w.to - wall);
    if (from >= to) continue;
    const last = out[out.length - 1], reads = wall + (from - p.from);
    if (last && last.to === from && last.wall + (last.to - last.from) === reads) last.to = to;
    else out.push({ from, to, wall: reads });
  }
  return out;
}

/** The intervals cut to the window, to the second. */
export function cut(day: DayModel, intervals: readonly Interval[], w: Within): Interval[] {
  const spans = clockSpans(day, w);
  return intervals.flatMap((x) => spans.flatMap((s) => {
    const from = Math.max(x.start.t, s.from), to = Math.min(x.end.t, s.to);
    return from < to ? [{ ...x, start: day.at(from), end: day.at(to) }] : [];
  }));
}

// ---------- the window as an axis ----------

export const lengthOfSpans = (spans: readonly Span[]): number => spans.reduce((n, s) => n + s.to - s.from, 0);

/** How many of the window's seconds lie before a moment. */
export function place(spans: readonly Span[], t: number): number {
  let before = 0;
  for (const s of spans) {
    if (t < s.to) return before + Math.max(0, t - s.from);
    before += s.to - s.from;
  }
  return before;
}

/** An axis told by what the clock reads along it, "from-to" for each even piece. */
export const axisOf = (spans: readonly Span[]): string => spans.map((s) => `${s.wall}-${s.wall + s.to - s.from}`).join(',');

/** What the clock reads between two places along such an axis, each a part of its width: the least and the most. */
export function swept(axis: string, a: number, b: number): [from: number, to: number] {
  const pieces = axis.split(',').map((p) => p.split('-').map(Number) as [number, number]), whole = pieces.reduce((n, [x, y]) => n + y - x, 0);
  const lo = Math.max(0, Math.min(a, b)) * whole, hi = Math.min(1, Math.max(a, b)) * whole;
  let before = 0, from = Infinity, to = -Infinity;
  for (const [x, y] of pieces) {
    const end = before + y - x;
    if (end >= lo && before <= hi) {
      from = Math.min(from, x + Math.max(0, lo - before));
      to = Math.max(to, x + Math.min(y - x, hi - before));
    }
    before = end;
  }
  return [from, to];
}
