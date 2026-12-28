// What the page looks at: a day, a week, a month, a year or a range with its
// days, the span before it to compare with, and the category or the app picked out of
// them. And which days have to be read for that.

import { NONE } from '../data/categories.ts';
import { before, categoryOf, dates, listsTimes, monday, picker, rangeOf, rowsOf, spanOf, type Pick, type Span } from '../data/stats.ts';
import { daySum, type DaySum, type Named } from '../data/sums.ts';
import { addDays, type Instant } from '../data/time.ts';
import type { UiState, ViewCtx } from './state.ts';
import { hueOf } from './tile.ts';

/** Weeks on the wall of squares. */
export const WEEKS = 26;

export interface Look {
  ctx: ViewCtx;
  span: Span;
  /** 'wait' until all of its days have been read. */
  status: 'none' | 'wait' | 'failed' | 'ready';
  days: DaySum[];
  /** The span before, up to this very moment of it while ours still runs; null when there is nothing fair to compare with. */
  prev: DaySum[] | null;
  /** The span before begins ahead of the first recorded day, so it is not compared with. */
  unrecorded: boolean;
  /** The present, when it lies in the span. */
  now: Instant | null;
  /** The app the page is about. */
  app: Named | null;
  pick: Pick | null;
  hue: string;
  /** The hour at the left edge of a day: 6, or 0 when there is something before that. */
  start: 0 | 6;
}

export function named(key: string): Named {
  const i = key.indexOf(':');
  return { key, kind: key.startsWith('site:') ? 'site' : 'app', name: key.slice(i + 1) };
}

/** What `state` says to look at. */
export const spanAt = (s: UiState, today: string): Span => (s.by === 'range' ? rangeOf(...(s.range ?? [today, today]), today) : spanOf(s.by, s.date ?? today, today));

/** The half year of squares: up to today, or up to a span that lies before it. */
export function halfYear(span: Span, today: string): { from: string; to: string } {
  const back = (to: string) => addDays(monday(to), -7 * (WEEKS - 1));
  const to = span.by === 'year' ? span.end : span.from >= back(today) || span.to >= monday(today) ? today : addDays(monday(span.to), 6);
  return { from: back(to), to };
}

/** Whether the span before was recorded whole. Of a single day that is not known before the second one. */
const fair = (span: Span, from: string, first: string | null) => first === null || (span.by === 'day' ? from > first : from >= first);

/** Days the page needs whole, and from when to when the sums of days; null when it needs none. */
export function needs(s: UiState, first: string | null, today: string): { whole: string[]; sums: [from: string, to: string] | null } {
  const span = spanAt(s, today), b = before(span), one = span.by === 'day', same = fair(span, b.from, first), whole = new Set(one ? [span.from] : span.now ? [today] : []);
  if (same && (one || b.cut)) whole.add(b.to);
  // The sums tell the hours of use, but not of what; nor when each stretch of an app was.
  if (!one && listsTimes(span) && (s.cat !== null || s.app !== null)) for (const d of dates(span.from, span.end)) if (first === null || d >= first) whole.add(d);
  if (one && s.app === null) return { whole: [...whole], sums: null };
  const half = halfYear(span, today), from = [half.from, ...(one ? [] : [span.from, ...(same ? [b.from] : [])])].sort()[0]!;
  return { whole: [...whole], sums: [first !== null && first > from ? first : from, half.to < today ? half.to : today] };
}

/** The sums of these days as far as they were recorded; null while one is still to be read. */
function read(ctx: ViewCtx, from: string, to: string): DaySum[] | null {
  const out = dates(ctx.firstDate !== null && ctx.firstDate > from ? ctx.firstDate : from, to).map((d) => ctx.sum(d));
  return out.every((d) => d !== undefined) ? out : null;
}

function earlier(ctx: ViewCtx, span: Span, now: Instant | null): DaySum[] | null {
  const b = before(span);
  if (!fair(span, b.from, ctx.firstDate)) return null;
  // A single day, and one that counts only as far as ours has come, come from the whole of it.
  const one = span.by === 'day' || b.cut, m = one ? ctx.day(b.to) : undefined;
  if (one && (!m || (b.cut && !now))) return null;
  const days = span.by === 'day' ? [] : read(ctx, b.from, one ? addDays(b.to, -1) : b.to);
  return days && (m ? [...days, daySum(m, b.cut ? now!.wall : undefined)] : days);
}

export function look(ctx: ViewCtx): Look {
  const { state, today } = ctx, span = spanAt(state, today), one = span.by === 'day', day = one ? ctx.day(span.from) : undefined;
  // Colours that change right after they are shown would look like a mistake.
  const now = span.now ? ctx.day(today)?.now ?? null : null, days = ctx.book?.early ? undefined : one ? day && [daySum(day)] : read(ctx, span.from, span.end);
  const app = state.app === null ? null : named(state.app), known = app?.kind === 'app' ? ctx.book?.category(app.name) : null;
  const cat = app ? known ?? categoryOf((days ?? []).flatMap((d) => d.uses), picker(null, app.key)) ?? NONE : state.cat, colour = cat === null ? null : ctx.kinds.of(cat).colour;
  const early = (days ?? []).some((d) => d.uses.some((u) => u.hour < 6)) || (one && now !== null && now.wall < 6 * 3600);
  return {
    ctx, span, days: days ?? [], prev: earlier(ctx, span, now), unrecorded: !fair(span, before(span).from, ctx.firstDate), now, app, pick: picker(state.cat, state.app), start: early ? 0 : 6,
    status: !ctx.connected ? 'none' : days ? 'ready' : (one ? day === null : ctx.sumsFailed) ? 'failed' : 'wait',
    // On a page of its own grey would say nothing.
    hue: colour === null || (app && colour === 'grey') ? 'var(--main)' : hueOf(colour),
  };
}
