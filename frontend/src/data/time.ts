// Civil dates ("YYYY-MM-DD") and RFC 3339 instants with their own UTC offset.
// Instants keep the wall clock written by the producer, so labels never depend
// on the viewer's time zone.

export interface Instant {
  /** Unix seconds. */
  readonly t: number;
  /** Civil date of the wall clock, "YYYY-MM-DD". */
  readonly date: string;
  /** Seconds since wall-clock midnight of `date`. */
  readonly wall: number;
  /** Offset east of UTC in seconds. */
  readonly offset: number;
}

const RFC3339 = /^(\d{4})-(\d{2})-(\d{2})[Tt](\d{2}):(\d{2}):(\d{2})(\.\d{1,9})?([Zz]|[+-]\d{2}:\d{2})$/;
const DATE = /^(\d{4})-(\d{2})-(\d{2})$/;

export function parseInstant(s: string): Instant | null {
  const m = RFC3339.exec(s);
  if (!m) return null;
  const [, y, mo, d, h, mi, se, , z] = m as unknown as string[];
  const hh = Number(h), mm = Number(mi), ss = Number(se);
  if (hh > 23 || mm > 59 || ss > 59) return null;
  const date = `${y}-${mo}-${d}`;
  if (!isDate(date)) return null;
  let offset = 0;
  if (z !== 'Z' && z !== 'z' && z) {
    const sign = z[0] === '-' ? -1 : 1;
    const oh = Number(z.slice(1, 3)), om = Number(z.slice(4, 6));
    if (oh > 23 || om > 59) return null;
    offset = sign * (oh * 3600 + om * 60);
  }
  const wall = hh * 3600 + mm * 60 + ss;
  const t = dayNumber(date) * 86400 + wall - offset;
  return { t, date, wall, offset };
}

/** Days since 1970-01-01 for a valid civil date. */
export function dayNumber(date: string): number {
  const m = DATE.exec(date);
  if (!m) return NaN;
  return Math.floor(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])) / 86400000);
}

/** Whether the UI offers `d`: from `first` (if any) through `today`. Empty when `first` is after today. */
export function selectable(d: string, first: string | null, today: string): boolean {
  return d <= today && (first === null || d >= first);
}

/** The nearest date the UI offers; today (shown empty) when none is offered. */
export function clampDate(d: string, first: string | null, today: string): string {
  if (first !== null && first > today) return today;
  return d > today ? today : first !== null && d < first ? first : d;
}

export function isDate(s: string): boolean {
  const m = DATE.exec(s);
  if (!m) return false;
  const d = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])));
  return d.getUTCFullYear() === Number(m[1]) && d.getUTCMonth() === Number(m[2]) - 1 && d.getUTCDate() === Number(m[3]);
}

export function addDays(date: string, n: number): string {
  return fromDayNumber(dayNumber(date) + n);
}

export function fromDayNumber(n: number): string {
  return new Date(n * 86400000).toISOString().slice(0, 10);
}

/** 0 = Sunday. */
export function weekday(date: string): number {
  return new Date(dayNumber(date) * 86400000).getUTCDay();
}

export function monthDay(date: string): { month: number; day: number } {
  const [, m, d] = date.split('-');
  return { month: Number(m), day: Number(d) };
}

/** Civil date of an epoch-millisecond clock in the viewer's zone. */
export function localDate(ms: number): string {
  const d = new Date(ms);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

/** Epoch seconds of local midnight for a civil date in the viewer's zone. */
export function localMidnight(date: string): number {
  const [y, m, d] = date.split('-').map(Number) as [number, number, number];
  return Math.floor(new Date(y, m - 1, d).getTime() / 1000);
}

export function pad(n: number): string {
  return String(n).padStart(2, '0');
}

/**
 * Wall-clock "HH:MM" of an instant, measured against `day` so that the end of
 * the day reads 24:00 rather than 00:00.
 */
export function clockLabel(i: Instant, day: string): string {
  const days = dayNumber(i.date) - dayNumber(day);
  const total = Math.floor(i.wall / 60) + days * 1440;
  const h = Math.floor(total / 60), m = ((total % 60) + 60) % 60;
  return `${pad(h)}:${pad(m)}`;
}

/** Format epoch seconds as RFC 3339 with the viewer's local offset. */
export function toRfc3339Local(t: number): string {
  const d = new Date(t * 1000);
  const off = -d.getTimezoneOffset();
  const sign = off < 0 ? '-' : '+';
  const a = Math.abs(off);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}${sign}${pad(Math.floor(a / 60))}:${pad(a % 60)}`;
}

export function offsetLabel(o: number): string {
  const a = Math.abs(o), h = Math.floor(a / 3600), m = Math.floor((a % 3600) / 60);
  return `UTC${o < 0 ? '−' : '+'}${h}${m ? ':' + pad(m) : ''}`;
}

/**
 * "HH:MM–HH:MM" for a range on `day`. Seconds appear when a short range does
 * not sit on whole minutes; offsets appear when the clock turned back inside
 * the range, so a repeated hour never reads as time running backwards, and
 * when `repeated` says an end's reading occurs twice that day.
 */
export function rangeLabel(a: Instant, b: Instant, day: string, repeated?: (i: Instant) => boolean): string {
  const secs = b.t - a.t < 120 && (a.wall % 60 !== 0 || b.wall % 60 !== 0);
  const fmt = (i: Instant) => {
    const base = clockLabel(i, day);
    return secs ? `${base}:${pad(i.wall % 60)}` : base;
  };
  const x = fmt(a), y = fmt(b);
  if (repeated && (repeated(a) || repeated(b))) {
    return a.offset === b.offset ? `${x}–${y} ${offsetLabel(a.offset)}` : `${x} ${offsetLabel(a.offset)}–${y} ${offsetLabel(b.offset)}`;
  }
  if (a.offset !== b.offset && y <= x) return `${x} ${offsetLabel(a.offset)}–${y} ${offsetLabel(b.offset)}`;
  return `${x}–${y}`;
}
