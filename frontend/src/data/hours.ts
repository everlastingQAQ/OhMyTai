// The day by the hour of its own clock.

import { zoneAt } from './contract.ts';
import type { DayModel } from './model.ts';

/** Pieces of an interval that each stay inside one hour of the day's clock. */
export function* byHour(day: DayModel, x: { start: { t: number }; end: { t: number } }): Generator<{ hour: number; from: number; to: number }> {
  for (let t = x.start.t; t < x.end.t;) {
    const at = day.at(t);
    const zone = day.snapshot.zone && zoneAt(day.snapshot.zone, t);
    const to = Math.min(x.end.t, t + 3600 - (at.wall % 3600), zone ? zone.end : Infinity);
    if (at.date === day.date) yield { hour: Math.floor(at.wall / 3600), from: t, to };
    t = to;
  }
}
