// The day wire formats. V1: Go encoding/json output of activity.DaySnapshot
// (see refs/day.md). V2: {Version: 2, Snapshot, Targets, Keys, Zone} from
// activity/dayview, where Go also names each interval's ranking target, the tie
// order and the day's UTC offsets. Field names keep Go's capitalisation. This
// module checks shape, ordering and agreement between Go's aggregates; it never
// re-decides what counts as usage, and for V2 not who owns it either.

import type { DayCorrections } from './edits.ts';
import { dayNumber, isDate, parseInstant, type Instant } from './time.ts';
import { legacyOwners, targetKey, type Own, type Owner } from './target.ts';

export interface RawUsage { Kind: string; Name: string; Seconds: number }
export interface RawInterval { Start: string; End: string; App: string; Domain: string; Category: string }
export interface RawDetail { Start: string; End: string; Reason: number }
export interface RawReport {
  Date: string;
  TotalSeconds: number;
  HourlySeconds: number[];
  CategorySeconds: Record<string, number> | null;
  Timeline: RawInterval[] | null;
  Ranking: RawUsage[] | null;
}
export interface RawDaySnapshot {
  Unified: RawReport;
  AppsRanking: RawUsage[] | null;
  Details: RawDetail[] | null;
}

/** Reason codes, persisted by the backend. Only 6, 7 and 8 are counted. */
export const Reason = {
  LegacyStop: 0,
  Unknown: 1,
  Locked: 2,
  Sleeping: 3,
  Excluded: 4,
  Paused: 5,
  Active: 6,
  Video: 7,
  ShortIdle: 8,
  DeductedIdle: 9,
  Background: 10,
  Unobserved: 11,
} as const;
export type ReasonCode = (typeof Reason)[keyof typeof Reason];

export function isCounted(r: number): boolean {
  return r === Reason.Active || r === Reason.Video || r === Reason.ShortIdle;
}

export type TargetKind = 'app' | 'site';

export interface Usage { kind: TargetKind; name: string; seconds: number }
export interface Interval {
  start: Instant; end: Instant; app: string; domain: string; category: string;
  /** Ranking target in each view: Go's Keys (V2) or the V1 rule. */
  own: Own;
}
export interface Detail { start: Instant; end: Instant; reason: ReasonCode }

/** One stretch of the day at one UTC offset: [start, end) in Unix seconds, offset east of UTC. */
export interface ZoneSeg { start: number; end: number; offset: number }

export interface Snapshot {
  version: 1 | 2;
  date: string;
  total: number;
  hourly: number[];
  categories: Map<string, number>;
  timeline: Interval[];
  ranking: Usage[];
  appsRanking: Usage[];
  details: Detail[];
  /** The day's targets by tie rank. */
  targets: Owner[];
  /** V2: the day's own stretches and offsets. Null for V1. */
  zone: ZoneSeg[] | null;
  /** Of a host that keeps corrections: what the answer that brought the day said of them. */
  corrections?: DayCorrections;
}

export class ContractError extends Error {
  readonly path: string;
  constructor(path: string, message: string) {
    super(`${path}: ${message}`);
    this.name = 'ContractError';
    this.path = path;
  }
}

// Errors raised here, as opposed to look-alikes a source could construct.
const ours = new WeakSet<ContractError>();
function bad(path: string, message: string): ContractError {
  const e = new ContractError(path, message);
  ours.add(e);
  return e;
}

/**
 * Text safe to log or print for a failed day: the field path (names and
 * indices only) and fixed reason of this module's own check, else a fixed
 * category. Never input, source error text or names.
 */
export function diagnostic(err: unknown): string {
  return err instanceof ContractError && ours.has(err) ? err.message : 'invalid data';
}

type Obj = Record<string, unknown>;

function obj(v: unknown, path: string): Obj {
  if (typeof v !== 'object' || v === null || Array.isArray(v)) throw bad(path, 'expected object');
  return v as Obj;
}
/** V2 objects carry exactly these fields. Names in paths are the format's own, never input. */
function exact(o: Obj, keys: readonly string[], path: string): Obj {
  for (const k of keys) if (!Object.hasOwn(o, k)) throw bad(`${path}.${k}`, 'missing');
  if (Object.keys(o).length !== keys.length) throw bad(path, 'unexpected field');
  return o;
}
function list(v: unknown, path: string, strict = false): unknown[] {
  if (!strict && (v === null || v === undefined)) return [];
  if (!Array.isArray(v)) throw bad(path, strict ? 'expected array' : 'expected array or null');
  return v;
}
function str(v: unknown, path: string): string {
  if (typeof v !== 'string') throw bad(path, 'expected string');
  return v;
}
function secs(v: unknown, path: string): number {
  if (typeof v !== 'number' || !Number.isSafeInteger(v) || v < 0) throw bad(path, 'expected non-negative integer seconds');
  return v;
}
function int(v: unknown, path: string): number {
  if (typeof v !== 'number' || !Number.isSafeInteger(v)) throw bad(path, 'expected integer');
  return v;
}
function instant(v: unknown, path: string, strict: boolean): Instant {
  const s = str(v, path);
  const i = parseInstant(s);
  if (!i) throw bad(path, 'expected RFC 3339 time with offset');
  if (strict && s.includes('.')) throw bad(path, 'expected whole seconds');
  return i;
}
function span(o: Obj, path: string, strict: boolean): { start: Instant; end: Instant } {
  const start = instant(o.Start, `${path}.Start`, strict);
  const end = instant(o.End, `${path}.End`, strict);
  if (end.t <= start.t) throw bad(path, 'End must be after Start');
  return { start, end };
}
function ordered(items: { start: Instant; end: Instant }[], path: string): void {
  for (let i = 1; i < items.length; i++) {
    if (items[i]!.start.t < items[i - 1]!.end.t) throw bad(`${path}[${i}]`, 'intervals overlap or are out of order');
  }
}
// Name rules of the published format (backend timeline/rules.go). Checked so
// that malformed or hostile input is refused instead of displayed.
const APP_NAME = /^[\p{L}\p{Nd} _+-]+$/u;
const LABEL = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/;
const CATEGORY = /^[a-z][a-z0-9_-]{0,31}$/;
const utf8 = new TextEncoder();

/** App name as the backend stores it: letters, digits, space, _+-, optional .exe, at most 96 bytes. */
export function validAppName(s: string): boolean {
  const base = /\.exe$/i.test(s) ? s.slice(0, -4) : s;
  return base.length > 0 && utf8.encode(base).length <= 96 && base.trim() === base && APP_NAME.test(base);
}

/** A lowercase hostname with at least one dot and an alphabetic top-level label; never a URL. */
export function validHostname(s: string): boolean {
  if (s.length > 253 || !s.includes('.')) return false;
  const labels = s.split('.');
  return labels.every((l) => LABEL.test(l)) && /^[a-z]/.test(labels[labels.length - 1]!);
}

function appName(v: unknown, path: string): string {
  const s = str(v, path);
  if (!validAppName(s)) throw bad(path, 'invalid app name');
  return s;
}
function domain(v: unknown, path: string, allowEmpty: boolean): string {
  const s = str(v, path);
  if (s === '' ? !allowEmpty : !validHostname(s)) throw bad(path, 'expected a hostname');
  return s;
}
function categoryId(v: string, path: string): string {
  if (!CATEGORY.test(v)) throw bad(path, 'invalid category');
  return v;
}
function kindName(o: Obj, p: string, appsOnly: boolean): { kind: TargetKind; name: string } {
  const kind = str(o.Kind, `${p}.Kind`);
  if (kind !== 'app' && (kind !== 'site' || appsOnly)) throw bad(`${p}.Kind`, appsOnly ? 'expected "app"' : 'expected "app" or "site"');
  return { kind, name: kind === 'app' ? appName(o.Name, `${p}.Name`) : domain(o.Name, `${p}.Name`, false) };
}

function usages(v: unknown, path: string, appsOnly: boolean, strict: boolean): Usage[] {
  return list(v, path, strict).map((u, i) => {
    const p = `${path}[${i}]`;
    const o = obj(u, p);
    if (strict) exact(o, ['Kind', 'Name', 'Seconds'], p);
    return { ...kindName(o, p, appsOnly), seconds: secs(o.Seconds, `${p}.Seconds`) };
  });
}

type Fail = (path: string, message: string) => void;

/**
 * Go derives every aggregate from the same counted spans (activity/report.go),
 * so each must agree with the Timeline. One linear pass over the ordered
 * Timeline and Details; Go's values and order are kept, never recomputed.
 * Rows are summed by each interval's owner: Go's Keys on V2, the V1 rule on V1.
 * V2 also needs Go's rankings in Targets order, keys that name the interval's
 * own app or site, every target in use, and the Zone checks below.
 * Messages carry paths with indices only, never names.
 */
export function consistency(s: Snapshot, fail: Fail): void {
  const P = s.version === 2 ? '$.Snapshot' : '$';
  const unified = new Map<string, number>(), apps = new Map<string, number>(), cats = new Map<string, number>();
  const add = (m: Map<string, number>, k: string, n: number) => m.set(k, (m.get(k) ?? 0) + n);
  let total = 0, j = 0;
  for (const [i, x] of s.timeline.entries()) {
    const n = x.end.t - x.start.t;
    total += n;
    add(unified, x.own.merged.key, n);
    add(apps, x.own.app.key, n);
    add(cats, x.category, n);
    // An identity may only sit inside counted Details.
    for (let t = x.start.t; t < x.end.t;) {
      while (j < s.details.length && s.details[j]!.end.t <= t) j++;
      const d = s.details[j];
      if (!d || d.start.t > t || !isCounted(d.reason)) { fail(`${P}.Unified.Timeline[${i}]`, 'identity outside a counted Detail'); break; }
      t = Math.min(x.end.t, d.end.t);
    }
  }
  // Causes first: who owns each entry, and which clock it runs on.
  if (s.version === 2) keysMatch(s, fail);
  if (s.zone) zoneMatch(s, s.zone, fail);
  let counted = 0, hourly = 0;
  for (const d of s.details) if (isCounted(d.reason)) counted += d.end.t - d.start.t;
  for (const v of s.hourly) hourly += v;
  if (s.total !== total) fail(`${P}.Unified.TotalSeconds`, 'does not match Timeline');
  if (counted !== total) fail(`${P}.Details`, 'counted time does not match Timeline');
  if (s.zone) hours(s, s.zone, fail);
  else if (hourly !== total) fail('$.Unified.HourlySeconds', 'does not match Timeline');
  let ci = 0;
  for (const [k, v] of s.categories) {
    if (cats.get(k) !== v) fail(`${P}.Unified.CategorySeconds{${ci}}`, 'does not match Timeline');
    ci++;
  }
  if (s.categories.size !== cats.size) fail(`${P}.Unified.CategorySeconds`, 'missing a Timeline category');
  usagesMatch(s.ranking, unified, `${P}.Unified.Ranking`, fail);
  usagesMatch(s.appsRanking, apps, `${P}.AppsRanking`, fail);
  if (s.version === 2) {
    tieOrder(s.ranking, s.targets, '$.Snapshot.Unified.Ranking', fail);
    tieOrder(s.appsRanking, s.targets, '$.Snapshot.AppsRanking', fail);
  }
}

/** Every row names a Timeline identity once, with its exact seconds; none is missing. */
function usagesMatch(rows: Usage[], m: Map<string, number>, path: string, fail: Fail): void {
  const seen = new Set<string>();
  for (const [i, r] of rows.entries()) {
    const k = targetKey(r);
    if (seen.has(k)) fail(`${path}[${i}]`, 'duplicate entry');
    else if (m.get(k) !== r.seconds) fail(`${path}[${i}]`, 'does not match Timeline');
    seen.add(k);
  }
  if (seen.size !== m.size) fail(path, 'missing a Timeline identity');
}

/** V2: a key names this entry's app (both views) or its non-empty domain (unified); every target is used. */
function keysMatch(s: Snapshot, fail: Fail): void {
  const used = new Set<number>();
  for (const [i, x] of s.timeline.entries()) {
    const u = x.own.merged, a = x.own.app;
    used.add(u.rank).add(a.rank);
    if (!(u.kind === 'app' ? u.name === x.app : x.domain !== '' && u.name === x.domain)) fail(`$.Keys.Unified[${i}]`, "not this entry's app or site");
    if (a.kind !== 'app' || a.name !== x.app) fail(`$.Keys.Apps[${i}]`, "not this entry's app");
  }
  for (const t of s.targets) if (!used.has(t.rank)) fail(`$.Targets[${t.rank}]`, 'not used by any key');
}

/** V2: more seconds first, equal seconds by Targets position. */
function tieOrder(rows: Usage[], targets: Owner[], path: string, fail: Fail): void {
  const rank = new Map(targets.map((t) => [t.key, t.rank]));
  for (let i = 1; i < rows.length; i++) {
    const a = rows[i - 1]!, b = rows[i]!;
    const ra = rank.get(targetKey(a)), rb = rank.get(targetKey(b));
    if (ra === undefined || rb === undefined) continue; // reported as not matching
    if (b.seconds > a.seconds || (b.seconds === a.seconds && rb < ra)) fail(`${path}[${i}]`, 'order differs from Targets');
  }
}

/** The Zone stretch holding second t, if any. */
export function zoneAt(zone: ZoneSeg[], t: number): ZoneSeg | null {
  let lo = 0, hi = zone.length - 1;
  while (lo <= hi) {
    const mid = (lo + hi) >> 1, z = zone[mid]!;
    if (t < z.start) hi = mid - 1;
    else if (t >= z.end) lo = mid + 1;
    else return z;
  }
  return null;
}

/** Joined stretches: adjacent ones become one window. */
export function windows(zone: ZoneSeg[]): { start: number; end: number }[] {
  const out: { start: number; end: number }[] = [];
  for (const z of zone) {
    const last = out[out.length - 1];
    if (last && last.end === z.start) last.end = z.end;
    else out.push({ start: z.start, end: z.end });
  }
  return out;
}

/** V2: each hour bucket holds the counted seconds whose wall clock, at the Zone offset, is in that hour. */
function hours(s: Snapshot, zone: ZoneSeg[], fail: Fail): void {
  const base = dayNumber(s.date) * 86400;
  const want = new Array<number>(24).fill(0);
  for (const x of s.timeline) {
    for (let t = x.start.t; t < x.end.t;) {
      const z = zoneAt(zone, t);
      if (!z) break; // reported by the Zone checks
      const wall = t + z.offset - base;
      const next = Math.min(x.end.t, z.end, t + 3600 - (((wall % 3600) + 3600) % 3600));
      const h = Math.floor(wall / 3600);
      if (h >= 0 && h < 24) want[h]! += next - t;
      t = next;
    }
  }
  for (let h = 0; h < 24; h++) if (want[h] !== s.hourly[h]) fail(`$.Snapshot.Unified.HourlySeconds[${h}]`, 'does not match Timeline');
}

/**
 * V2 Zone against the day: every stretch is on the requested date, the
 * stretches cover exactly what Details cover, and every time inside a stretch
 * carries its offset. A time on no stretch can only be the end of a window,
 * read with its own offset.
 */
function zoneMatch(s: Snapshot, zone: ZoneSeg[], fail: Fail): void {
  const dn = dayNumber(s.date);
  for (const [i, z] of zone.entries()) {
    if (Math.floor((z.start + z.offset) / 86400) !== dn || Math.floor((z.end - 1 + z.offset) / 86400) !== dn) fail(`$.Zone[${i}]`, 'not on the requested date');
  }
  const win = windows(zone);
  const det = windows(s.details.map((d) => ({ start: d.start.t, end: d.end.t, offset: 0 })));
  if (win.length !== det.length || win.some((w, i) => w.start !== det[i]!.start || w.end !== det[i]!.end)) fail('$.Zone', 'does not cover exactly the Details');
  const ends = new Set(win.map((w) => w.end));
  const time = (i: Instant, path: string, isEnd: boolean) => {
    const z = zoneAt(zone, i.t);
    if (z ? z.offset !== i.offset : !(isEnd && ends.has(i.t))) fail(path, z ? 'offset differs from Zone' : 'outside Zone');
  };
  for (const [k, d] of s.details.entries()) { time(d.start, `$.Snapshot.Details[${k}].Start`, false); time(d.end, `$.Snapshot.Details[${k}].End`, true); }
  for (const [k, x] of s.timeline.entries()) { time(x.start, `$.Snapshot.Unified.Timeline[${k}].Start`, false); time(x.end, `$.Snapshot.Unified.Timeline[${k}].End`, true); }
}

export interface ParseOptions {
  /** The source promised V2: anything else is refused. */
  v2?: boolean;
}

/** Validate and convert one day, V1 or V2. `date` is the date that was asked for. */
export function parseSnapshot(raw: unknown, date: string, opts: ParseOptions = {}): Snapshot {
  const s = parseShape(raw, date, opts);
  consistency(s, (path, message) => { throw bad(path, message); });
  return s;
}

const V2_FIELDS = ['Version', 'Snapshot', 'Targets', 'Keys', 'Zone'] as const;

/**
 * Shape, names and ordering only; `reconcile` then lists every disagreement.
 * A root with any V2 field (in any letter case) is V2 and must be complete:
 * a V2 day is never read as V1, whatever V1 fields it also carries.
 */
export function parseShape(raw: unknown, date: string, opts: ParseOptions = {}): Snapshot {
  const root = obj(raw, '$');
  const v2 = Object.keys(root).some((k) => V2_FIELDS.some((f) => f.toLowerCase() === k.toLowerCase()));
  if (!v2) {
    if (opts.v2) throw bad('$.Version', 'missing');
    const s = body(root, date, '$', false);
    const { targets, own } = legacyOwners(s.timeline);
    return { ...s, timeline: s.timeline.map((x, i) => ({ ...x, own: own[i]! })), targets };
  }
  if (!Object.hasOwn(root, 'Version')) throw bad('$.Version', 'missing');
  if (root.Version !== 2) throw bad('$.Version', 'unsupported version');
  exact(root, V2_FIELDS, '$');
  const s = body(exact(obj(root.Snapshot, '$.Snapshot'), ['Unified', 'AppsRanking', 'Details'], '$.Snapshot'), date, '$.Snapshot', true);
  const seen = new Set<string>();
  const targets = list(root.Targets, '$.Targets', true).map((t, i): Owner => {
    const p = `$.Targets[${i}]`;
    const kn = kindName(exact(obj(t, p), ['Kind', 'Name'], p), p, false);
    const key = targetKey(kn);
    if (seen.has(key)) throw bad(p, 'duplicate target');
    seen.add(key);
    return { ...kn, key, rank: i };
  });
  const keys = exact(obj(root.Keys, '$.Keys'), ['Unified', 'Apps'], '$.Keys');
  const pick = (name: 'Unified' | 'Apps') => {
    const v = list(keys[name], `$.Keys.${name}`, true);
    if (v.length !== s.timeline.length) throw bad(`$.Keys.${name}`, 'expected one key per Timeline entry');
    return v.map((k, i) => {
      const n = int(k, `$.Keys.${name}[${i}]`);
      if (n < 0 || n >= targets.length) throw bad(`$.Keys.${name}[${i}]`, 'index out of range');
      return targets[n]!;
    });
  };
  const merged = pick('Unified'), app = pick('Apps');
  const zone = list(root.Zone, '$.Zone', true).map((z, i): ZoneSeg => {
    const p = `$.Zone[${i}]`;
    const o = exact(obj(z, p), ['Start', 'End', 'Offset'], p);
    const seg = { start: int(o.Start, `${p}.Start`), end: int(o.End, `${p}.End`), offset: int(o.Offset, `${p}.Offset`) };
    if (seg.end <= seg.start) throw bad(p, 'End must be after Start');
    // RFC 3339 carries whole minutes up to ±23:59.
    if (seg.offset % 60 !== 0 || Math.abs(seg.offset) >= 86400) throw bad(`${p}.Offset`, 'not a whole-minute offset');
    return seg;
  });
  if (!zone.length) throw bad('$.Zone', 'expected at least one stretch');
  for (let i = 1; i < zone.length; i++) {
    const a = zone[i - 1]!, b = zone[i]!;
    if (b.start < a.end) throw bad(`$.Zone[${i}]`, 'stretches overlap or are out of order');
    if (b.start === a.end && b.offset === a.offset) throw bad(`$.Zone[${i}]`, 'adjacent stretch with the same offset');
  }
  return { ...s, version: 2, timeline: s.timeline.map((x, i) => ({ ...x, own: { merged: merged[i]!, app: app[i]! } })), targets, zone };
}

type Body = Omit<Snapshot, 'timeline' | 'targets'> & { timeline: Omit<Interval, 'own'>[] };

/** The DaySnapshot itself: V1 at the root, V2 under Snapshot with every field present and no nulls. */
function body(root: Obj, date: string, P: string, strict: boolean): Body {
  const U = `${P}.Unified`;
  const u = obj(root.Unified, U);
  if (strict) exact(u, ['Date', 'TotalSeconds', 'HourlySeconds', 'CategorySeconds', 'Timeline', 'Ranking'], U);
  const day = str(u.Date, `${U}.Date`);
  if (!isDate(day)) throw bad(`${U}.Date`, 'not a calendar date');
  if (day !== date) throw bad(`${U}.Date`, 'not the requested date');
  const total = secs(u.TotalSeconds, `${U}.TotalSeconds`);
  const hourlyRaw = list(u.HourlySeconds, `${U}.HourlySeconds`, strict);
  if (hourlyRaw.length !== 24) throw bad(`${U}.HourlySeconds`, 'expected 24 entries');
  const hourly = hourlyRaw.map((v, i) => secs(v, `${U}.HourlySeconds[${i}]`));
  const categories = new Map<string, number>();
  if (strict || (u.CategorySeconds !== null && u.CategorySeconds !== undefined)) {
    for (const [i, [k, v]] of Object.entries(obj(u.CategorySeconds, `${U}.CategorySeconds`)).entries()) {
      categories.set(categoryId(k, `${U}.CategorySeconds{${i}}`), secs(v, `${U}.CategorySeconds{${i}}`));
    }
  }
  const timeline = list(u.Timeline, `${U}.Timeline`, strict).map((x, i) => {
    const p = `${U}.Timeline[${i}]`;
    const o = obj(x, p);
    if (strict) exact(o, ['Start', 'End', 'App', 'Domain', 'Category'], p);
    return {
      ...span(o, p, strict),
      app: appName(o.App, `${p}.App`),
      domain: domain(o.Domain, `${p}.Domain`, true),
      category: categoryId(str(o.Category, `${p}.Category`), `${p}.Category`),
    };
  });
  ordered(timeline, `${U}.Timeline`);
  const details = list(root.Details, `${P}.Details`, strict).map((x, i): Detail => {
    const p = `${P}.Details[${i}]`;
    const o = obj(x, p);
    if (strict) exact(o, ['Start', 'End', 'Reason'], p);
    const r = o.Reason;
    if (typeof r !== 'number' || !Number.isInteger(r) || r < 0 || r > 11) throw bad(`${p}.Reason`, 'expected 0..11');
    return { ...span(o, p, strict), reason: r as ReasonCode };
  });
  ordered(details, `${P}.Details`);
  return {
    version: 1,
    date,
    total,
    hourly,
    categories,
    timeline,
    ranking: usages(u.Ranking, `${U}.Ranking`, false, strict),
    appsRanking: usages(root.AppsRanking, `${P}.AppsRanking`, true, strict),
    details,
    zone: null,
  };
}

/**
 * All disagreements of one snapshot, for tests and the sample checker. The
 * runtime runs the same check inside parseSnapshot and stops at the first.
 */
export function reconcile(s: Snapshot): string[] {
  const out: string[] = [];
  consistency(s, (path, message) => out.push(`${path}: ${message}`));
  return out;
}
