// Replaceable data sources. The view only depends on DaySource; a future
// desktop host supplies its own implementation through mount().

import type { DayCorrections } from './edits.ts';
import { addDays, dayNumber, isDate, localDate } from './time.ts';

export type CaptureState = 'recording' | 'paused';
/** A pause that ends by itself. */
export type PauseFor = '30m' | '1h' | 'tomorrow';

/** Optional host capability. Absent means the page cannot see or change capture. */
export interface CaptureControl {
  /** 'loading' while the host cannot say yet, e.g. while it applies new settings. */
  state(): Promise<CaptureState | 'retrying' | 'loading'>;
  /** `length`: a pause that ends by itself; only of a host that is `timed`. */
  setPaused(paused: boolean, length?: PauseFor): Promise<CaptureState>;
  /** The host can end a pause by itself: the pause button asks how long. */
  readonly timed?: boolean;
  /** When the present pause ends, as the host words it: "18:03", "明天" or a date; '' when it has no end. As of the latest state(). */
  resumes?(): string;
}

export interface DaySource {
  /** 'demo' marks synthetic data; it is labelled as such in the UI. */
  readonly kind: 'host' | 'files' | 'demo';
  /** Raw DaySnapshot JSON for a civil date, or null when there is no data for it. */
  readDay(date: string, signal?: AbortSignal): Promise<unknown | null>;
  /** Of a host that keeps corrections: what came of them with this answer of readDay. */
  corrections?(answer: unknown): DayCorrections | undefined;
  /**
   * Optional: the days from `from` through `to` summed up for the statistics,
   * as one days.read answer (`parseSums` in sums.ts). It may begin later than
   * `from` and then says so. Without it the page reads every day by itself.
   */
  readSums?(from: string, to: string, signal?: AbortSignal): Promise<unknown>;
  /** Earliest date worth offering, if known. */
  readonly firstDate?: string;
  /**
   * Civil date of an instant (epoch ms) in the zone `readDay` uses. A host
   * supplies it so the offered dates and the data share one zone rule.
   * Without it the viewer's zone decides (static files, older hosts).
   */
  today?(nowMs: number): string;
  /**
   * 2: every readDay answer is a complete V2 day (activity/dayview), an empty
   * day included; null or V1 is refused. Its days carry their own Zone, so
   * the page never bisects today() to find their bounds.
   */
  readonly version?: 2;
  /**
   * Marker of the zone rule behind today() and readDay, compared with ===.
   * It changes whenever the host switches rules, even when today, the day
   * bounds and the zone name stay the same. Read once per sync.
   */
  zoneRules?(): unknown;
  readonly capture?: CaptureControl;
  /**
   * Optional host capability: the listener gets the civil dates whose data
   * changed, or 'all' when everything must be read again (a resync). The
   * page re-reads shown dates keeping their old content until the new one
   * arrives and forgets cached ones that are not shown. When such a re-read
   * fails, a day that merely changed keeps its last good content; after 'all'
   * it shows the failure. Returns an unsubscribe function.
   * Sources without it behave as before.
   */
  changes?(listener: (dates: readonly string[] | 'all') => void): () => void;
}

/** The source's zone rule marker now; undefined without one or when it throws. */
export function readRules(source: DaySource | null): unknown {
  if (!source?.zoneRules) return undefined;
  try { return source.zoneRules(); } catch { return undefined; }
}

/**
 * The date the source calls today, or the viewer's when it has no `today`.
 * Null when the source answers with something that is not a date.
 */
export function sourceToday(source: DaySource | null, nowMs: number): string | null {
  if (!source?.today) return localDate(nowMs);
  try {
    const d: unknown = source.today(nowMs);
    return typeof d === 'string' && isDate(d) ? d : null;
  } catch {
    return null;
  }
}

/**
 * Where the source's date rule puts `date`: "start/end" in epoch seconds,
 * found by bisecting today() (about 40 calls). A zone change at the host
 * moves these even when today's date stays the same. Null without today(),
 * or when today() does not answer as a function of the instant.
 */
export function dayBounds(source: DaySource | null, date: string): string | null {
  if (!source?.today) return null;
  const start = (d: string): number | null => {
    // Every zone starts `d` within UTC−12..+14 of its UTC midnight.
    let lo = dayNumber(d) * 86400 - 15 * 3600, hi = lo + 30 * 3600;
    const at = (t: number) => sourceToday(source, t * 1000);
    const a = at(lo), b = at(hi);
    if (a === null || b === null || a >= d || b < d) return null;
    while (hi - lo > 1) {
      const mid = Math.floor((lo + hi) / 2), m = at(mid);
      if (m === null) return null;
      if (m >= d) hi = mid; else lo = mid;
    }
    return hi;
  };
  const a = start(date), b = start(addDays(date, 1));
  return a === null || b === null || b <= a ? null : `${a}/${b}`;
}

export class SourceError extends Error {
  constructor(message: string) {
    super(message);
    this.name = 'SourceError';
  }
}

/**
 * Same-origin static JSON files: `<base>/<YYYY-MM-DD>.json`, each the encoding/json
 * output of one DaySnapshot (V1) or dayview day (V2). A missing file means no
 * data for that date, unless `v2` declares every file V2: then it is an error.
 */
export function staticFileSource(base: string, origin: string, firstDate?: string, v2 = false): DaySource {
  const url = new URL(base.endsWith('/') ? base : base + '/', origin);
  if (url.origin !== new URL(origin).origin) throw new SourceError('data path must be same-origin');
  return {
    kind: 'files',
    ...(firstDate ? { firstDate } : {}),
    ...(v2 ? { version: 2 as const } : {}),
    async readDay(date, signal) {
      const res = await fetch(new URL(`${date}.json`, url), { cache: 'no-store', credentials: 'same-origin', ...(signal ? { signal } : {}) });
      if (res.status === 404) return null;
      if (!res.ok) throw new SourceError(`HTTP ${res.status}`);
      return res.json();
    },
  };
}
