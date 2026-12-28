// The chart of a day zoomed into: what was used, piece by piece along the time
// of the stretch. A piece is one visit (data/stretch.ts), painted only where it
// was used; what lies between pieces stays empty.

import type { Interval } from '../data/contract.ts';
import { dayRange, type DayModel } from '../data/model.ts';
import { useOf } from '../data/sums.ts';
import { visits } from '../data/stretch.ts';
import { axisOf, clockSpans, cut, lengthOfSpans, place, type Span, type Within } from '../data/within.ts';
import { both, words } from '../i18n/words.ts';
import { css, h, pct } from './dom.ts';
import { clock, fmtDur, safeText } from './format.ts';
import type { Look } from './look.ts';
import { orb } from './scene.ts';
import { hueOf, tile } from './tile.ts';

const t = words({
  comma: both('，', ', '),
  between: both((a: string, b: string) => `${a}到${b}`, (a: string, b: string) => `${a}–${b}`),
  used: both((when: string) => `${when}用过什么`, (when: string) => `What was used, ${when}`),
  inOrder: both((when: string) => `${when}，按先后`, (when: string) => `${when}, in order`),
});

/** How high the pieces stand in the plot; the sun hangs over that. */
const HIGH = 0.72;
/** Seconds from one time told under the chart to the next. */
const STEPS = [60, 300, 600, 900, 1800, 3600, 7200, 10800, 21600];

/** The times under the chart: whole steps of the clock, and where each lies. */
function ticks(spans: readonly Span[], whole: number): HTMLElement[] {
  const step = STEPS.find((x) => whole / x <= 8) ?? STEPS[STEPS.length - 1]!, out: HTMLElement[] = [];
  let before = 0, last = -1;
  for (const s of spans) {
    // Where the clock changes, what it reads from then on is what is told.
    const end = s.wall + s.to - s.from - (s === spans[spans.length - 1] ? 0 : 1);
    for (let wall = Math.ceil(s.wall / step) * step; wall <= end; wall += step) {
      const at = (before + wall - s.wall) / whole;
      if (at - last < 0.05) continue;
      last = at;
      out.push(css(h('span', { class: `tick${at < 0.04 ? ' first' : at > 0.96 ? ' last' : ''}`, 'aria-hidden': 'true' }, clock(wall)), { left: pct(at) }));
    }
    before += s.to - s.from;
  }
  return out;
}

/** The time a visit was used in, what follows on at once as one. */
function unbroken(visit: readonly Interval[]): [from: number, to: number][] {
  const out: [number, number][] = [];
  for (const { start, end } of visit) {
    const last = out[out.length - 1];
    if (last && last[1] === start.t) last[1] = end.t; else out.push([start.t, end.t]);
  }
  return out;
}

export function zoomChart(l: Look, day: DayModel, within: Within): HTMLElement {
  const { ctx, pick, now } = l, own = l.app !== null, cat = own ? null : ctx.state.cat;
  const spans = clockSpans(day, within), whole = lengthOfSpans(spans), at = (t: number) => place(spans, t) / whole;
  const theirs = own ? day.snapshot.timeline.filter((x) => pick!(useOf(x))) : day.snapshot.timeline;
  // A browser is one piece, whatever sites were looked at in it; a site's own page shows the site.
  const as = (x: Interval) => (l.app?.kind === 'site' ? x.own.merged : x.own.app);
  const piece = (visit: Interval[]) => {
    const first = visit[0]!, { kind, name, key } = as(first), start = first.start, end = visit[visit.length - 1]!.end;
    const used = visit.reduce((n, x) => n + x.end.t - x.start.t, 0), left = at(start.t), wide = at(end.t) - left, long = end.t - start.t;
    const tip = [`${dayRange(day, start, end)}\t${fmtDur(used)}`, `${safeText(name, 24)}\t${ctx.kinds.of(first.category).name}`];
    // On the app's own page there is nothing to go to.
    const el = h(own ? 'div' : 'button', {
      class: `piece${cat !== null && first.category !== cat ? ' dulled' : ''}`, 'data-tip': tip.join('\n'), 'data-fk': `piece:${start.t}`,
      'aria-label': tip.join(t.comma).replaceAll('\t', ' '), ...(own ? { role: 'img', tabindex: 0 } : { 'data-app': key }),
    },
      h('span', { class: 'used', 'aria-hidden': 'true' }, unbroken(visit).map(([from, to]) => css(h('i'), { left: pct((from - start.t) / long), width: pct((to - from) / long) }))),
      tile(name, kind, (kind === 'app' ? ctx.book?.icon(name) : ctx.sites?.icon(name)) ?? null),
      h('span', { class: 'words', 'aria-hidden': 'true' }, h('b', null, safeText(name)), h('small', null, clock(start.wall))));
    return css(h('li', null, el), { left: pct(left), '--wide': pct(wide), '--hue': own ? l.hue : hueOf(ctx.kinds.of(first.category).colour) });
  };
  const said = t.between(clock(within.from), clock(within.to));
  return h('div', {
    class: 'hours zoomed', 'data-date': day.date, 'data-axis': axisOf(spans), 'data-first': l.start * 3600, 'data-fk': 'chart', tabindex: 0, role: 'group',
    'aria-label': t.used(said), 'aria-keyshortcuts': '+ - ArrowLeft ArrowRight',
  },
    now && spans.some((s) => now.t >= s.from && now.t <= s.to) ? orb(now, pct(at(now.t)), HIGH, false) : null,
    h('ol', { class: 'pieces', 'data-plot': true, 'aria-label': t.inOrder(said) }, visits(cut(day, theirs, within), as).map(piece)),
    ticks(spans, whole));
}
