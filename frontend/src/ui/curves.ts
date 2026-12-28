// 平时几点用, of anything longer than a week: how much of each hour of the day
// is used on an average weekday, as a filled line, and on an average weekend
// day, as a dotted one.

import { usual } from '../data/habit.ts';
import { both, words } from '../i18n/words.ts';
import { path, runs, spot, type Spot } from './curve.ts';
import { css, draw, h, pct } from './dom.ts';
import { clock, fmtDur } from './format.ts';
import { hourScale, warm } from './hours.ts';
import type { Look } from './look.ts';

/** The drawing is stretched to the room there is; these are its own measures. */
const WIDE = 240, HIGH = 128;

const t = words({
  little: both('不到 1 分钟', 'Under 1 min'),
  unused: both('没用过', 'Not used'),
  oneHour: both((x: number) => `${x} 点到 ${x + 1} 点`, (x: number) => `${clock(x * 3600)}–${clock((x + 1) * 3600)}`),
  weekdays: both('工作日', 'Weekdays'),
  weekends: both('周末', 'Weekends'),
  average: both('平均', 'Average'),
  weekday: both((i: number) => `周${'一二三四五六日'[i]}`, (i: number) => ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'][i]!),
  most: both((name: string, when: string, much: string) => `${name}最多在 ${when}，平均 ${much}`, (name: string, when: string, much: string) => `${name}: most at ${when}, ${much} on average`),
  none: both((name: string) => `${name}没用过`, (name: string) => `${name}: not used`),
  join: both('；', '. '),
  usual: both('平时几点用', 'Usual hours'),
  mark: both((v: number) => `${v} 分`, (v: number) => `${v} min`),
});

const told = (sec: number) => (sec >= 60 ? fmtDur(Math.round(sec)) : sec > 0 ? t.little : t.unused);

export function curves(l: Look): HTMLElement {
  const u = usual(l.days, l.ctx.today, l.pick), minutes = (xs: number[] | null) => xs && xs.map((s) => s / 60);
  const weekdays = minutes(u.weekdays), weekend = minutes(u.weekend);
  // Room over the highest point for its name; lines across every 10 or 20 minutes.
  const full = Math.max(20, Math.ceil((Math.max(0, ...(weekdays ?? []), ...(weekend ?? [])) * 1.3) / 10) * 10), step = full > 30 ? 20 : 10;
  const marks = Array.from({ length: Math.ceil(full / step) - 1 }, (_, i) => (i + 1) * step);
  const x = (hour: number) => (hour / 24) * WIDE, y = (v: number) => HIGH - 1 - (v / full) * (HIGH - 2);
  const line = (values: number[], kind: string) => runs(values).map((r) => [
    kind === 'day' ? draw('path', { class: 'area', d: `${path(r, x, y)}L${x(r.at(-1)![0])},${y(0)}L${x(r[0]![0])},${y(0)}Z`, fill: 'url(#usual-fade)' }) : null,
    draw('path', { class: `line ${kind}`, d: path(r, x, y) }),
  ]);
  const used = (xs: number[] | null): xs is number[] => !!xs && xs.some(Boolean);
  const names: [kind: string, name: string, at: Spot][] = [];
  if (used(weekdays)) names.push(['day', t.weekdays, spot(weekdays, weekend, null, full, 3.6, full * 0.14)]);
  if (used(weekend)) names.push(['end', t.weekends, spot(weekend, weekdays, names[0]?.[2] ?? null, full, 2.6, full * 0.14)]);
  const peak = used(weekdays) ? weekdays.indexOf(Math.max(...weekdays)) : null;
  const tip = (hour: number) => [`${t.oneHour(hour)}\t${t.average}`,
    ...([[t.weekdays, u.weekdays], [t.weekends, u.weekend]] as const).flatMap(([name, xs]) => (xs ? [`${name}\t${told(xs[hour]!)}`] : [])),
    ...u.days.flatMap((xs, i) => (xs ? [`${t.weekday(i)}\t${told(xs[hour]!)}`] : []))].join('\n');
  /** What the chart shows, for one who cannot see it. */
  const summary = ([[t.weekdays, u.weekdays], [t.weekends, u.weekend]] as const).flatMap(([name, xs]) => {
    if (!xs) return [];
    const most = Math.max(...xs);
    return [most ? t.most(name, t.oneHour(xs.indexOf(most)), told(most)) : t.none(name)];
  }).join(t.join);
  return css(h('section', { class: `when usual${warm(l.hue) ? ' warm' : ''}`, 'aria-labelledby': 'when-h' }, h('h2', { id: 'when-h' }, t.usual),
    h('div', { class: 'plot', role: 'img', 'aria-label': summary },
      draw('svg', { viewBox: `0 0 ${WIDE} ${HIGH}`, preserveAspectRatio: 'none' },
        draw('defs', {}, draw('linearGradient', { id: 'usual-fade', gradientUnits: 'userSpaceOnUse', x1: 0, y1: y(full), x2: 0, y2: y(0) },
          draw('stop', { offset: 0, 'stop-opacity': 0.45 }), draw('stop', { offset: 1, 'stop-opacity': 0 }))),
        [0, ...marks].map((v) => draw('line', { class: 'ground', x1: 0, x2: WIDE, y1: y(v), y2: y(v) })),
        weekdays ? line(weekdays, 'day') : null, weekend ? line(weekend, 'end') : null),
      marks.map((v) => css(h('span', { class: 'mark' }, t.mark(v)), { bottom: pct(v / full) })),
      peak === null ? null : css(h('i', { class: 'peak' }), { left: pct((peak + 0.5) / 24), bottom: pct(weekdays![peak]! / full) }),
      names.map(([kind, name, at]) => css(h('b', { class: kind }, name), { left: pct(at.hour / 24), bottom: pct(at.value / full) })),
      h('div', { class: 'hits' }, Array.from({ length: 24 }, (_, hour) => h('i', { 'data-tip': tip(hour) })))),
    hourScale()), { '--hue': l.hue });
}
