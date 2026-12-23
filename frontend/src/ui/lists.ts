// The lists under the chart: what the time went to, how a day went by, and
// when one app was used.

import type { Interval } from '../data/contract.ts';
import { byHour } from '../data/hours.ts';
import { dayRange, type DayModel } from '../data/model.ts';
import { rowsOf, secondsOf, sharesOf } from '../data/stats.ts';
import { stretches, type Stretch } from '../data/stretch.ts';
import type { Use } from '../data/sums.ts';
import { addDays, clockLabel } from '../data/time.ts';
import { css, h, type Child } from './dom.ts';
import { dayName, dur, fmtDur, percents, safeText } from './format.ts';
import { icon } from './icons.ts';
import type { Look } from './look.ts';
import { key } from './menu.ts';
import type { ViewCtx } from './state.ts';
import { hueOf, tile } from './tile.ts';

/** Rows before a list folds, unless hardly more would be left; and how many more each time it is asked. */
const ROWS = 8, MORE = 40;
const fold = <T>(rows: T[], more: number, by = ROWS): T[] => (rows.length < by + 2 ? rows : rows.slice(0, by + more * MORE));
const picture = (ctx: ViewCtx, name: string, kind: 'app' | 'site') => tile(name, kind, kind === 'app' ? ctx.book?.icon(name) ?? null : null);
const share = (el: HTMLElement, part: number) => css(el, { '--share': part.toFixed(4) });
const length = (sec: number, most: number) => share(h('span', { class: 'len' }, h('i', { 'aria-hidden': 'true' }), dur(sec)), sec / most);

/** The hour that was picked out, and the way back to the whole day. */
const hourChip = ({ ctx: { state: { hour } } }: Look) => (hour === null ? null
  : h('button', { class: 'btn only', 'data-hour': hour, 'data-fk': 'hour', 'aria-label': `只看 ${hour} 点，点一下看一整天` }, `${hour} 点`, icon('close')));

/** Categories as plain words, each with its colour; one narrows the whole page. */
function tabs(l: Look, uses: readonly Use[]): HTMLElement | null {
  const { state: { cat }, kinds } = l.ctx, cats = sharesOf(uses, kinds), parts = percents(cats.map((c) => c.seconds));
  if (cat !== null && !cats.some((c) => c.id === cat)) { cats.push({ id: cat, seconds: 0 }); parts.push(0); }
  if (cats.length < 2 && cat === null) return null;
  const tab = (id: string | null, name: string, ...more: Child[]) => h('button', { 'data-cat': id ?? '', 'data-fk': `cat:${id ?? ''}`, 'aria-pressed': String(cat === id) }, id === null ? null : key(kinds.of(id)), name, more);
  return h('div', { class: 'tabs', role: 'group', 'aria-label': '分类' }, tab(null, '全部'),
    cats.map((c, i) => tab(c.id, kinds.of(c.id).name, h('i', null, `${parts[i] || (c.seconds ? '<1' : 0)}%`))));
}

/** What it was spent on. */
export function ranking(l: Look): HTMLElement {
  const { ctx } = l, { hour, all } = ctx.state, uses = l.days.flatMap((d) => d.uses).filter((u) => hour === null || u.hour === hour);
  const rows = rowsOf(uses, l.pick), most = rows[0]?.seconds ?? 1, shown = all ? rows : fold(rows, 0), rest = rows.length - shown.length;
  return h('section', { class: 'rank', 'aria-label': '用了什么' }, h('header', null, hourChip(l), tabs(l, uses)),
    h('ol', null, shown.map((r) => css(h('li', null, h('button', { class: 'row', 'data-app': r.key, 'data-fk': `app:${r.key}` }, picture(ctx, r.name, r.kind), h('span', { class: 'name', title: safeText(r.name) }, safeText(r.name)), length(r.seconds, most))), { '--hue': hueOf(ctx.kinds.of(r.category).colour) }))),
    rows.length > fold(rows, 0).length ? h('button', { class: 'link rest', 'data-act': 'all', 'data-fk': 'all', 'aria-expanded': String(all) }, all ? '收起' : `另外 ${rest} 个`, icon('down')) : null);
}

/** The counted time of a day that is looked at: of the picked kind, and within the picked hour. */
function counted(l: Look, day: DayModel): Interval[] {
  const { pick, ctx: { state: { hour } } } = l, own = day.snapshot.timeline.filter((x) => !pick || pick({ category: x.category, target: x.own.merged }));
  return hour === null ? own : own.flatMap((x) => [...byHour(day, x)].filter((p) => p.hour === hour).map((p) => ({ ...x, start: day.at(p.from), end: day.at(p.to) })));
}

/** Less than this of something else is not worth a word. */
const NOTICED = 60;

/** The day as it went by, the latest first. */
export function history(l: Look): HTMLElement | null {
  const { ctx } = l, day = ctx.day(l.span.from);
  if (!day) return null;
  const rows = stretches(counted(l, day)).reverse(), shown = fold(rows, ctx.state.more, ROWS + 1), rest = rows.length - shown.length;
  const row = (s: Stretch) => {
    const top = s.parts[0]!, many = s.parts.filter((p) => p.seconds >= NOTICED).length, others = s.parts.length > 5 ? [`另外 ${s.parts.length - 4} 个`] : [];
    return h('li', null, h('button', { class: 'it', 'data-app': top.key, 'data-fk': `it:${s.start.t}`, 'data-tip': [`${dayRange(day, s.start, s.end)}\t${fmtDur(s.seconds)}`, ...s.parts.slice(0, others.length ? 4 : 5).map((p) => `${safeText(p.name, 24)}\t${fmtDur(p.seconds)}`), ...others].join('\n') },
      h('time', null, clockLabel(s.start, day.date)), picture(ctx, top.name, top.kind), h('span', { class: 'name' }, safeText(top.name), many > 1 ? h('small', null, `等 ${many} 个`) : null), dur(s.seconds)));
  };
  return rows.length ? h('section', { class: 'line', 'aria-labelledby': 'line-h' }, h('h2', { id: 'line-h' }, '时间轴'), h('ol', null, shown.map(row)),
    rest ? h('button', { class: 'link rest', 'data-act': 'more', 'data-fk': 'more' }, `更早 ${rest} 段`, icon('down')) : null) : null;
}

/** When the app was used: each time of a day or a week, each day of anything longer. Null while its days are still read. */
export function uses(l: Look): HTMLElement | null {
  const { ctx, span: { by }, days, pick } = l, { today, state } = ctx, word = (d: string) => (d === today ? '今天' : d === addDays(today, -1) ? '昨天' : dayName(d, today));
  let rows: { date: string; seconds: number; from: string; key: string }[];
  if (by === 'month' || by === 'year') rows = days.map((d) => ({ date: d.date, seconds: secondsOf(d.uses, pick), from: '', key: d.date })).filter((r) => r.seconds);
  else {
    const whole = days.map((d) => ctx.day(d.date));
    if (whole.some((d) => !d)) return null;
    rows = whole.flatMap((d) => stretches(counted(l, d!)).map((s) => ({ date: d!.date, seconds: s.seconds, from: dayRange(d!, s.start, s.end), key: String(s.start.t) })));
  }
  rows.reverse();
  const shown = fold(rows, state.more), most = Math.max(1, ...rows.map((r) => r.seconds)), rest = rows.length - shown.length, unit = rows[0]?.from === '' ? '天' : '次';
  return css(h('section', { class: `rank uses${by === 'week' ? '' : ' one'}`, 'aria-labelledby': 'uses-h' }, h('header', null, h('h2', { id: 'uses-h' }, `${rows.length} ${unit}`), hourChip(l)),
    h('ol', null, shown.map((r) => h('li', null, h(by === 'day' ? 'div' : 'button', { class: 'row', ...(by === 'day' ? {} : { 'data-open': `day:${r.date}`, 'data-fk': `use:${r.key}` }) },
      by === 'day' ? null : h('span', { class: 'name' }, word(r.date)), r.from ? h('span', { class: 'name' }, r.from) : null, length(r.seconds, most))))),
    rest ? h('button', { class: 'link rest', 'data-act': 'more', 'data-fk': 'more' }, `更早 ${rest} ${unit}`, icon('down')) : null), { '--hue': l.hue });
}
