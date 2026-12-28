// The lists under the chart: what the time went to, how a day went by, and
// when one app was used.

import { gathered } from '../data/brief.ts';
import type { Interval } from '../data/contract.ts';
import { dayRange, type DayModel } from '../data/model.ts';
import { listsTimes, rowsOf, secondsOf, sharesOf, type Row } from '../data/stats.ts';
import { stretches, type Stretch } from '../data/stretch.ts';
import { daySum, useOf, type Use } from '../data/sums.ts';
import { addDays, clockLabel } from '../data/time.ts';
import { cut } from '../data/within.ts';
import { plural } from '../i18n/plural.ts';
import { both, words } from '../i18n/words.ts';
import { css, h, type Child } from './dom.ts';
import { apportion, clock, dayName, dur, fmtDur, percents, safeText } from './format.ts';
import { icon } from './icons.ts';
import { editing } from './line-edit.ts';
import type { Look } from './look.ts';
import { key } from './menu.ts';
import { GATHERED, type ViewCtx } from './state.ts';
import { hueOf, tile } from './tile.ts';

const t = words({
  oneHour: both((hour: number) => `${hour} 点`, (hour: number) => `${clock(hour * 3600)}–${clock((hour + 1) * 3600)}`),
  onlyHour: both((hour: number) => `只看 ${hour} 点，点一下看一整天`, (hour: number) => `Showing ${clock(hour * 3600)}–${clock((hour + 1) * 3600)} only. Show the whole day`),
  between: both((a: string, b: string) => `${a}到${b}`, (a: string, b: string) => `${a}–${b}`),
  whole: both('看全天', 'Whole day'),
  unused: both('没用过', 'Not used'),
  nothing: both('没有记录', 'No records'),
  categories: both('分类', 'Categories'),
  all: both('全部', 'All'),
  sitesIn: both((name: string) => `${name} 里的网站`, (name: string) => `Sites in ${name}`),
  less: both('收起', 'Show less'),
  moreSites: both((n: number) => `另外 ${n} 个网站`, (n: number) => plural(n, 'more site', 'more sites')),
  open: both((name: string) => `打开 ${name} 的页面`, (name: string) => `Open the page of ${name}`),
  other: both('其他', 'Other'),
  used: both('用了什么', 'What you used'),
  more: both((n: number) => `另外 ${n} 个`, (n: number) => `${n.toLocaleString('en-US')} more`),
  brief: both((n: number) => `不到 1 分钟的 ${n.toLocaleString('en-US')} 个应用`, (n: number) => `${plural(n, 'app', 'apps')} under a minute`),
  among: both((n: number) => `等 ${n} 个`, (n: number) => `+${n - 1} more`),
  timeline: both('时间轴', 'Timeline'),
  earlier: both((n: number) => `更早 ${n} 段`, (n: number) => `${n.toLocaleString('en-US')} earlier`),
  today: both('今天', 'Today'),
  yesterday: both('昨天', 'Yesterday'),
  days: both((n: number) => `${n} 天`, (n: number) => plural(n, 'day', 'days')),
  times: both((n: number) => `${n} 次`, (n: number) => plural(n, 'session', 'sessions')),
  earlierDays: both((n: number) => `更早 ${n} 天`, (n: number) => plural(n, 'earlier day', 'earlier days')),
  earlierTimes: both((n: number) => `更早 ${n} 次`, (n: number) => plural(n, 'earlier session', 'earlier sessions')),
});

/** Rows before a list folds, unless hardly more would be left; and how many more each time it is asked. */
const ROWS = 8, MORE = 40;
const fold = <T>(rows: T[], more: number, by = ROWS): T[] => (rows.length < by + 2 ? rows : rows.slice(0, by + more * MORE));
const picture = (ctx: ViewCtx, name: string, kind: 'app' | 'site') => tile(name, kind, (kind === 'app' ? ctx.book?.icon(name) : ctx.sites?.icon(name)) ?? null);
const share = (el: HTMLElement, part: number) => css(el, { '--share': part.toFixed(4) });
const length = (sec: number, most: number) => share(h('span', { class: 'len' }, h('i', { 'aria-hidden': 'true' }), dur(sec)), sec / most);

/** The part of a day that is counted by itself, and the way back to the whole of it. */
function chip(l: Look): HTMLElement | null {
  const w = l.ctx.state.within;
  if (!w) return null;
  if (!w.zoomed) {
    const hour = w.from / 3600;
    return h('button', { class: 'btn only', 'data-hour': hour, 'data-fk': 'hour', 'aria-label': t.onlyHour(hour) }, t.oneHour(hour), icon('close'));
  }
  const day = l.ctx.day(l.span.from);
  if (!day) return null;
  const sec = counted(l, day).reduce((n, x) => n + x.end.t - x.start.t, 0);
  // Nothing of what is looked for is not the same as nothing at all.
  const none = l.app || (l.pick && cut(day, day.snapshot.timeline, w).length) ? t.unused : t.nothing;
  const said = `${t.between(clock(w.from), clock(w.to))} · ${sec ? fmtDur(sec) : none}`;
  return h('button', { class: 'btn only', 'data-act': 'whole', 'data-fk': 'whole' }, said, h('b', null, t.whole));
}

/** Categories as plain words, each with its colour and its share; one narrows the whole page. */
function tabs(l: Look, uses: readonly Use[]): HTMLElement | null {
  const { state: { cat }, kinds } = l.ctx, cats = sharesOf(uses, kinds), parts = percents(cats.map((c) => c.seconds));
  // The one picked stays, with nothing of it in what is shown.
  if (cat !== null && !cats.some((c) => c.id === cat)) { cats.push({ id: cat, seconds: 0 }); parts.push(0); }
  if (cats.length < 2 && cat === null) return null;
  const tab = (id: string | null, name: string, ...more: Child[]) => h('button', { 'data-cat': id ?? '', 'data-fk': `cat:${id ?? ''}`, 'aria-pressed': String(cat === id) }, id === null ? null : key(kinds.of(id)), name, more);
  return h('div', { class: 'tabs', role: 'group', 'aria-label': t.categories }, tab(null, t.all),
    cats.map((c, i) => tab(c.id, kinds.of(c.id).name, h('i', null, `${parts[i] || (c.seconds ? '<1' : 0)}%`))));
}

/** Sites of a browser before the rest of them is folded away. */
const SITES = 5;

/**
 * The sites of a browser that is open, the longest first, and last the time
 * without one, which also leads to the browser's own page.
 */
function sites(ctx: ViewCtx, browser: Row, every: boolean, most: number): HTMLElement {
  const told = apportion([...browser.sites.map((s) => s.seconds), browser.rest]);
  const shown = every ? browser.sites : fold(browser.sites, 0, SITES), name = safeText(browser.name);
  const figure = (i: number, seconds: number) => (seconds ? share(h('span', { class: 'len' }, h('i', { 'aria-hidden': 'true' }), dur(told[i]!)), seconds / most) : h('span', { class: 'len' }, '—'));
  const line = (props: Record<string, string>, picture: HTMLElement, said: string, len: HTMLElement) =>
    h('li', null, h('button', { class: 'row', ...props }, picture, h('span', { class: 'name', title: said }, said), len));
  const folds = browser.sites.length > fold(browser.sites, 0, SITES).length;
  return h('ul', { class: 'sites', 'aria-label': t.sitesIn(name) },
    shown.map((s, i) => line({ 'data-app': s.key, 'data-fk': `site:${browser.key}:${s.key}` }, picture(ctx, s.name, 'site'), safeText(s.name), figure(i, s.seconds))),
    folds ? h('li', null, h('button', { class: 'link rest', 'data-every': browser.key, 'data-fk': `every:${browser.key}`, 'aria-expanded': String(every) }, every ? t.less : t.moreSites(browser.sites.length - shown.length), icon('down'))) : null,
    line({ 'data-app': browser.key, 'data-fk': `other:${browser.key}`, title: t.open(name) }, h('span', { class: 'tile site blank', 'aria-hidden': 'true' }), t.other, figure(browser.sites.length, browser.rest)));
}

/** What it was spent on. */
export function ranking(l: Look): HTMLElement {
  const { ctx } = l, { within, all } = ctx.state, day = within ? ctx.day(l.span.from) : null;
  // Within a window, only what lies in it counts.
  const uses = day ? daySum({ ...day, snapshot: { ...day.snapshot, timeline: cut(day, day.snapshot.timeline, within!) } }).uses : l.days.flatMap((d) => d.uses);
  const rows = rowsOf(uses, l.pick), most = rows[0]?.seconds ?? 1, { listed, brief } = gathered(rows);
  // The row of the brief ones, null here, is the last one of the list, folded away and opened like any of them.
  const items: (Row | null)[] = brief.length ? [...listed, null] : listed;
  const folded = fold(items, 0), shown = all ? items : folded, hidden = items.slice(shown.length);
  const paint = (el: HTMLElement, category: string) => css(el, { '--hue': hueOf(ctx.kinds.of(category).colour) });
  // A browser with sites opens them where it stands; anything else leads to its page.
  const row = (r: Row) => {
    const split = r.sites.length > 0, every = split ? ctx.opened.get(r.key) : undefined, open = every !== undefined;
    return paint(h('li', null, h('button', { class: 'row', ...(split ? { 'data-sites': r.key, 'aria-expanded': String(open) } : { 'data-app': r.key }), 'data-fk': `app:${r.key}` },
      picture(ctx, r.name, r.kind), h('span', { class: 'name', title: safeText(r.name) }, safeText(r.name)),
      length(r.seconds, most), split ? h('span', { class: 'fold' }, icon('down')) : null),
    open ? sites(ctx, r, every, most) : null), r.category);
  };
  // What a closed fold keeps out of sight, by the keys its rows have for the focus: see `renew` in app.ts.
  const holds = (xs: readonly (Row | null)[]): string => JSON.stringify(xs.flatMap((r) => (r ? [`app:${r.key}`] : [GATHERED, ...brief.map((b) => `app:${b.key}`)])));
  // A sum of several has no bar to set beside those of one.
  const briefs = () => {
    const open = ctx.opened.has(GATHERED), said = t.brief(brief.length);
    return h('li', null, h('button', { class: 'row', 'data-act': 'brief', 'data-fk': GATHERED, 'data-holds': holds(brief), 'aria-expanded': String(open) },
      h('span', { class: 'tile blank', 'aria-hidden': 'true' }, icon('dots')), h('span', { class: 'name', title: said }, said),
      h('span', { class: 'len' }, dur(brief.reduce((n, r) => n + r.seconds, 0))), h('span', { class: 'fold' }, icon('down'))),
    open ? h('ul', { class: 'brief', 'aria-label': said }, brief.map(row)) : null);
  };
  const rest = hidden.reduce((n, r) => n + (r ? 1 : brief.length), 0);
  return h('section', { class: `rank${brief.length || rows.some((r) => r.sites.length) ? ' split' : ''}`, 'aria-label': t.used }, h('header', null, chip(l), tabs(l, uses)),
    h('ol', null, shown.map((r) => (r ? row(r) : briefs()))),
    items.length > folded.length ? h('button', { class: 'link rest', 'data-act': 'all', 'data-fk': 'all', 'data-holds': holds(hidden), 'aria-expanded': String(all) }, all ? t.less : t.more(rest), icon('down')) : null);
}

/** The counted time of a day that is looked at: of the picked kind, and within the window. */
function counted(l: Look, day: DayModel): Interval[] {
  const { pick, ctx: { state: { within } } } = l, own = day.snapshot.timeline.filter((x) => !pick || pick(useOf(x)));
  return within ? cut(day, own, within) : own;
}

/** Less than this of something else is not worth a word. */
const NOTICED = 60;

/** The day as it went by, the latest first. */
export function history(l: Look): HTMLElement | null {
  const { ctx } = l, day = ctx.day(l.span.from);
  if (!day) return null;
  const own = counted(l, day), rows = stretches(own).reverse(), shown = fold(rows, ctx.state.more, ROWS + 1), rest = rows.length - shown.length;
  const change = editing(ctx.edits ?? null, day, own), foot = change.foot();
  const row = (s: Stretch) => {
    const top = s.parts[0]!, many = s.parts.filter((p) => p.seconds >= NOTICED).length, others = s.parts.length > 5 ? [t.more(s.parts.length - 4)] : [];
    return change.row(h('li', null, h('button', { class: 'it', 'data-app': top.key, 'data-fk': `it:${s.start.t}`, 'data-tip': [`${dayRange(day, s.start, s.end)}\t${fmtDur(s.seconds)}`, ...s.parts.slice(0, others.length ? 4 : 5).map((p) => `${safeText(p.name, 24)}\t${fmtDur(p.seconds)}`), ...others].join('\n') },
      h('time', null, clockLabel(s.start, day.date)), picture(ctx, top.name, top.kind), h('span', { class: 'name' }, safeText(top.name), many > 1 ? h('small', null, t.among(many)) : null), dur(s.seconds))), s);
  };
  // A day whose time was all taken out still has the line that leads back.
  return rows.length || foot ? h('section', { class: 'line', 'aria-labelledby': 'line-h' }, h('h2', { id: 'line-h' }, t.timeline), h('ol', null, shown.map(row)),
    rest ? h('button', { class: 'link rest', 'data-act': 'more', 'data-fk': 'more' }, t.earlier(rest), icon('down')) : null, foot) : null;
}

/** When the app was used: each time of a day or a week, each day of anything longer. Null while its days are still read. */
export function uses(l: Look): HTMLElement | null {
  const { ctx, span, days, pick } = l, { by } = span, { today, state } = ctx, word = (d: string) => (d === today ? t.today : d === addDays(today, -1) ? t.yesterday : dayName(d, today));
  let rows: { date: string; seconds: number; from: string; key: string }[];
  if (!listsTimes(span)) rows = days.map((d) => ({ date: d.date, seconds: secondsOf(d.uses, pick), from: '', key: d.date })).filter((r) => r.seconds);
  else {
    const whole = days.map((d) => ctx.day(d.date));
    if (whole.some((d) => !d)) return null;
    rows = whole.flatMap((d) => stretches(counted(l, d!)).map((s) => ({ date: d!.date, seconds: s.seconds, from: dayRange(d!, s.start, s.end), key: String(s.start.t) })));
  }
  rows.reverse();
  const shown = fold(rows, state.more), most = Math.max(1, ...rows.map((r) => r.seconds)), rest = rows.length - shown.length, daily = rows[0]?.from === '';
  // A week, and a range as short as one, tells the day beside the time.
  const two = by === 'week' || (by === 'range' && listsTimes(span));
  return css(h('section', { class: `rank uses${two ? '' : ' one'}`, 'aria-labelledby': 'uses-h' }, h('header', null, h('h2', { id: 'uses-h' }, (daily ? t.days : t.times)(rows.length)), chip(l)),
    h('ol', null, shown.map((r) => h('li', null, h(by === 'day' ? 'div' : 'button', { class: 'row', ...(by === 'day' ? {} : { 'data-open': `day:${r.date}`, 'data-fk': `use:${r.key}` }) },
      by === 'day' ? null : h('span', { class: 'name' }, word(r.date)), r.from ? h('span', { class: 'name' }, r.from) : null, length(r.seconds, most))))),
    rest ? h('button', { class: 'link rest', 'data-act': 'more', 'data-fk': 'more' }, (daily ? t.earlierDays : t.earlierTimes)(rest), icon('down')) : null), { '--hue': l.hue });
}
