// One day as the pages read it: its uses on the day's own clock, and the
// present while that lies in it. Totals come from the backend as they are.

import type { Sorter } from './categories.ts';
import { zoneAt, type Snapshot, type ZoneSeg } from './contract.ts';
import { addDays, dayNumber, fromDayNumber, localMidnight, rangeLabel, type Instant } from './time.ts';

export interface DayModel {
  date: string;
  /** Its uses are read on the day's clock. */
  snapshot: Snapshot;
  /** The present while it is one of the day's own seconds: not in time that a V2 day lends to another date. */
  now: Instant | null;
  /** An epoch second on the day's clock. */
  at(t: number): Instant;
  /** V2: whether a time's reading occurs twice that day. Null for V1. */
  repeated: ((i: Instant) => boolean) | null;
}

function instantAt(t: number, offset: number): Instant {
  const local = t + offset, days = Math.floor(local / 86400);
  return { t, date: fromDayNumber(days), wall: local - days * 86400, offset };
}

/**
 * V1: the UTC offset at an epoch second. Inside a use, or between two, it is
 * the one both ends share. Where they differ the data does not tell when the
 * clock changed. The viewer's zone tells it when it had both offsets at those
 * very instants; matching one end proves nothing (UTC−5 is New York in winter
 * and Panama all year), and then the earlier one is taken.
 */
function offsetLookup(s: Snapshot, fallback: number): (t: number) => number {
  // Details tile the whole day; Timeline is a fallback for partial data.
  const spans = s.details.length ? s.details : s.timeline;
  const viewer = (t: number) => -new Date(t * 1000).getTimezoneOffset() * 60;
  const between = (a: Instant, b: Instant, t: number) => (a.offset !== b.offset && viewer(a.t) === a.offset && viewer(b.t) === b.offset && viewer(t) === b.offset ? b.offset : a.offset);
  return (t) => {
    let lo = 0, hi = spans.length - 1, k = -1;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (spans[mid]!.start.t <= t) { k = mid; lo = mid + 1; } else hi = mid - 1;
    }
    if (k < 0) return spans[0]?.start.offset ?? fallback;
    const x = spans[k]!, next = spans[k + 1];
    return t < x.end.t ? between(x.start, x.end, t) : next ? between(x.end, next.start, t) : x.end.offset;
  };
}

/**
 * V2: the day's clock is Zone's wherever the day runs. A window's end lies on
 * no stretch and reads on the clock of the stretch it closes (24:00, not
 * 01:00 of the next day).
 */
const zoneLookup = (zone: ZoneSeg[]) => (t: number): number => (zoneAt(zone, t) ?? zone.findLast((z) => z.start <= t) ?? zone[0]!).offset;

/** V2: how often the day's clock reads `wall` seconds after its midnight. */
const readings = (date: string, zone: ZoneSeg[], wall: number): number => zone.filter((z) => {
  const t = dayNumber(date) * 86400 + wall - z.offset;
  return (t >= z.start && t < z.end) || (t === z.end && !zoneAt(zone, t));
}).length;

/** An empty snapshot for a date with no data file. */
export function emptySnapshot(date: string): Snapshot {
  return { version: 1, date, total: 0, hourly: new Array<number>(24).fill(0), categories: new Map(), timeline: [], ranking: [], appsRanking: [], details: [], targets: [], zone: null };
}

export function buildDay(s: Snapshot, nowSec: number): DayModel {
  const { date, zone, details } = s, offset = zone ? zoneLookup(zone) : offsetLookup(s, -new Date(localMidnight(date) * 1000).getTimezoneOffset() * 60);
  const at = (t: number) => instantAt(t, offset(t));
  const inside = zone ? zoneAt(zone, nowSec) !== null
    : (details[0]?.start.t ?? localMidnight(date)) <= nowSec && nowSec < (details.at(-1)?.end.t ?? localMidnight(addDays(date, 1)));
  return {
    date,
    // Go's own offsets were checked against Zone; only a window's end may carry the next one.
    snapshot: zone ? { ...s, timeline: s.timeline.map((x) => ({ ...x, start: at(x.start.t), end: at(x.end.t) })) } : s,
    now: inside ? at(nowSec) : null,
    at,
    repeated: zone && ((i) => readings(date, zone, i.t + i.offset - dayNumber(date) * 86400) > 1),
  };
}

/** The same day under the categories its apps are in now. */
export const sortedDay = (m: DayModel, sort: Sorter): DayModel => ({ ...m, snapshot: { ...m.snapshot, timeline: m.snapshot.timeline.map((x) => ({ ...x, category: sort(x.own.merged, x.category, x.own.app.name) })) } });

/** "HH:MM–HH:MM" on the day's clock; a repeated reading carries its offset. */
export const dayRange = (m: DayModel, a: Instant, b: Instant): string => rangeLabel(a, b, m.date, m.repeated ?? undefined);
