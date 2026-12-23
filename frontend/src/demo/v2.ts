// Synthetic V2 producer (activity/dayview shape) and a dynamic V2 source, for
// the demo page and tests only. It plays the host's part: the zone rule comes
// from Intl for an IANA zone, ownership and tie order are its own (site when a
// domain is known; kind, then name by UTF-8 bytes). None of the page's V2
// consumer code is used, so a test can compare the two.

import { Reason } from '../data/contract.ts';
import type { DaySource } from '../data/source.ts';
import { demoSegments } from './synthetic.ts';

interface Target { app: string; domain?: string; cat: string }
/** Wall-clock minutes from the day's midnight; `t` is the target for counted reasons. */
export interface Seg { s: number; e: number; r: number; t?: Target }

const fmts = new Map<string, Intl.DateTimeFormat>();
function parts(zone: string, t: number): number[] {
  let f = fmts.get(zone);
  if (!f) {
    f = new Intl.DateTimeFormat('en-US', { timeZone: zone, hourCycle: 'h23', year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric', second: 'numeric' });
    fmts.set(zone, f);
  }
  const o: Record<string, number> = {};
  for (const p of f.formatToParts(new Date(t * 1000))) if (p.type !== 'literal') o[p.type] = Number(p.value);
  return [o.year!, o.month!, o.day!, o.hour!, o.minute!, o.second!];
}

/** UTC offset of `zone` at epoch second t, east positive. */
export function offsetOf(zone: string, t: number): number {
  const [y, mo, d, h, mi, s] = parts(zone, t);
  return Date.UTC(y!, mo! - 1, d!, h!, mi!, s!) / 1000 - t;
}

/** Civil date of epoch ms in `zone`. */
export function civilDate(zone: string, ms: number): string {
  const [y, mo, d] = parts(zone, Math.floor(ms / 1000));
  return `${String(y).padStart(4, '0')}-${String(mo).padStart(2, '0')}-${String(d).padStart(2, '0')}`;
}

const utcDay = (date: string) => Date.parse(`${date}T00:00:00Z`) / 1000;

/** The date's stretches in `zone`: [start, end) Unix seconds at one offset each, joined when adjacent and equal. */
export function stretches(zone: string, date: string): { Start: number; End: number; Offset: number }[] {
  const lo = utcDay(date) - 16 * 3600, hi = utcDay(date) + 40 * 3600;
  // Offset changes: every 15 minutes, then the exact second.
  const cuts = [lo];
  for (let t = lo; t < hi; t += 900) {
    const u = Math.min(t + 900, hi);
    if (offsetOf(zone, t) === offsetOf(zone, u)) continue;
    let a = t, b = u;
    while (b - a > 1) { const m = Math.floor((a + b) / 2); if (offsetOf(zone, m) === offsetOf(zone, t)) a = m; else b = m; }
    cuts.push(b);
  }
  cuts.push(hi);
  const out: { Start: number; End: number; Offset: number }[] = [];
  for (let i = 0; i + 1 < cuts.length; i++) {
    const off = offsetOf(zone, cuts[i]!);
    const a = Math.max(cuts[i]!, utcDay(date) - off), b = Math.min(cuts[i + 1]!, utcDay(date) + 86400 - off);
    if (b <= a) continue;
    const last = out[out.length - 1];
    if (last && last.End === a && last.Offset === off) last.End = b;
    else out.push({ Start: a, End: b, Offset: off });
  }
  return out;
}

const pad = (n: number) => String(n).padStart(2, '0');
/** RFC 3339 at the zone's real offset for that instant, whole seconds. */
export function rfc3339(zone: string, t: number): string {
  const off = offsetOf(zone, t);
  const [y, mo, d, h, mi, s] = parts(zone, t);
  const a = Math.abs(off);
  const z = off === 0 ? 'Z' : `${off < 0 ? '-' : '+'}${pad(Math.floor(a / 3600))}:${pad(Math.floor(a / 60) % 60)}`;
  return `${String(y).padStart(4, '0')}-${pad(mo!)}-${pad(d!)}T${pad(h!)}:${pad(mi!)}:${pad(s!)}${z}`;
}

const enc = new TextEncoder();
function bytes(a: string, b: string): number {
  const x = enc.encode(a), y = enc.encode(b);
  for (let i = 0; i < Math.min(x.length, y.length); i++) if (x[i] !== y[i]) return x[i]! - y[i]!;
  return x.length - y.length;
}

/** One V2 day from wall-clock segments in `zone`, clipped at `nowSec`. Empty segments give an empty day. */
export function v2Day(zone: string, date: string, segs: Seg[], nowSec: number): unknown {
  const zs = stretches(zone, date);
  // A wall minute's instant: the first stretch showing it; a skipped one moves to the next stretch.
  const epoch = (min: number) => {
    const w = utcDay(date) + min * 60;
    for (const z of zs) { const t = w - z.Offset; if (t >= z.Start && t < z.End) return t; }
    if (min >= 1440) return zs[zs.length - 1]!.End;
    return zs.find((z) => z.Start > w - z.Offset)?.Start ?? zs[zs.length - 1]!.End;
  };
  const stop = Math.max(zs[0]!.Start, Math.min(nowSec, zs[zs.length - 1]!.End));
  const spans: { s: number; e: number; r: number; t?: Target }[] = [];
  let cursor = zs[0]!.Start;
  for (const x of [...segs].sort((a, b) => a.s - b.s)) {
    const a = Math.max(epoch(x.s), cursor), b = Math.min(epoch(x.e), stop);
    if (b > a) { spans.push({ ...x, s: a, e: b }); cursor = b; }
  }
  // Keep only the date's own seconds: a span over time lent to another date is cut there.
  const own: typeof spans = [];
  for (const x of spans) for (const z of zs) { const a = Math.max(x.s, z.Start), b = Math.min(x.e, z.End); if (b > a) own.push({ ...x, s: a, e: b }); }

  const details: { Start: string; End: string; Reason: number }[] = [];
  let lastEnd = -1;
  const push = (a: number, b: number, r: number) => {
    const last = details[details.length - 1];
    if (last && last.Reason === r && lastEnd === a) { last.End = rfc3339(zone, b); lastEnd = b; return; }
    details.push({ Start: rfc3339(zone, a), End: rfc3339(zone, b), Reason: r });
    lastEnd = b;
  };
  for (const z of zs) {
    let t = z.Start;
    for (const x of own) {
      if (x.e <= z.Start || x.s >= z.End) continue;
      if (x.s > t) push(t, x.s, Reason.Unobserved);
      push(x.s, x.e, x.r);
      t = x.e;
    }
    if (t < z.End) push(t, z.End, Reason.Unobserved);
  }

  const counted = own.filter((x) => x.t && (x.r === Reason.Active || x.r === Reason.Video || x.r === Reason.ShortIdle));
  const timeline: { Start: string; End: string; App: string; Domain: string; Category: string }[] = [];
  const ends: number[] = [];
  const hourly = new Array<number>(24).fill(0);
  const cats: Record<string, number> = {};
  const uni = new Map<string, number>(), apps = new Map<string, number>();
  const tl: { u: string; a: string }[] = [];
  let total = 0;
  for (const x of counted) {
    const tg = x.t!, n = x.e - x.s;
    total += n;
    cats[tg.cat] = (cats[tg.cat] ?? 0) + n;
    const u = tg.domain ? `site\u0000${tg.domain}` : `app\u0000${tg.app}`, a = `app\u0000${tg.app}`;
    uni.set(u, (uni.get(u) ?? 0) + n);
    apps.set(a, (apps.get(a) ?? 0) + n);
    for (let t = x.s; t < x.e;) {
      const off = offsetOf(zone, t), wall = t + off - utcDay(date);
      const b = Math.min(x.e, t + 3600 - (wall % 3600), ...zs.filter((z) => z.Start > t).map((z) => z.Start), ...zs.filter((z) => z.End > t).map((z) => z.End));
      hourly[Math.floor(wall / 3600)]! += b - t;
      t = b;
    }
    const last = timeline[timeline.length - 1];
    if (last && ends[ends.length - 1] === x.s && last.App === tg.app && last.Domain === (tg.domain ?? '') && last.Category === tg.cat) {
      last.End = rfc3339(zone, x.e);
      ends[ends.length - 1] = x.e;
    } else {
      timeline.push({ Start: rfc3339(zone, x.s), End: rfc3339(zone, x.e), App: tg.app, Domain: tg.domain ?? '', Category: tg.cat });
      ends.push(x.e);
      tl.push({ u, a });
    }
  }
  const keys = [...new Set([...uni.keys(), ...apps.keys()])].sort((p, q) => {
    const [pk, pn] = p.split('\u0000') as [string, string], [qk, qn] = q.split('\u0000') as [string, string];
    return bytes(pk, qk) || bytes(pn, qn);
  });
  const idx = new Map(keys.map((k, i) => [k, i]));
  const row = (k: string, n: number) => { const [Kind, Name] = k.split('\u0000') as [string, string]; return { Kind, Name, Seconds: n }; };
  const rank = (m: Map<string, number>) => [...m].sort((p, q) => q[1] - p[1] || idx.get(p[0])! - idx.get(q[0])!).map(([k, n]) => row(k, n));
  return {
    Version: 2,
    Snapshot: {
      Unified: { Date: date, TotalSeconds: total, HourlySeconds: hourly, CategorySeconds: cats, Timeline: timeline, Ranking: rank(uni) },
      AppsRanking: rank(apps),
      Details: details,
    },
    Targets: keys.map((k) => { const [Kind, Name] = k.split('\u0000') as [string, string]; return { Kind, Name }; }),
    Keys: { Unified: tl.map((x) => idx.get(x.u)!), Apps: tl.map((x) => idx.get(x.a)!) },
    Zone: zs,
  };
}

export interface DemoV2Source extends DaySource {
  /** Switch the host's zone rule; the marker moves even when nothing else does. */
  setZone(zone: string): void;
}

/** Dynamic V2 demo source: today and every day by one zone rule, a marker that moves with the rule. */
export function demoSourceV2(clock: () => number, zone: string, delayMs = 0, first?: string): DemoV2Source {
  let rule = zone, marker = 1;
  const today = (ms: number) => civilDate(rule, ms);
  return {
    kind: 'demo',
    version: 2,
    today,
    zoneRules: () => marker,
    get firstDate() {
      const d = new Date(Date.parse(`${today(clock())}T00:00:00Z`) - 13 * 864e5).toISOString().slice(0, 10);
      return first && first > d ? first : d;
    },
    setZone(z: string) { rule = z; marker++; },
    async readDay(date) {
      if (delayMs) await new Promise((r) => setTimeout(r, delayMs));
      const now = clock();
      return v2Day(rule, date, demoSegments(date, today(now)) ?? [], Math.floor(now / 1000));
    },
  };
}

/** Whether `zone` is an IANA zone this runtime knows. */
export function knownZone(zone: string): boolean {
  try { new Intl.DateTimeFormat('en-US', { timeZone: zone }); return true; } catch { return false; }
}

/** Epoch ms of a wall time "YYYY-MM-DDTHH:MM[:SS]" in `zone` (the first one, if repeated). */
export function zoneTime(zone: string, wall: string): number {
  const u = Date.parse(`${wall}Z`) / 1000;
  let t = u - offsetOf(zone, u);
  t = u - offsetOf(zone, t);
  return t * 1000;
}
