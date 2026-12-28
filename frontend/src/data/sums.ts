// What each day adds to the statistics: its stretches of use, and its seconds
// by target, category and hour. The desktop's background sums up many days in
// one answer (days.read); for any other source each day is read and summed up
// here, by the same rules. Days are read from the newest back and kept by date.

import type { Sorter } from './categories.ts';
import { parseSnapshot, validAppName, validHostname, type Interval, type TargetKind } from './contract.ts';
import { byHour } from './hours.ts';
import { buildDay, emptySnapshot, type DayModel } from './model.ts';
import { readRules, type DaySource } from './source.ts';
import { targetKey } from './target.ts';
import { addDays, isDate } from './time.ts';

/** An app or a site, under the key rankings and filters use. */
export interface Named { key: string; kind: TargetKind; name: string }
/** `app`: of a site, the app it was looked at in. */
export interface Use { target: Named; app?: string; category: string; hour: number; seconds: number }
/** A stretch without a longer pause: from and to in seconds on the day's clock, and the counted ones in between. */
export interface Run { start: number; end: number; seconds: number }
export interface DaySum { date: string; total: number; runs: Run[]; uses: Use[] }

/** The shortest pause, in seconds, that ends a stretch; the background has the same. */
export const PAUSE = 300;
/** Reading goes on this long before what there is gets shown. */
const SHARE = 300;
const CATEGORY = /^[a-z][a-z0-9_-]{0,31}$/;

/** What an interval of a day is picked by. */
export const useOf = (x: Interval): { category: string; target: Named; app?: string } => ({ category: x.category, target: x.own.merged, ...(x.own.merged.kind === 'site' ? { app: x.own.app.name } : {}) });

/** The day's sum, up to `until` on its clock. */
export function daySum(day: DayModel, until = 86400): DaySum {
  const out: DaySum = { date: day.date, total: 0, runs: [], uses: [] }, places = new Map<string, Use>();
  let last = 0;
  for (const x of day.snapshot.timeline) {
    const { key, kind, name } = x.own.merged, { app } = useOf(x);
    for (const p of byHour(day, x)) {
      const start = day.at(p.from).wall, n = Math.min(p.to - p.from, until - start), id = `${key}\n${app ?? ''}\n${x.category}\n${p.hour}`;
      if (n <= 0) continue;
      let use = places.get(id);
      if (!use) {
        use = { target: { key, kind, name }, ...(app === undefined ? {} : { app }), category: x.category, hour: p.hour, seconds: 0 };
        places.set(id, use);
        out.uses.push(use);
      }
      use.seconds += n;
      out.total += n;
      const run = out.runs[out.runs.length - 1];
      if (run && p.from - last < PAUSE) { run.end = start + n; run.seconds += n; } else out.runs.push({ start, end: start + n, seconds: n });
      last = p.from + n;
    }
  }
  return out;
}

/** The same day under the categories its apps are in now. */
export const sorted = (day: DaySum, sort: Sorter): DaySum => ({ ...day, uses: day.uses.map((u) => ({ ...u, category: sort(u.target, u.category, u.app) })) });

/** Days read together: `from` is the earliest one, days without use are left out. */
export interface Part { from: string; days: DaySum[] }

function ok(v: unknown): asserts v { if (!v) throw new Error('sums do not add up'); }
const upTo = (v: unknown, max: number): v is number => Number.isSafeInteger(v) && (v as number) >= 0 && (v as number) <= max;

/** One days.read answer about `from` through `to`. Both lists of a day have to tell the same total. */
export function parseSums(raw: unknown, from: string, to: string): Part {
  const r = raw as { from: string; targets: { Kind: TargetKind; Name: string; App?: string }[]; categories: string[]; days: { date: string; runs: number[]; uses: number[] }[] } | null;
  ok(r && isDate(r.from) && r.from >= from && r.from <= to && [r.targets, r.categories, r.days].every(Array.isArray));
  const targets = r.targets.map((t): { target: Named; app?: string } => {
    ok(t && typeof t.Name === 'string' && (t.Kind === 'app' ? validAppName(t.Name) && t.App === undefined
      : t.Kind === 'site' && validHostname(t.Name) && typeof t.App === 'string' && validAppName(t.App)));
    return { target: { key: targetKey({ kind: t.Kind, name: t.Name }), kind: t.Kind, name: t.Name }, ...(t.App === undefined ? {} : { app: t.App }) };
  });
  ok(r.categories.every((c) => typeof c === 'string' && CATEGORY.test(c)));
  let later = addDays(to, 1);
  const days = r.days.map(({ date, runs, uses }): DaySum => {
    ok(isDate(date) && date < later && date >= r.from && Array.isArray(runs) && Array.isArray(uses) && runs.length % 3 === 0 && uses.length % 4 === 0);
    later = date;
    const out: DaySum = { date, total: 0, runs: [], uses: [] };
    for (let i = 0; i < runs.length; i += 3) {
      const [start, end, seconds] = runs.slice(i, i + 3) as [number, number, number];
      ok(upTo(start, 86399) && upTo(end, 86400) && upTo(seconds, 2 * 86400) && seconds);
      out.runs.push({ start, end, seconds });
      out.total += seconds;
    }
    let total = 0;
    for (let i = 0; i < uses.length; i += 4) {
      const [t, c, hour, seconds] = uses.slice(i, i + 4) as [number, number, number, number];
      const target = targets[t], category = r.categories[c];
      ok(target && category && upTo(hour, 23) && upTo(seconds, 2 * 86400) && seconds);
      out.uses.push({ ...target, category, hour, seconds });
      total += seconds;
    }
    ok(total === out.total && total);
    return out;
  });
  return { from: r.from, days };
}

/** For a source that has only whole days. */
async function byDay(source: DaySource, now: number, from: string, to: string, signal: AbortSignal): Promise<Part> {
  const days: DaySum[] = [], v2 = source.version === 2;
  for (let date = to, enough = Date.now() + SHARE; ; date = addDays(date, -1)) {
    const raw = await source.readDay(date, signal);
    signal.throwIfAborted();
    ok(raw !== null || !v2);
    const sum = daySum(buildDay(raw === null ? emptySnapshot(date) : parseSnapshot(raw, date, { v2 }), Math.floor(now / 1000)));
    if (sum.total) days.push(sum);
    if (date <= from || Date.now() >= enough) return { from: date, days };
  }
}

export interface Sums {
  /** Undefined until that day has been read. */
  get(date: string): DaySum | undefined;
  /** The last reading failed, and nothing has been read since. */
  readonly failed: boolean;
  /** Reads what is missing of `from` through `to`; after a failure only when `retry`. */
  want(from: string, to: string, retry: boolean): void;
  /** Nothing is asked for any more; what is on its way is still kept. */
  rest(): void;
  /** What is known of these days stays until they are read again. */
  changed(dates: readonly string[] | 'all'): void;
  /** Drops everything: another zone rule cuts the days elsewhere. */
  clear(): void;
}

/**
 * `tell` hears of every answer; `moved` when the source's zone rule changed
 * while it was read, so that it belongs to no day of ours.
 */
export function createSums(source: DaySource, clock: () => number, tell: (moved: boolean) => void): Sums {
  const have = new Map<string, DaySum>(), old = new Set<string>();
  let span: [from: string, to: string] | null = null, reading: AbortController | null = null;
  let failed = false, halted = false;

  /** The newest days still to be read that follow one another. */
  function missing(): [from: string, to: string] | null {
    if (!span) return null;
    const known = (d: string) => have.has(d) && !old.has(d);
    let to = span[1];
    while (to >= span[0] && known(to)) to = addDays(to, -1);
    if (to < span[0]) return null;
    let from = to;
    while (from > span[0] && !known(addDays(from, -1))) from = addDays(from, -1);
    return [from, to];
  }

  function stop(): void {
    reading?.abort();
    reading = null;
  }

  async function read(): Promise<void> {
    const next = reading || halted ? null : missing();
    if (!next) return;
    const [from, to] = next, ac = reading = new AbortController(), mark = readRules(source);
    // A day that changes from here on is read once more.
    const again = [...old].filter((d) => d >= from && d <= to);
    for (const d of again) old.delete(d);
    let done = addDays(to, 1), moved = false;
    try {
      const part = source.readSums ? parseSums(await source.readSums(from, to, ac.signal), from, to) : await byDay(source, clock(), from, to, ac.signal);
      if (ac.signal.aborted) return;
      moved = !Object.is(readRules(source), mark);
      if (!moved) {
        for (let d = to; d >= part.from; d = addDays(d, -1)) have.set(d, { date: d, total: 0, runs: [], uses: [] });
        for (const d of part.days) have.set(d.date, d);
        done = part.from;
        failed = false;
      }
    } catch {
      if (ac.signal.aborted) return;
      // Neither names nor what the source said go into the log.
      console.warn('OhMyTai: sums not shown', from, to);
      failed = halted = true;
    }
    for (const d of again) if (d < done) old.add(d);
    reading = null;
    if (!moved) void read();
    tell(moved);
  }

  return {
    get: (date) => have.get(date),
    get failed() { return failed; },
    want(from, to, retry) {
      span = [from, to];
      if (retry) failed = halted = false;
      void read();
    },
    rest() { span = null; },
    changed(dates) {
      if (dates === 'all') stop();
      for (const d of dates === 'all' ? [...have.keys()] : dates) if (have.has(d) || reading) old.add(d);
      halted = false;
      void read();
    },
    clear() {
      stop();
      have.clear();
      old.clear();
      failed = halted = false;
    },
  };
}
