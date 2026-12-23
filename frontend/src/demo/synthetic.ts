// Synthetic DaySnapshot producer for the demo page and tests only.
// Fictional apps and example.* domains; reasons are assigned directly, it does
// not model the backend's timing rules. Output follows the encoding/json shape.

import type { RawDaySnapshot, RawDetail, RawInterval, RawUsage } from '../data/contract.ts';
import { Reason } from '../data/contract.ts';
import type { DaySource } from '../data/source.ts';
import { addDays, dayNumber, localDate, localMidnight, toRfc3339Local } from '../data/time.ts';

interface Target { app: string; domain?: string; cat: string }
/** Wall-clock minutes from local midnight; `t` is the target for counted reasons. */
interface Seg { s: number; e: number; r: number; t?: Target }

const T: Record<string, Target> = {
  code: { app: 'Code Studio', cat: 'work' },
  term: { app: 'Terminal', cat: 'work' },
  chat: { app: 'Chatter', cat: 'communication' },
  mail: { app: 'Mailbox', cat: 'communication' },
  note: { app: 'Notebook', cat: 'study' },
  player: { app: 'Player', cat: 'entertainment' },
  repo: { app: 'Browser', domain: 'code.example.org', cat: 'work' },
  repo2: { app: 'Navigator', domain: 'code.example.org', cat: 'work' },
  docs: { app: 'Navigator', domain: 'docs.example.com', cat: 'study' },
  video: { app: 'Browser', domain: 'video.example.net', cat: 'entertainment' },
  forum: { app: 'Browser', domain: 'forum.example.com', cat: 'entertainment' },
  news: { app: 'Browser', domain: 'news.example.org', cat: 'other' },
  web: { app: 'Browser', cat: 'other' },
};

const m = (hhmm: string) => { const [h, mm] = hhmm.split(':').map(Number) as [number, number]; return h * 60 + mm; };
const S = (a: string, b: string, r: number, t?: keyof typeof T): Seg => ({ s: m(a), e: b === '24:00' ? 1440 : m(b), r, ...(t ? { t: T[t]! } : {}) });
const A = Reason.Active, V = Reason.Video, I = Reason.DeductedIdle;

function featured(): Seg[] {
  return [
    S('00:00', '00:21', V, 'video'),
    S('00:21', '00:32', A, 'forum'),
    S('08:52', '09:14', A, 'chat'),
    S('09:14', '10:17', A, 'code'),
    S('10:17', '10:20', Reason.ShortIdle, 'code'),
    S('10:20', '10:28', I),
    S('10:28', '10:58', A, 'repo'),
    S('10:58', '11:24', A, 'code'),
    S('11:24', '11:40', A, 'docs'),
    S('11:40', '12:05', A, 'term'),
    S('12:05', '13:10', Reason.Locked),
    S('13:10', '13:47', A, 'mail'),
    S('13:47', '13:51', Reason.Excluded),
    S('13:51', '14:49', A, 'note'),
    S('14:49', '14:58', A, 'web'),
    S('14:58', '15:05', I),
    S('15:05', '15:39', A, 'repo2'),
    S('15:39', '16:05', A, 'code'),
    S('16:05', '16:07', A, 'term'),
    S('16:07', '16:40', Reason.Paused),
    S('20:30', '23:59', V, 'video'),
  ];
}

function rng(seed: number): () => number {
  return () => {
    seed |= 0; seed = (seed + 0x6d2b79f5) | 0;
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}
function pick(r: () => number, pool: [keyof typeof T, number][]): keyof typeof T {
  const tot = pool.reduce((a, p) => a + p[1], 0);
  let x = r() * tot;
  for (const p of pool) if ((x -= p[1]) < 0) return p[0];
  return pool[0]![0];
}
const WORK: [keyof typeof T, number][] = [['code', 6], ['repo', 3], ['term', 2], ['docs', 1], ['note', 2], ['mail', 2], ['chat', 2], ['web', 0.6], ['repo2', 1], ['news', 0.5]];
const PLAY: [keyof typeof T, number][] = [['video', 4], ['forum', 2], ['chat', 2], ['player', 1], ['web', 0.6], ['code', 1]];

function generated(seed: number, weekend: boolean): Seg[] {
  const r = rng(seed), segs: Seg[] = [];
  let t = weekend ? 600 + Math.floor(r() * 90) : 520 + Math.floor(r() * 50);
  const block = (until: number, pool: [keyof typeof T, number][]) => {
    while (t < until - 6) {
      if (r() < 0.13) { const d = 6 + Math.floor(r() * 8); segs.push({ s: t, e: t + d, r: I }); t += d; continue; }
      const id = pick(r, pool), d = Math.min(until - t, 6 + Math.floor(r() * (weekend ? 30 : 44)));
      segs.push({ s: t, e: t + d, r: id === 'video' ? V : A, t: T[id]! }); t += d;
    }
  };
  block(weekend ? 780 : 720, weekend ? PLAY : WORK);
  const lunch = 45 + Math.floor(r() * 30);
  segs.push({ s: t, e: t + lunch, r: Reason.Locked }); t += lunch;
  block(weekend ? 960 : 1050 + Math.floor(r() * 40), weekend ? PLAY : WORK);
  if (r() < 0.3) segs.push({ s: t, e: t + 20, r: Reason.Paused });
  t = 1220 + Math.floor(r() * 60);
  block(t + 40 + Math.floor(r() * 70), PLAY);
  return segs;
}

/** Wall-clock segments for a date relative to `today`, or null for no data. Further back than two weeks there are holidays too. */
export function demoSegments(date: string, today: string, days = 14): Seg[] | null {
  const back = dayNumber(today) - dayNumber(date);
  if (back < 0 || back >= days || back === 4 || back === 11 || (back > 13 && (back % 97 < 9 || back % 23 === 5))) return null;
  if (back === 0) return featured();
  const wd = new Date(dayNumber(date) * 86400000).getUTCDay();
  const segs = generated(back * 977 + 31, wd === 0 || wd === 6);
  if (back === 1) return segs.filter((x) => x.e <= 1420).concat([S('23:52', '24:00', V, 'video')]);
  return segs;
}

/** Build a DaySnapshot from wall-clock segments, clipped at `nowSec`. */
export function snapshotFrom(date: string, segs: Seg[], nowSec: number): RawDaySnapshot {
  const [y, mo, d] = date.split('-').map(Number) as [number, number, number];
  const epoch = (min: number) => Math.floor(new Date(y, mo - 1, d, 0, min).getTime() / 1000);
  const dayStart = localMidnight(date), dayEnd = localMidnight(addDays(date, 1));
  const stop = Math.min(dayEnd, Math.max(dayStart, nowSec));

  const spans: { s: number; e: number; r: number; t?: Target }[] = [];
  let cursor = dayStart;
  for (const x of [...segs].sort((a, b) => a.s - b.s)) {
    const s = Math.max(epoch(x.s), cursor), e = Math.min(epoch(x.e), stop);
    if (e <= s) continue;
    spans.push({ ...x, s, e });
    cursor = e;
  }

  const details: RawDetail[] = [];
  const pushDetail = (s: number, e: number, r: number) => {
    const last = details[details.length - 1];
    if (last && last.Reason === r && last.End === toRfc3339Local(s)) { last.End = toRfc3339Local(e); return; }
    details.push({ Start: toRfc3339Local(s), End: toRfc3339Local(e), Reason: r });
  };
  let t = dayStart;
  for (const x of spans) {
    if (x.s > t) pushDetail(t, x.s, Reason.Unobserved);
    pushDetail(x.s, x.e, x.r);
    t = x.e;
  }
  if (t < dayEnd) pushDetail(t, dayEnd, Reason.Unobserved);

  const counted = spans.filter((x) => x.t && (x.r === A || x.r === V || x.r === Reason.ShortIdle));
  const timeline: RawInterval[] = [];
  const hourly = new Array<number>(24).fill(0);
  const cats: Record<string, number> = {};
  const unified = new Map<string, RawUsage>(), apps = new Map<string, RawUsage>();
  const add = (map: Map<string, RawUsage>, kind: string, name: string, n: number) => {
    const k = `${kind}:${name}`;
    const u = map.get(k) ?? { Kind: kind, Name: name, Seconds: 0 };
    u.Seconds += n;
    map.set(k, u);
  };
  let total = 0;
  for (const x of counted) {
    const tg = x.t!, n = x.e - x.s;
    total += n;
    cats[tg.cat] = (cats[tg.cat] ?? 0) + n;
    add(unified, tg.domain ? 'site' : 'app', tg.domain ?? tg.app, n);
    add(apps, 'app', tg.app, n);
    for (let a = x.s; a < x.e;) {
      const h = new Date(a * 1000);
      const next = new Date(a * 1000); next.setMinutes(60, 0, 0);
      const b = Math.min(x.e, Math.floor(next.getTime() / 1000));
      hourly[h.getHours()]! += b - a;
      a = b;
    }
    const last = timeline[timeline.length - 1];
    if (last && last.End === toRfc3339Local(x.s) && last.App === tg.app && last.Domain === (tg.domain ?? '') && last.Category === tg.cat) {
      last.End = toRfc3339Local(x.e);
    } else {
      timeline.push({ Start: toRfc3339Local(x.s), End: toRfc3339Local(x.e), App: tg.app, Domain: tg.domain ?? '', Category: tg.cat });
    }
  }
  const order = (a: RawUsage, b: RawUsage) => b.Seconds - a.Seconds || (a.Name < b.Name ? -1 : 1);
  return {
    Unified: { Date: date, TotalSeconds: total, HourlySeconds: hourly, CategorySeconds: cats, Timeline: timeline, Ranking: [...unified.values()].sort(order) },
    AppsRanking: [...apps.values()].sort(order),
    Details: details,
  };
}

/** Demo source. Synthetic data only; the UI labels it as a sample. */
export function demoSource(clock: () => number, delayMs = 0, first?: string, days = 14): DaySource {
  return {
    kind: 'demo',
    // The demo writes its days in the viewer's zone, so that zone also names today.
    today: (ms) => localDate(ms),
    get firstDate() {
      const own = addDays(localDate(clock()), 1 - days);
      return first && first > own ? first : own;
    },
    async readDay(date) {
      if (delayMs) await new Promise((r) => setTimeout(r, delayMs));
      const now = clock();
      const segs = demoSegments(date, localDate(now), days);
      return segs ? snapshotFrom(date, segs, Math.floor(now / 1000)) : null;
    },
  };
}
