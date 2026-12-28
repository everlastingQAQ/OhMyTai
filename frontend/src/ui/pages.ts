// 概览 and the page of one app: how long, the chart, and under it the lists.
// Both look at a day, a week, a month, a year or a range.

import { before, categoryOf, listsTimes, picker, shifted, totalOf, turned, type By } from '../data/stats.ts';
import { both, words } from '../i18n/words.ts';
import { h, type Child } from './dom.ts';
import { chart } from './chart.ts';
import { big, dayName, fmtDur, safeText, spanName } from './format.ts';
import { curves } from './curves.ts';
import { BY_KEYS } from './keys.ts';
import { hills } from './hills.ts';
import { icon } from './icons.ts';
import { history, ranking, uses } from './lists.ts';
import { look, type Look } from './look.ts';
import { appMenu, categoryMenu, categoryWord, resumeWord } from './menu.ts';
import { scene } from './scene.ts';
import { squares } from './squares.ts';
import type { ViewCtx } from './state.ts';
import { tile } from './tile.ts';

const BY = ['day', 'week', 'month', 'year', 'range'] as const satisfies readonly By[];

const t = words({
  day: both('日', 'Day'), week: both('周', 'Week'), month: both('月', 'Month'), year: both('年', 'Year'), range: both('自选', 'Custom'),
  previous: both((by: By) => ({ day: '前一天', week: '前一周', month: '前一个月', year: '前一年', range: '前一段' })[by], (by: By) => `Previous ${by}`),
  next: both((by: By) => ({ day: '后一天', week: '后一周', month: '后一个月', year: '后一年', range: '后一段' })[by], (by: By) => `Next ${by}`),
  keyed: both((what: string, key: string) => `${what}（${key}）`, (what: string, key: string) => `${what} (${key})`),
  press: both((key: string) => `按 ${key}`, (key: string) => `Press ${key}`),
  span: both('看多长', 'Time span'),
  changeDates: both('改日期', 'Change dates'),
  today: both('回到今天', 'Back to today'),
  /** `then`: the span before; `cut`: only its part up to the same point as ours has come to. */
  compared: both(
    (then: string, more: boolean, much: string, cut: boolean, _ranged: boolean) => `比${then}${cut ? '这时候' : ''}${more ? '多' : '少'} ${much}`,
    (then: string, more: boolean, much: string, cut: boolean, ranged: boolean) => `${much} ${more ? 'more' : 'less'} than ${!cut ? then : ranged ? `${then} at this point` : `this time ${then}`}`),
  noneThen: both(
    (then: string, cut: boolean, _ranged: boolean) => `${then}${cut ? '这时候' : ''}没有记录`,
    (then: string, cut: boolean, ranged: boolean) => `Nothing recorded ${ranged ? (cut ? 'by this point in ' : 'in ') : cut ? 'this time ' : ''}${then}`),
  since: both((day: string) => `记录从${day}开始，没法比`, (day: string) => `Records start ${day}, so there is no comparison`),
  noData: both('还没有连接数据', 'No data connected yet'),
  reading: both('正在读取', 'Loading'),
  failed: both('没读出来', 'Couldn’t load'),
  reload: both('重新读取', 'Reload'),
  unused: both('没用过', 'Not used'),
  nothingYet: both('还没有记录', 'Nothing recorded yet'),
  nothing: both('没有记录', 'No records'),
  comma: both('、', ', '),
  includes: both((what: string) => `包含 ${what}`, (what: string) => `Includes ${what}`),
  apart: both((what: string) => `部分不记录：${what}`, (what: string) => `Not recorded: ${what}`),
  back: both('返回', 'Back'),
});
/** The key that does the same as each, told when the mouse rests on it. */
const keyOf = (by: By) => String(BY_KEYS.indexOf(by) + 1);

function dateRow({ ctx, span }: Look): HTMLElement {
  const { today, firstDate, state: { by, range, date } } = ctx, { name, more } = spanName(span, today);
  const none = (n: 1 | -1) => (by !== 'range' ? turned(by, date ?? today, n, firstDate, today) : range && shifted(...range, n, firstDate, today)) === null;
  // Nothing comes after the span with today in it: that arrow only keeps its place.
  const turn = (n: 1 | -1) => h('button', { class: `ico${n > 0 && span.now ? ' gone' : ''}`, 'data-turn': n, 'data-fk': n < 0 ? 'prev' : 'next', 'aria-label': (n < 0 ? t.previous : t.next)(by),
    title: t.keyed((n < 0 ? t.previous : t.next)(by), n < 0 ? '←' : '→'), 'aria-keyshortcuts': n < 0 ? 'ArrowLeft' : 'ArrowRight',
    disabled: !ctx.connected || none(n) }, icon(n < 0 ? 'left' : 'right'));
  // Only the date is shown; 这周 and the like are still said. Of a range, `more` is its length.
  // Of a single day picked as a range it is the same: the span tells, not what was pressed.
  const word = span.by !== 'range' && more ? name : '', said = [word ? h('span', { class: 'sr' }, word) : null, h('b', null, word ? more : name), span.by === 'range' ? h('span', null, more) : null];
  const which = `which of-${by}${span.now ? ' current' : ''}`;
  return h('div', { class: 'date' },
    h('div', { class: 'seg', role: 'group', 'aria-label': t.span }, BY.map((id) => h('button', { 'data-by': id, 'data-fk': `by:${id}`, 'aria-pressed': String(by === id), title: t.press(keyOf(id)), 'aria-keyshortcuts': keyOf(id) }, t[id]))),
    // The days of a range are changed where they are told.
    h('div', { class: 'turns' }, turn(-1), by === 'range' ? h('button', { class: which, 'data-act': 'pick', 'data-fk': 'pick', title: t.changeDates, disabled: !ctx.connected }, said, icon('down')) : h('span', { class: which }, said), turn(1)),
    span.now ? null : h('button', { class: 'link', 'data-act': 'now', 'data-fk': 'now' }, t.today));
}

/** Less than this apart is as good as the same. */
const SAME = 300;

/** How the total stands to that of the span before, or for a range why nothing is compared. */
function compared({ ctx, days, prev, unrecorded, pick, span }: Look): HTMLElement | null {
  const was = prev ? totalOf(prev, pick) : 0, diff = totalOf(days, pick) - was, { cut } = before(span);
  if (was && Math.abs(diff) >= SAME) return h('span', { class: 'delta' }, t.compared(spanName(span, ctx.today).then, diff > 0, fmtDur(Math.abs(diff)), cut, span.by === 'range'));
  if (ctx.state.by !== 'range') return null;
  if (unrecorded && ctx.firstDate !== null) return h('span', { class: 'delta' }, t.since(dayName(ctx.firstDate, ctx.today)));
  return prev && !totalOf(prev) ? h('span', { class: 'delta' }, t.noneThen(spanName(span, ctx.today).then, cut, span.by === 'range')) : null;
}

function headline(l: Look): HTMLElement {
  const { status, days, pick, span } = l, word = (text: string, ...more: Child[]) => h('h1', { class: 'msg', id: 'total' }, h('strong', { class: 'word' }, text), more);
  if (status === 'none') return word(t.noData);
  if (status === 'wait') return h('h1', { class: 'wait', id: 'total', 'aria-busy': 'true' }, h('strong', { role: 'img', 'aria-label': t.reading }));
  if (status === 'failed') return word(t.failed, h('button', { class: 'btn', 'data-act': 'retry', 'data-fk': 'retry' }, icon('retry'), t.reload));
  const total = totalOf(days, pick);
  // Where nothing was recorded, a fall would be told of what is only missing.
  if (!total) return word(l.app ? t.unused : span.now ? t.nothingYet : t.nothing);
  const number = big(total);
  // What motion.ts counts from and to.
  number.dataset.s = String(total);
  return h('h1', { id: 'total' }, number, compared(l));
}

/** Two lists side by side; an empty half leaves the other where it is. */
const below = (left: Child, right: Child) => h('div', { class: 'below' }, h('div', { class: 'column' }, left), h('div', { class: 'column' }, right));
/** Zoomed into, a day's chart no longer has its hours where the sky has them. */
const start = (l: Look) => (l.span.by === 'day' && !l.ctx.state.within?.zoomed ? l.start : null);
/** At which hours: day by day while the days are few, else on average. */
const habit = (l: Look) => (listsTimes(l.span) ? hills(l) : curves(l));

function overview(l: Look): Child[] {
  const some = totalOf(l.days) > 0, day = l.span.by === 'day';
  return [scene(start(l), dateRow(l), headline(l), chart(l)),
    // A window keeps the way out of it, whatever is left in the day.
    below(some || l.ctx.state.within ? ranking(l) : null, day ? history(l) : l.status === 'ready' ? [squares(l), some ? habit(l) : null] : null)];
}

function appPage(l: Look): Child[] {
  const { ctx: { book, kinds }, app } = l, name = app!.name, rule = app!.kind === 'app' ? book?.rule(name) : null;
  // One known from history only is in the list of names, once that was read.
  if (app!.kind === 'app') book?.shows?.(name);
  const also = app!.kind === 'app' ? book?.entry?.(name) ?? null : null;
  const cat = (app!.kind === 'app' ? book?.category(name) : null) ?? also?.category ?? categoryOf(l.days.flatMap((d) => d.uses), picker(null, app!.key));
  const some = totalOf(l.days, l.pick) > 0, still = { disabled: book?.busy }, menus = !!rule || !!also?.key;
  // Of a merged app: what of it is not recorded, and what recording that again is called.
  const gaps = app!.kind === 'app' && rule ? book?.gaps?.(name) ?? null : null, of = also?.id;
  const offers = { rename: !!rule, merge: !!also, split: !!also?.parts.length, exclude: !!rule && !rule.off, restore: !rule?.off && !!gaps?.off.length && (gaps.resume ?? false) };
  const others = also?.parts.map((p) => safeText(p.name)).join(t.comma);
  const included = others ? h('small', { class: 'includes', title: t.includes(others) }, t.includes(others)) : null;
  const apart = gaps?.off.map((n) => safeText(n)).join(t.comma);
  const partly = apart ? h('small', { class: 'includes partly', title: t.apart(apart) }, t.apart(apart)) : null;
  return [scene(start(l), h('div', { class: 'self' }, h('button', { class: 'ico', 'data-act': 'back', 'data-fk': 'back', 'aria-label': t.back }, icon('back')),
    tile(name, app!.kind, (app!.kind === 'app' ? book?.icon(name) : l.ctx.sites?.icon(name)) ?? null), h('strong', { title: safeText(name) }, safeText(name)), included, partly,
    cat === undefined ? null : menus ? categoryMenu(name, cat, kinds, { ...still, 'data-key': of ?? null }) : categoryWord(kinds.of(cat)),
    rule?.off ? h('button', { class: 'btn', 'data-act': 'restore', 'data-name': name, 'data-key': of ?? null, 'data-fk': 'restore', ...still }, icon(gaps?.resume === '记录' ? 'plus' : 'undo'), resumeWord(gaps?.resume)) : null, menus ? appMenu(name, offers, still, of) : null),
  dateRow(l), headline(l), chart(l)),
  below(some || l.ctx.state.within ? uses(l) : null, l.status === 'ready' ? [squares(l), some && l.span.by !== 'day' ? habit(l) : null] : null)];
}

export function dayPage(ctx: ViewCtx): Node[] {
  const l = look(ctx);
  return (l.app ? appPage(l) : overview(l)) as Node[];
}
