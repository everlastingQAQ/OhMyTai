// 几点在用 of a week, or of a range as short as one: a small hill of use for
// each day, out of what was used in every hour of it. Pointing at a day tells
// from when to when.

import type { DayModel } from '../data/model.ts';
import { hoursOfDay } from '../data/habit.ts';
import { dates, dayOfWeek, secondsOf, type Pick } from '../data/stats.ts';
import { useOf, type DaySum } from '../data/sums.ts';
import { monthDay } from '../data/time.ts';
import { weekdayHeads } from '../i18n/date.ts';
import { both, words } from '../i18n/words.ts';
import { path, runs } from './curve.ts';
import { css, draw, h } from './dom.ts';
import { clock, datedDay, fmtDur, weekdayName } from './format.ts';
import { hourScale, warm } from './hours.ts';
import type { Look } from './look.ts';

const t = words({
  comma: both('，', ', '),
  when: both('几点在用', 'Time of day'),
});

/** The row of one day: where its ground lies, and how high a whole hour of use stands. */
export const HIGH = 29, GROUND = 28, FULL = 25;
/** How high a second count of an hour stands: real use is to be seen, however little. */
export const height = (sec: number): number => (sec > 0 ? Math.max(1.5, (Math.min(sec, 3600) / 3600) * FULL) : 0);

/** Where the picked use lies on the day, joined where the eye cannot part it. */
function spots(day: DayModel, pick: Pick): [from: number, to: number][] {
  const out: [number, number][] = [];
  for (const x of day.snapshot.timeline) {
    if (!pick(useOf(x))) continue;
    const from = x.start.wall, to = x.end.date === day.date ? x.end.wall : 86400, last = out.at(-1);
    if (last && from - last[1] < 120) last[1] = to; else out.push([from, to]);
  }
  return out;
}

/** The colour fading to the ground, the same in every row. */
export const fade = (id: string) => draw('linearGradient', { id, gradientUnits: 'userSpaceOnUse', x1: 0, y1: GROUND - FULL, x2: 0, y2: GROUND },
  draw('stop', { offset: 0, 'stop-opacity': 0.5 }), draw('stop', { offset: 1, 'stop-opacity': 0.03 }));

export function hill(values: number[], fill: string): SVGElement {
  const x = (hour: number) => hour, y = (sec: number) => GROUND - height(sec);
  return draw('svg', { viewBox: `0 0 24 ${HIGH}`, preserveAspectRatio: 'none', 'aria-hidden': 'true' },
    draw('line', { class: 'ground', x1: 0, x2: 24, y1: GROUND, y2: GROUND }),
    runs(values).map((r) => [
      draw('path', { class: 'area', d: `${path(r, x, y)}L${r.at(-1)![0]},${GROUND}L${r[0]![0]},${GROUND}Z`, fill: `url(#${fill})` }),
      draw('path', { class: 'line', d: path(r, x, y) }),
    ]));
}

export function hills(l: Look): HTMLElement {
  const { ctx, span, pick } = l, known = new Map(l.days.map((d) => [d.date, d])), week = span.by === 'week';
  const stretches = (d: DaySum): [number, number][] => { const day = pick && ctx.day(d.date); return !pick ? d.runs.map((r) => [r.start, r.end]) : day ? spots(day, pick) : []; };
  const row = (date: string) => {
    const d = known.get(date), times = d ? stretches(d) : [], end = dayOfWeek(date) > 4, { month, day } = monthDay(date);
    const told = times.map(([a, b]) => `${clock(a)}–${clock(b)}`), pairs = told.length > 8;
    // Two to a line where there are many.
    const lines = pairs ? told.flatMap((t, i) => (i % 2 ? [] : [told[i + 1] ? `${t}\t${told[i + 1]}` : t])) : told;
    const tip = told.length ? [`${datedDay(date, ctx.today)}\t${fmtDur(secondsOf(d!.uses, pick))}`, ...lines].join('\n') : null;
    return h('li', { class: [end ? 'end' : '', date === ctx.today ? 'today' : ''].join(' ').trim() || null, 'data-date': date, 'data-tip': tip, role: tip && 'img', 'aria-label': tip && `${tip.split('\n')[0]!.replace('\t', ' ')}${t.comma}${told.join(t.comma)}` },
      // A range is told by its dates, and of those a weekend also by its day.
      h('span', null, week ? weekdayName(date) : `${month}/${day}${end ? ` ${weekdayHeads()[dayOfWeek(date)]}` : ''}`),
      hill(d ? hoursOfDay(d, pick) : [], end ? 'hill-end' : 'hill-day'));
  };
  return css(h('section', { class: `when hills${week ? '' : ' dated'}${warm(l.hue) ? ' warm' : ''}`, 'aria-labelledby': 'when-h' }, h('h2', { id: 'when-h' }, t.when),
    draw('svg', { class: 'fades', 'aria-hidden': 'true' }, draw('defs', {}, fade('hill-day'), fade('hill-end'))),
    h('ol', null, dates(span.from, span.to).map(row)), hourScale()), { '--hue': l.hue });
}
