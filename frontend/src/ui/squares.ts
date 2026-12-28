// 每天: every day of half a year as a square and a week as a column, as on
// GitHub. Each leads to its day; those of the span looked at stand out.

import { dates, dayOfWeek, monday, secondsOf } from '../data/stats.ts';
import { dayNumber } from '../data/time.ts';
import { weekdayHeads } from '../i18n/date.ts';
import { both, words } from '../i18n/words.ts';
import { css, h } from './dom.ts';
import { datedDay, fmtDur, monthName } from './format.ts';
import { icon } from './icons.ts';
import { halfYear, WEEKS, type Look } from './look.ts';

const t = words({
  failed: both('没读出来', 'Couldn’t load'),
  reading: both('正在读取', 'Loading'),
  unused: both('没用过', 'Not used'),
  daily: both('每天', 'Daily time'),
  someFailed: both('有几天没读出来', 'Some days didn’t load'),
  each: both('每天用了多久', 'Time each day'),
});

/** With only a few weeks of history a square is no larger than with this many. */
const NARROWEST = 18;

/** Seconds per shade: a busy day is dark while a usual one is not. */
function shades(values: number[]): (v: number) => number {
  const used = values.filter(Boolean).sort((a, b) => a - b), step = (used[Math.floor(used.length * 0.86)] ?? 60) / 4;
  return (v) => (v ? Math.min(5, Math.ceil(v / step)) : 0);
}

export function squares(l: Look): HTMLElement {
  const { ctx, span, pick } = l, { today, firstDate } = ctx, half = halfYear(span, today);
  // Nothing is drawn of the weeks before the first recorded day, nor of days still to come.
  const from = firstDate !== null && firstDate > half.from ? firstDate : half.from, all = dates(from, half.to < today ? half.to : today);
  const column = (d: string) => Math.floor((dayNumber(d) - dayNumber(monday(from))) / 7), columns = column(all.at(-1) ?? from) + 1;
  const value = (d: string) => { const s = ctx.sum(d); return s && secondsOf(s.uses, pick); }, shade = shades(all.map((d) => value(d) ?? 0)), stop = all.includes(span.end) ? span.end : all.at(-1);
  const square = (d: string, i: number) => {
    const v = value(d), name = datedDay(d, today), says = v === undefined ? ctx.sumsFailed ? t.failed : t.reading : v ? fmtDur(v) : t.unused;
    const el = h('button', {
      class: `sq${d >= span.from && d <= span.to ? ' on' : ''}`, 'data-l': shade(v ?? 0), 'data-tip': `${name}\t${says}`,
      'data-open': `day:${d}`, 'data-fk': `sq:${d}`, tabindex: d === stop ? 0 : -1, 'aria-label': `${name} ${says}`,
    });
    return i ? el : css(el, { 'grid-row': dayOfWeek(d) + 1 });
  };
  // A month's name stands over the week it begins in; where none begins, over the first week.
  const begins = all.filter((d) => d.endsWith('-01'));
  const names = (begins.length ? begins : all.slice(0, 1)).map((d) => css(h('span', null, monthName(d)), { '--at': column(d) }));
  return css(h('section', { class: 'past', 'aria-labelledby': 'past-h' }, h('h2', { id: 'past-h' }, t.daily,
    ctx.sumsFailed && l.status !== 'failed' ? h('button', { class: 'link', 'data-act': 'retry', 'data-fk': 'retry' }, icon('retry'), t.someFailed) : null),
  h('div', { class: 'wall' }, h('div', { class: 'months', 'aria-hidden': 'true' }, names), h('div', { class: 'names', 'aria-hidden': 'true' }, [0, 2, 4, 6].map((i) => h('span', null, weekdayHeads()[i]))),
    h('div', { class: 'cells', role: 'group', 'aria-label': t.each }, all.map(square)))), { '--cols': Math.min(WEEKS, Math.max(NARROWEST, columns)), '--hue': l.hue });
}
