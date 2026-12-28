// The one chart of every page: a day by its hours, a week or a month by its
// days, a year by its months, a range by whichever of days, weeks, months or
// years keeps it readable. A bar leads to what it stands for.

import { buckets, lengthOf, rowsOf, secondsOf, unitOf, type Unit } from '../data/stats.ts';
import type { Use } from '../data/sums.ts';
import { monthDay } from '../data/time.ts';
import { pickedHour } from '../data/within.ts';
import { monthOfYear, yearName } from '../i18n/date.ts';
import { language } from '../i18n/lang.ts';
import { both, words } from '../i18n/words.ts';
import { css, h, pct, type Child, type Props } from './dom.ts';
import { clock, datedDay, dur, fmtDur, fromTo, monthName, safeText, weekdayName } from './format.ts';
import type { Look } from './look.ts';
import { zoomChart } from './pieces.ts';
import { orb } from './scene.ts';
import { tile } from './tile.ts';

const t = words({
  oneHour: both((x: number) => `${x} 点到 ${x + 1} 点`, (x: number) => `${clock(x * 3600)}–${clock((x + 1) * 3600)}`),
  oclock: both(' 点', ''),
  unused: both('没用过', 'Not used'),
  comma: both('，', ', '),
  thisDay: both('这一天', 'This day'),
  minutes: both(' 分', ' min'),
  hours: both(' 小时', ' h'),
  per: both((unit: Unit | 'hour') => `每${{ hour: '小时', day: '天', week: '周', month: '个月', year: '年' }[unit]}用了多久`, (unit: Unit | 'hour') => `Time per ${unit}`),
  days: both((n: number) => `${n}天`, (n: number) => `${n}d`),
});

/** A month of a year, short enough to stand under a column. */
const tickMonth = (date: string): string => (language() === 'en' ? `${monthName(date)} ${date.slice(0, 4)}` : monthOfYear(date));

interface Column {
  uses: Use[];
  name: string; tick: Child;
  /** It holds the present, or is still to come. */
  here: boolean; late: boolean;
  act: Props;
  /** Of a week, month or year the span has only in part: how many days of it. */
  part?: number;
  /** Its words give way in a narrow window. */
  minor?: boolean;
}

function columns({ ctx: { state, today }, span, days, now, start }: Look): Column[] {
  if (span.by === 'day') {
    const at = now ? Math.floor(now.wall / 3600) : 24, uses = days[0]?.uses ?? [];
    return Array.from({ length: 24 - start }, (_, i) => i + start).map((x) => ({
      uses: uses.filter((u) => u.hour === x), name: t.oneHour(x), tick: [x, h('i', null, t.oclock)], here: x === at, late: x > at,
      act: { 'data-hour': x, 'data-fk': `bar:${x}`, 'aria-pressed': String(pickedHour(state.within) === x) },
    }));
  }
  const unit = unitOf(span), ranged = span.by === 'range', known = new Map(days.map((d) => [d.date, d.uses]));
  const short = (d: string) => `${monthDay(d).month}/${monthDay(d).day}`;
  // Over several years, the first column says which it begins in; the later ones show at their January.
  const years = span.from.slice(0, 4) !== span.to.slice(0, 4);
  return buckets(span, today).map(({ from, to, whole }) => {
    const here = from <= today && today <= to, late = from > today, open = (by: Unit | 'range', at: string) => ({ 'data-open': `${by}:${at}`, 'data-fk': `bar:${from}` });
    if (unit === 'day') {
      return {
        uses: known.get(from) ?? [], name: datedDay(from, today), tick: span.by === 'week' ? weekdayName(from) : ranged ? short(from) : monthDay(from).day, here, late,
        act: open('day', from),
      };
    }
    const { month } = monthDay(from), dated = fromTo(from, to, today, today);
    return {
      uses: days.filter((d) => d.date >= from && d.date <= to).flatMap((d) => d.uses),
      name: unit === 'week' || !whole ? dated : unit === 'month' ? monthOfYear(from) : yearName(from),
      tick: unit === 'week' ? short(from) : unit === 'year' ? from.slice(0, 4) : ranged && (month === 1 || (years && from === span.from)) ? yearName(from) : monthName(from), here, late,
      // A part of one leads to just that part, so that both tell the same.
      act: whole ? open(unit, to < today ? to : today) : from === to ? open('day', from) : open('range', `${from}_${to}`),
      ...(whole ? {} : { part: lengthOf({ from, to }) }),
    };
  });
}

/**
 * Under many narrow columns only every few are named: the first, and the last
 * too where it is not whole. In a narrow window every other of those gives way.
 */
function thin(cols: Column[], unit: Unit): Column[] {
  const every = Math.ceil(cols.length / 15), last = cols.length - 1;
  // Months are counted from January, so that each year is named.
  const step = every < 2 ? 1 : unit === 'month' ? [2, 3, 4, 6, 12].find((n) => n >= every) ?? 12 : every;
  const month = (c: Column) => monthDay(String(c.act['data-fk']).slice(4)).month;
  const named = cols.map((c, i) => (step === 1 ? true : unit === 'month' ? (month(c) - 1) % step === 0 : i % step === 0));
  const ends = [0, last].filter((end) => end === 0 || cols[end]!.part);
  if (step > 1) {
    for (const end of ends) {
      // Its neighbours give way.
      for (let i = Math.max(0, end - step + 1); i < Math.min(cols.length, end + step); i++) named[i] = false;
      named[end] = true;
    }
  }
  // Over several years the first column is named by its year. Where its neighbours gave way there is room for its month
  // too: two columns to the next name, three if that is a year and as wide again.
  const head = cols[0]!, from = String(head.act['data-fk']).slice(4), next = named.indexOf(true, 1);
  if (step > 1 && unit === 'month' && head.tick === yearName(from) && month(head) !== 1 && next >= (month(cols[next]!) === 1 ? 3 : 2)) {
    cols = [{ ...head, tick: tickMonth(from) }, ...cols.slice(1)];
  }
  const shown = cols.flatMap((_, i) => (named[i] ? [i] : []));
  // The ends stay; so the one before an end that stays gives way whatever its turn.
  const minor = new Set(shown.filter((i, k) => !ends.includes(i) && (k % 2 === 1 || ends.includes(shown[k + 1]!))));
  return cols.map((c, i) => (named[i] ? { ...c, minor: minor.has(i) } : { ...c, tick: null }));
}

/** Minutes from one line across the chart to the next. */
const STEPS = [5, 10, 15, 30, 60, 120, 180, 240, 300, 480, 600, 1200, 3000, 6000, 12000, 24000, 60000, 120000, 300000, 600000];

export function chart(l: Look): HTMLElement {
  const { ctx, span, days, pick, now, status } = l, { by } = span, { state } = ctx, day = by === 'day', own = l.app !== null, part = pick !== null && !own;
  if (day && status === 'ready' && state.within?.zoomed) return css(zoomChart(l, ctx.day(span.from)!, state.within), { '--hue': l.hue });
  const unit = unitOf(span), cols = columns(l), ranged = by === 'range';
  /** Columns wide enough for words and pictures: a week, a year, a range of few. */
  const wide = ranged ? cols.length <= (unit === 'day' ? 9 : 12) : by !== 'month';
  // A picked category is told by what stands out in the bars, and narrow columns have no room for icons.
  const iconed = !own && !part && wide;
  const all = (ranged && cols.length > 7 ? thin(cols, unit) : cols).map((c) => { const hit = secondsOf(c.uses, pick); return { ...c, hit, size: own ? hit : secondsOf(c.uses) }; }), at = all.findIndex((c) => c.here);
  // Little use stays little. A choice does not change the scale; over the bar of the present there is room for the sun.
  const full = Math.max((day ? own ? 10 : 60 : own ? 30 : 240) * 60, ...all.map((c) => c.size * (c.here && !day ? 1.15 : 1))), share = (sec: number) => pct(sec / full);
  const step = day && !own ? 30 : STEPS.find((x) => full / 60 / x < 3.2)!, lines = Array.from({ length: Math.floor(full / 60 / step) }, (_, i) => (i + 1) * step);
  /** Too low to hold its icon, which then stands over it. */
  const low = (c: typeof all[number]) => c.size / full < 0.3;
  const hour = pickedHour(state.within);
  // A day with something in it can be zoomed into: by dragging over it, and by keys.
  const zoom: Props = day && status === 'ready' && secondsOf(days[0]!.uses, own ? pick : null)
    ? { 'data-date': span.from, 'data-axis': `${l.start * 3600}-86400`, 'data-first': l.start * 3600, 'data-fk': 'chart', tabindex: 0, role: 'group', 'aria-label': t.thisDay, 'aria-keyshortcuts': '+ -' } : {};
  const bar = (c: typeof all[number]) => {
    const rows = own ? [] : rowsOf(c.uses), top = rows[0], tip = [`${c.name}\t${c.size ? fmtDur(c.size) : t.unused}`,
      ...(part ? [`${ctx.kinds.of(state.cat!).name}\t${c.hit ? fmtDur(c.hit) : t.unused}`] : rows.slice(0, 3).map((r) => `${safeText(r.name, 24)}\t${fmtDur(r.seconds)}`))];
    return h('button', { class: `bar${low(c) ? ' short' : ''}${part ? ' part' : ''}${day && hour !== null && c.act['data-hour'] !== hour ? ' dulled' : ''}`, 'data-tip': tip.join('\n'), 'aria-label': tip.join(t.comma).replaceAll('\t', ' '), ...c.act },
      css(h('span', { class: 'fill' }, part ? css(h('i'), { height: pct(c.hit / c.size) }) : null, top && iconed ? tile(top.name, top.kind, (top.kind === 'app' ? ctx.book?.icon(top.name) : ctx.sites?.icon(top.name)) ?? null) : null), { height: share(c.size) }));
  };
  // How long, in words, where a column is wide enough: of a day to the minute, of a month to the hour.
  const under = (c: typeof all[number]) => (day || !wide || c.late || status !== 'ready' ? null
    : h('small', null, c.hit ? dur(unit !== 'day' && c.hit >= 3600 ? Math.round(c.hit / 3600) * 3600 : c.hit) : '—'));
  // The first bar would cover the words on the lines, so they move into the margin.
  const margin = day && (!l.start || !!all[0]!.size);
  const form = day ? 'by-day' : !ranged ? `days by-${by}` : `days by-${!wide ? 'month' : unit === 'day' ? 'week' : 'year'} ranged${all.some((c) => c.part) ? ' cut' : ''}`;
  return css(h('div', { class: `hours ${form}${own ? ' own' : ''}${margin ? ' margin' : ''}`, ...zoom },
    lines.map((x) => css(h('div', { class: 'rule', 'aria-hidden': 'true' }, h('span', null, day || x < 60 ? x : x / 60, h('i', null, day || x < 60 ? t.minutes : t.hours))), { bottom: `calc(var(--tick) + var(--plot) * ${(x * 60) / full})` })),
    now && at >= 0 ? orb(now, `calc(var(--gutter) + (100% - var(--gutter)) * ${(at + 0.5) / all.length})`, all[at]!.size / full, iconed && !!all[at]!.size && low(all[at]!)) : null,
    h('ol', { class: 'bars', 'data-plot': true, 'aria-label': t.per(day ? 'hour' : unit) }, all.map((c) => h('li', null, c.size ? bar(c) : null,
      h('span', { class: `tick${c.late ? ' later' : ''}${c.here ? ' this' : ''}${c.minor ? ' minor' : ''}`, 'aria-hidden': 'true' }, c.tick, under(c), c.part ? h('em', null, t.days(c.part)) : null))))), { '--n': all.length, '--hue': l.hue });
}
