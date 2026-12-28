// Picking a first and a last day in a month grid. The first click or Enter
// begins a stretch of days, the second ends it. Arrows move by days and weeks,
// PageUp and PageDown by months, with Shift by years. Used by the range of the
// pages and by the CSV export.

import { addDays, clampDate, monthDay, weekday } from '../data/time.ts';
import { monthOfYear, weekdayHeads } from '../i18n/date.ts';
import { both, words } from '../i18n/words.ts';
import { h } from './dom.ts';
import { dayName } from './format.ts';

const t = words({
  yearBefore: both('上一年', 'Previous year'), monthBefore: both('上个月', 'Previous month'),
  monthAfter: both('下个月', 'Next month'), yearAfter: both('下一年', 'Next year'),
  dates: both('日期', 'Dates'),
});

export interface Calendar {
  readonly el: HTMLElement;
  /** The first and last day chosen. */
  readonly range: [from: string, to: string];
  /** Gives the keyboard the last day chosen. */
  focus(): void;
}

export interface CalendarOptions {
  from: string;
  to: string;
  /** The first day that can be chosen; none without it. */
  first: string | null;
  /** The last one. */
  today: string;
  changed(from: string, to: string): void;
}

const monthStart = (date: string) => `${date.slice(0, 8)}01`;
/** The first day of the month `n` months away. */
function monthsOn(month: string, n: number): string {
  const at = Number(month.slice(0, 4)) * 12 + Number(month.slice(5, 7)) - 1 + n;
  return `${String(Math.floor(at / 12)).padStart(4, '0')}-${String((at % 12) + 1).padStart(2, '0')}-01`;
}

export function calendar({ from, to, first, today, changed }: CalendarOptions): Calendar {
  const within = (d: string) => clampDate(d, first, today), low = first !== null && first < today ? first : first === null ? null : today;
  [from, to] = [within(from), within(to)];
  /** The month shown, the day the keyboard is on, and whether the second day is waited for. */
  let month = monthStart(to), at = to, half = false;
  const el = h('div', { class: 'cal' });

  /** `n` months from the one shown, as far as anything can be chosen. */
  const turn = (n: number) => {
    const next = monthsOn(month, n);
    month = next > monthStart(today) ? monthStart(today) : low !== null && next < monthStart(low) ? monthStart(low) : next;
    if (monthStart(at) !== month) {
      const same = `${month.slice(0, 8)}${at.slice(8)}`, end = addDays(monthsOn(month, 1), -1);
      at = within(same <= end ? same : end);
    }
  };
  const choose = (d: string) => {
    if (!half) from = to = d;
    else if (d < from) from = d;
    else to = d;
    half = !half;
    at = d;
    paint();
    changed(from, to);
  };
  const nav = (key: string, sign: string, label: string, n: number, off: boolean) => {
    const b = h('button', { class: 'btn', type: 'button', 'data-fk': `cal:${key}`, 'aria-label': label, disabled: off }, sign);
    b.addEventListener('click', () => { turn(n); paint(); });
    return b;
  };

  function paint(): void {
    const held = el.contains(document.activeElement) ? (document.activeElement as HTMLElement).dataset.fk : undefined;
    const back = low !== null && month <= monthStart(low), on = month >= monthStart(today), years = low === null || low.slice(0, 4) !== today.slice(0, 4);
    const cells: HTMLElement[] = weekdayHeads().map((d) => h('i', { 'aria-hidden': 'true' }, d));
    for (let i = (weekday(month) + 6) % 7; i > 0; i--) cells.push(h('span', null));
    for (let d = month; monthStart(d) === month; d = addDays(d, 1)) {
      const off = d > today || (first !== null && d < first);
      const b = h('button', { type: 'button', 'data-day': d, 'data-fk': `cal:day-${d}`, 'aria-label': dayName(d, ''), 'aria-pressed': String(d >= from && d <= to), tabindex: d === at ? 0 : -1, disabled: off }, monthDay(d).day);
      b.addEventListener('click', () => choose(d));
      cells.push(b);
    }
    el.replaceChildren(h('header', null,
      h('span', null, years ? nav('year-before', '«', t.yearBefore, -12, back) : null, nav('month-before', '‹', t.monthBefore, -1, back)),
      h('b', { 'aria-live': 'polite' }, monthOfYear(month)),
      h('span', null, nav('month-after', '›', t.monthAfter, 1, on), years ? nav('year-after', '»', t.yearAfter, 12, on) : null)),
    h('div', { class: 'days', role: 'group', 'aria-label': t.dates }, cells));
    if (held) (el.querySelector<HTMLElement>(`[data-fk="${held}"]:enabled`) ?? el.querySelector<HTMLElement>('.days [tabindex="0"]'))?.focus();
  }

  el.addEventListener('keydown', (e) => {
    const day = (e.target as HTMLElement).dataset.day;
    const step = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -7, ArrowDown: 7 }[e.key], pages = { PageUp: -1, PageDown: 1 }[e.key];
    if (!day || e.altKey || e.ctrlKey || e.metaKey || (step === undefined && pages === undefined)) return;
    e.preventDefault();
    if (step !== undefined) {
      at = within(addDays(day, step));
      month = monthStart(at);
    } else turn(pages! * (e.shiftKey ? 12 : 1));
    paint();
    el.querySelector<HTMLElement>('.days [tabindex="0"]')?.focus();
  });
  paint();

  return {
    el,
    get range(): [string, string] { return [from, to]; },
    focus: () => el.querySelector<HTMLElement>('.days [tabindex="0"]')?.focus(),
  };
}
