// Beside the lists: every day of half a year as a square, and at which hours
// of a week something is used.

import { dates, dayOfWeek, hoursOf, secondsOf, type Pick } from '../data/stats.ts';
import type { DaySum } from '../data/sums.ts';
import { dayNumber } from '../data/time.ts';
import type { DayModel } from '../data/model.ts';
import { css, h, pct, type Child } from './dom.ts';
import { clock, dayName, fmtDur, monthName, weekdayName } from './format.ts';
import { icon } from './icons.ts';
import { halfYear, WEEKS, type Look } from './look.ts';

/** Seconds per shade: a busy day is dark while a usual one is not. */
function shades(values: number[]): (v: number) => number {
  const used = values.filter(Boolean).sort((a, b) => a - b), step = (used[Math.floor(used.length * 0.86)] ?? 60) / 4;
  return (v) => (v ? Math.min(5, Math.ceil(v / step)) : 0);
}

/** One square a day and one column a week, as on GitHub. Each leads to its day. */
export function squares(l: Look): HTMLElement {
  const { ctx, span, pick } = l, { today, firstDate } = ctx, { from, to } = halfYear(span, today), all = dates(from, to), column = (d: string) => Math.floor((dayNumber(d) - dayNumber(from)) / 7);
  const value = (d: string) => { const s = ctx.sum(d); return s && secondsOf(s.uses, pick); }, shade = shades(all.map((d) => value(d) ?? 0)), stop = to < today ? to : today;
  const square = (d: string, i: number) => {
    const known = ctx.connected && (firstDate === null || d >= firstDate) && d <= today, v = known ? value(d) : 0, name = `${dayName(d, today)} ${weekdayName(d)}`;
    const says = !known ? '没有记录' : v === undefined ? ctx.sumsFailed ? '没读出来' : '正在读取' : v ? fmtDur(v) : '没用过';
    const el = h(known ? 'button' : 'span', {
      class: `sq${known ? '' : ' none'}${span.by !== 'year' && d >= span.from && d <= span.to ? ' on' : ''}`, 'data-l': shade(v ?? 0), 'data-tip': `${name}\t${says}`,
      ...(known ? { 'data-open': `day:${d}`, 'data-fk': `sq:${d}`, tabindex: d === stop ? 0 : -1, 'aria-label': `${name} ${says}` } : {}),
    });
    return i ? el : css(el, { 'grid-row': dayOfWeek(d) + 1 });
  };
  // A month's name stands over the week it begins in.
  const names = all.filter((d) => d.endsWith('-01')).map((d) => css(h('span', null, monthName(d)), { '--at': column(d) }));
  return css(h('section', { class: 'past', 'aria-labelledby': 'past-h' }, h('h2', { id: 'past-h' }, '每天',
    ctx.sumsFailed && l.status !== 'failed' ? h('button', { class: 'link', 'data-act': 'retry', 'data-fk': 'retry' }, icon('retry'), '有几天没读出来') : null),
  h('div', { class: 'wall' }, h('div', { class: 'months', 'aria-hidden': 'true' }, names), h('div', { class: 'names', 'aria-hidden': 'true' }, ['一', '三', '五', '日'].map((x) => h('span', null, x))),
    h('div', { class: 'cells', role: 'group', 'aria-label': '每天用了多久' }, all.map(square)))), { '--cols': WEEKS, '--hue': l.hue });
}

/** Where the picked use lies on the day, joined where the eye cannot part it. */
function spots(day: DayModel, pick: Pick): [from: number, to: number][] {
  const out: [number, number][] = [];
  for (const x of day.snapshot.timeline) {
    if (!pick({ category: x.category, target: x.own.merged })) continue;
    const from = x.start.wall, to = x.end.date === day.date ? x.end.wall : 86400, last = out.at(-1);
    if (last && from - last[1] < 120) last[1] = to; else out.push([from, to]);
  }
  return out;
}

const section = (l: Look, start: number, ...more: Child[]) => {
  const ticks = Array.from({ length: (24 - start) / 3 + 1 }, (_, i) => start + 3 * i);
  return css(h('section', { class: `when${start ? '' : ' night'}`, 'aria-labelledby': 'when-h' }, h('h2', { id: 'when-h' }, '几点在用'), more,
    h('div', { class: 'scale', 'aria-hidden': 'true' }, ticks.map((t, i) => css(h('span', null, t, i ? '' : ' 点'), { left: pct(i / (ticks.length - 1)) })))), { '--hue': l.hue });
};

/** Each day of a week as a strip from morning to night. */
function strips(l: Look): HTMLElement {
  const { ctx, span, pick, start } = l, x = (sec: number) => (sec / 3600 - start) / (24 - start), known = new Map(l.days.map((d) => [d.date, d]));
  const parts = (d: DaySum): [number, number][] => { const day = pick && ctx.day(d.date); return !pick ? d.runs.map((r) => [r.start, r.end]) : day ? spots(day, pick) : []; };
  return section(l, start, h('ol', null, dates(span.from, span.to).map((date) => {
    const d = known.get(date), all = d ? parts(d) : [], tip = all.length ? `${dayName(date, ctx.today)} ${weekdayName(date)}\t${clock(all[0]![0])}–${clock(all.at(-1)![1])}` : null;
    return h('li', { class: date > ctx.today ? 'later' : null }, h('span', null, weekdayName(date)),
      h('div', { class: 'track', 'data-tip': tip, role: tip && 'img', 'aria-label': tip?.replace('\t', ' ') }, all.map(([a, b]) => css(h('i'), { left: pct(x(a)), width: pct(x(b) - x(a)) }))));
  })));
}

/** Average use by day of the week and hour. */
function grid(l: Look): HTMLElement {
  const { ctx, days, pick } = l, over = days.filter((d) => d.date !== ctx.today), avg = hoursOf(over.some((d) => secondsOf(d.uses, pick)) ? over : days, pick), unit = Math.max(60, ...avg.flat()) / 5;
  const start = avg.some((r) => r.slice(0, 6).some((v) => v >= 60)) ? 0 : 6, name = (i: number) => `周${'一二三四五六日'[i]}`;
  return section(l, start, css(h('div', { class: 'week7' }, avg.map((r, i) => [h('span', null, name(i)), r.slice(start).map((v, t) =>
    h('i', { class: 'sq', 'data-l': v < 60 ? 0 : Math.min(5, Math.ceil(v / unit)), 'data-tip': `${name(i)} ${t + start} 点到 ${t + start + 1} 点\t${v < 60 ? '一般不用' : `平均 ${fmtDur(Math.round(v))}`}` }))])), { '--n': 24 - start }));
}

export const habit = (l: Look): HTMLElement => (l.span.by === 'week' ? strips(l) : grid(l));
