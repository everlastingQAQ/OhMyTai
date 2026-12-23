import { readFileSync } from 'node:fs';
import { parseSnapshot, type Snapshot } from '../src/data/contract.ts';

export function fixture(date: string, dir = 'days'): unknown {
  return JSON.parse(readFileSync(new URL(`./fixtures/${dir}/${date}.json`, import.meta.url), 'utf8'));
}
export function snap(date: string, dir = 'days'): Snapshot {
  return parseSnapshot(fixture(date, dir), date);
}
/** Epoch seconds of a +08:00 wall time on a date. */
export function at(date: string, hhmm: string): number {
  return Date.parse(`${date}T${hhmm}:00+08:00`) / 1000;
}
