// The one chart of every page: a day by its hours, a week or a month by its
// days, a year by its months. A bar leads to what it stands for.

import { dates, rowsOf, secondsOf, spanOf } from '../data/stats.ts';
import type { Use } from '../data/sums.ts';
import { monthDay, pad } from '../data/time.ts';
import { css, h, pct, type Child, type Props } from './dom.ts';
import { dayName, dur, fmtDur, safeText, weekdayName } from './format.ts';
import type { Look } from './look.ts';
import { orb } from './scene.ts';
import { tile } from './tile.ts';

interface Column {
  uses: Use[];
  name: string; tick: Child;
  /** It holds the present, or is still to come. */
  here: boolean; late: boolean;
  act: Props;
}

function columns({ ctx: { state, today }, span: { by, from, to }, days, now, start }: Look): Column[] {
  if (by === 'day') {
    const at = now ? Math.floor(now.wall / 3600) : 24, uses = days[0]?.uses ?? [];
    return Array.from({ length: 24 - start }, (_, i) => i + start).map((x) => ({
      uses: uses.filter((u) => u.hour === x), name: `${x} 点到 ${x + 1} 点`, tick: [x, h('i', null, ' 点')], here: x === at, late: x > at,
      act: { 'data-hour': x, 'data-fk': `bar:${x}`, 'aria-pressed': String(state.hour === x) },
    }));
  }
  if (by === 'year') {
    return Array.from({ length: 12 }, (_, i) => spanOf('month', `${from.slice(0, 5)}${pad(i + 1)}-01`, today)).map((s, i) => ({
      uses: days.filter((d) => d.date >= s.from && d.date <= s.to).flatMap((d) => d.uses), name: `${from.slice(0, 4)}年${i + 1}月`, tick: `${i + 1}月`, here: s.now, late: s.from > today,
      act: { 'data-open': `month:${s.end}`, 'data-fk': `bar:${s.from}` },
    }));
  }
  const known = new Map(days.map((d) => [d.date, d.uses]));
  return dates(from, to).map((d) => ({
    uses: known.get(d) ?? [], name: `${dayName(d, today)} ${weekdayName(d)}`, tick: by === 'week' ? weekdayName(d) : monthDay(d).day, here: d === today, late: d > today,
    act: { 'data-open': `day:${d}`, 'data-fk': `bar:${d}` },
  }));
}

/** Minutes from one line across the chart to the next. */
const STEPS = [5, 10, 15, 30, 60, 120, 180, 240, 300, 480, 600, 1200, 3000, 6000, 12000, 24000];

export function chart(l: Look): HTMLElement {
  const { ctx, span: { by }, pick, now, status } = l, { state } = ctx, day = by === 'day', own = l.app !== null, part = pick !== null && !own;
  // A picked category is told by what stands out in the bars, and a month has no room for icons.
  const iconed = !own && !part && by !== 'month';
  const all = columns(l).map((c) => { const hit = secondsOf(c.uses, pick); return { ...c, hit, size: own ? hit : secondsOf(c.uses) }; }), at = all.findIndex((c) => c.here);
  // Little use stays little. A choice does not change the scale; over the bar of the present there is room for the sun.
  const full = Math.max((day ? own ? 10 : 60 : own ? 30 : 240) * 60, ...all.map((c) => c.size * (c.here && !day ? 1.15 : 1))), share = (sec: number) => pct(sec / full);
  const step = day && !own ? 30 : STEPS.find((x) => full / 60 / x < 3.2)!, lines = Array.from({ length: Math.floor(full / 60 / step) }, (_, i) => (i + 1) * step);
  /** Too low to hold its icon, which then stands over it. */
  const low = (c: typeof all[number]) => c.size / full < 0.3;
  const bar = (c: typeof all[number]) => {
    const rows = own ? [] : rowsOf(c.uses), top = rows[0], tip = [`${c.name}\t${c.size ? fmtDur(c.size) : '没用过'}`,
      ...(part ? [`${ctx.kinds.of(state.cat!).name}\t${c.hit ? fmtDur(c.hit) : '没用过'}`] : rows.slice(0, 3).map((r) => `${safeText(r.name, 24)}\t${fmtDur(r.seconds)}`))];
    return h('button', { class: `bar${low(c) ? ' short' : ''}${part ? ' part' : ''}${day && state.hour !== null && c.act['data-hour'] !== state.hour ? ' dulled' : ''}`, 'data-tip': tip.join('\n'), 'aria-label': tip.join('，').replaceAll('\t', ' '), ...c.act },
      css(h('span', { class: 'fill' }, part ? css(h('i'), { height: pct(c.hit / c.size) }) : null, top && iconed ? tile(top.name, top.kind, ctx.book?.icon(top.name) ?? null) : null), { height: share(c.size) }));
  };
  // How long, in words, where a column is wide enough: of a day to the minute, of a month to the hour.
  const under = (c: typeof all[number]) => (day || by === 'month' || c.late || status !== 'ready' ? null
    : h('small', null, c.hit ? dur(by === 'year' && c.hit >= 3600 ? Math.round(c.hit / 3600) * 3600 : c.hit) : '—'));
  // The first bar would cover the words on the lines, so they move into the margin.
  const margin = day && (!l.start || !!all[0]!.size);
  return css(h('div', { class: `hours ${day ? 'by-day' : `days by-${by}`}${own ? ' own' : ''}${margin ? ' margin' : ''}${ctx.animate ? ' grow' : ''}` },
    lines.map((x) => css(h('div', { class: 'rule', 'aria-hidden': 'true' }, h('span', null, day || x < 60 ? x : x / 60, h('i', null, day || x < 60 ? ' 分' : ' 小时'))), { bottom: `calc(var(--tick) + var(--plot) * ${(x * 60) / full})` })),
    now && at >= 0 ? orb(now, `calc(var(--gutter) + (100% - var(--gutter)) * ${(at + 0.5) / all.length})`, all[at]!.size / full, iconed && !!all[at]!.size && low(all[at]!)) : null,
    h('ol', { class: 'bars', 'aria-label': `每${{ day: '小时', week: '天', month: '天', year: '个月' }[by]}用了多久` }, all.map((c) => h('li', null, c.size ? bar(c) : null,
      h('span', { class: `tick${c.late ? ' later' : ''}${c.here ? ' this' : ''}`, 'aria-hidden': 'true' }, c.tick, under(c)))))), { '--n': all.length, '--hue': l.hue });
}
