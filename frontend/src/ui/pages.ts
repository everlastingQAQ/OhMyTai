// 概览 and the page of one app: how long, the chart, and under it the lists.
// Both look at a day, a week, a month or a year.

import { totalOf, turned, type By } from '../data/stats.ts';
import { h, type Child } from './dom.ts';
import { chart } from './chart.ts';
import { big, fmtDur, safeText, spanName } from './format.ts';
import { habit, squares } from './habits.ts';
import { icon } from './icons.ts';
import { history, ranking, uses } from './lists.ts';
import { look, type Look } from './look.ts';
import { appMenu, categoryMenu, categoryWord } from './menu.ts';
import { scene } from './scene.ts';
import type { ViewCtx } from './state.ts';
import { tile } from './tile.ts';

const BY: [By, string][] = [['day', '日'], ['week', '周'], ['month', '月'], ['year', '年']];

function dateRow({ ctx, span }: Look): HTMLElement {
  const { today, firstDate } = ctx, { name, more } = spanName(span, today), unit = { day: '一天', week: '一周', month: '一个月', year: '一年' }[span.by];
  const turn = (n: 1 | -1) => h('button', { class: 'ico', 'data-turn': n, 'data-fk': n < 0 ? 'prev' : 'next', 'aria-label': `${n < 0 ? '前' : '后'}${unit}`,
    disabled: !ctx.connected || turned(span.by, ctx.state.date ?? today, n, firstDate, today) === null }, icon(n < 0 ? 'left' : 'right'));
  return h('div', { class: 'date' },
    h('div', { class: 'seg', role: 'group', 'aria-label': '看多长' }, BY.map(([id, say]) => h('button', { 'data-by': id, 'data-fk': `by:${id}`, 'aria-pressed': String(span.by === id) }, say))),
    turn(-1), h('span', { class: `which of-${span.by}` }, h('b', null, name), more ? h('span', null, more) : null), turn(1),
    span.now ? null : h('button', { class: 'link', 'data-act': 'now', 'data-fk': 'now' }, '回到今天'));
}

/** Less than this apart is as good as the same. */
const SAME = 300;

function headline(l: Look): HTMLElement {
  const { ctx, status, days, prev, pick, span } = l, word = (text: string, ...more: Child[]) => h('h1', { class: 'msg', id: 'total' }, h('strong', { class: 'word' }, text), more);
  if (status === 'none') return word('还没有连接数据');
  if (status === 'wait') return h('h1', { class: 'wait', id: 'total', 'aria-busy': 'true' }, h('strong', { role: 'img', 'aria-label': '正在读取' }));
  if (status === 'failed') return word('没读出来', h('button', { class: 'btn', 'data-act': 'retry', 'data-fk': 'retry' }, icon('retry'), '重新读取'));
  const total = totalOf(days, pick);
  if (!total) return word(l.app ? '没用过' : span.now ? '还没有记录' : '没有记录');
  const was = prev ? totalOf(prev, pick) : 0, diff = total - was;
  return h('h1', { id: 'total' }, big(total), was && Math.abs(diff) >= SAME
    ? h('span', { class: 'delta' }, `比${spanName(span, ctx.today).then}${span.now ? '这时候' : ''}${diff > 0 ? '多' : '少'} ${fmtDur(Math.abs(diff))}`) : null);
}

/** Two lists side by side; an empty half leaves the other where it is. */
const below = (left: Child, right: Child) => h('div', { class: 'below' }, h('div', { class: 'column' }, left), h('div', { class: 'column' }, right));
const start = (l: Look) => (l.span.by === 'day' ? l.start : null);

function overview(l: Look): Child[] {
  const some = totalOf(l.days) > 0, day = l.span.by === 'day';
  return [scene(start(l), dateRow(l), headline(l), chart(l)),
    below(some ? ranking(l) : null, day ? some && history(l) : l.status === 'ready' ? [squares(l), some ? habit(l) : null] : null)];
}

function appPage(l: Look): Child[] {
  const { ctx: { book, kinds }, app } = l, name = app!.name, rule = app!.kind === 'app' ? book?.rule(name) : null;
  const cat = (app!.kind === 'app' ? book?.category(name) : null) ?? l.days.flatMap((d) => d.uses).find((u) => u.target.key === app!.key)?.category;
  const some = totalOf(l.days, l.pick) > 0, still = { disabled: book?.busy };
  return [scene(start(l), h('div', { class: 'self' }, h('button', { class: 'ico', 'data-act': 'back', 'data-fk': 'back', 'aria-label': '返回' }, icon('back')),
    tile(name, app!.kind, app!.kind === 'app' ? book?.icon(name) ?? null : null), h('strong', { title: safeText(name) }, safeText(name)),
    cat === undefined ? null : rule ? categoryMenu(name, cat, kinds, still) : categoryWord(kinds.of(cat)),
    rule?.off ? h('button', { class: 'btn', 'data-act': 'restore', 'data-name': name, 'data-fk': 'restore', ...still }, icon('undo'), '恢复记录') : null, rule ? appMenu(name, rule.off, still) : null),
  dateRow(l), headline(l), chart(l)),
  below(some ? uses(l) : null, l.status === 'ready' ? [squares(l), some && l.span.by !== 'day' ? habit(l) : null] : null)];
}

export function dayPage(ctx: ViewCtx): Node[] {
  const l = look(ctx);
  return (l.app ? appPage(l) : overview(l)) as Node[];
}
