// At which hours something is used: the numbers behind the charts beside the
// lists, out of the sums of days (sums.ts).

import { dayOfWeek, secondsOf, type Pick } from './stats.ts';
import type { DaySum } from './sums.ts';

const nothing = () => new Array<number>(24).fill(0);

/** Seconds of use in each hour of one day's clock. */
export function hoursOfDay(day: DaySum, pick: Pick | null): number[] {
  const out = nothing();
  for (const u of day.uses) if (!pick || pick(u)) out[u.hour]! += u.seconds;
  return out;
}

/** Average seconds of use in each hour; null where there is no day to take it from. */
export interface Usual {
  /** Monday to Friday, together. */
  weekdays: number[] | null;
  /** Saturday and Sunday, together. */
  weekend: number[] | null;
  /** By day of the week, Monday first. */
  days: (number[] | null)[];
}

/** Every day given counts, used or not; today, which is not over, only when no other day tells anything. */
export function usual(all: readonly DaySum[], today: string, pick: Pick | null): Usual {
  const over = all.filter((d) => d.date !== today), days = over.some((d) => secondsOf(d.uses, pick)) ? over : all;
  const by = Array.from({ length: 7 }, () => ({ sum: nothing(), n: 0 }));
  for (const d of days) {
    const at = by[dayOfWeek(d.date)]!;
    at.n++;
    hoursOfDay(d, pick).forEach((s, h) => { at.sum[h]! += s; });
  }
  const average = (of: typeof by) => {
    const n = of.reduce((a, x) => a + x.n, 0);
    return n ? nothing().map((_, h) => of.reduce((a, x) => a + x.sum[h]!, 0) / n) : null;
  };
  return { weekdays: average(by.slice(0, 5)), weekend: average(by.slice(5)), days: by.map((x) => average([x])) };
}
