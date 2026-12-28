// A day as people remember it: 9:20 to 10:30 writing, then the chat. Real
// days switch windows every few seconds, so brief visits join the stretch
// around them. Every second given belongs to exactly one stretch, and what a
// stretch is made of is kept in its parts.

import type { Interval, TargetKind } from './contract.ts';
import { PAUSE } from './sums.ts';
import type { Instant } from './time.ts';

export interface Part { key: string; kind: TargetKind; name: string; seconds: number }

export interface Stretch {
  start: Instant;
  end: Instant;
  /** Seconds of use, without the pauses in between. */
  seconds: number;
  /** What was used, most first. */
  parts: Part[];
}

interface Node { start: Instant; end: Instant; seconds: number; parts: Map<string, Part> }

const most = (n: Node) => [...n.parts.values()].reduce((a, b) => (b.seconds > a.seconds ? b : a)).key;

function join(a: Node, b: Node): Node {
  const parts = new Map(a.parts);
  for (const [k, p] of b.parts) parts.set(k, { ...p, seconds: p.seconds + (parts.get(k)?.seconds ?? 0) });
  return { start: a.start, end: b.end, seconds: a.seconds + b.seconds, parts };
}

/**
 * Joins what is shorter than a pause into a neighbour, shortest first: the
 * one that already holds the same thing, else the longer one. Neighbours that
 * end up mainly the same are one.
 */
function settle(run: Node[]): Node[] {
  const out: Node[] = [], same = (a: Node, b: Node) => most(a) === most(b);
  for (const n of run) {
    const last = out[out.length - 1];
    if (last && same(last, n)) out[out.length - 1] = join(last, n);
    else out.push(n);
  }
  while (out.length > 1) {
    let i = 0;
    for (let k = 1; k < out.length; k++) if (out[k]!.seconds < out[i]!.seconds) i = k;
    const short = out[i]!;
    if (short.seconds >= PAUSE) break;
    const before = out[i - 1], after = out[i + 1], key = most(short), holds = (n: Node) => n.parts.get(key)?.seconds ?? 0;
    const better = !before ? 1 : !after ? -1 : holds(after) - holds(before) || after.seconds - before.seconds;
    let at = better > 0 ? i : i - 1;
    do {
      out.splice(at, 2, join(out[at]!, out[at + 1]!));
      if (at > 0 && same(out[at - 1]!, out[at]!)) at--;
    } while (out[at + 1] && same(out[at]!, out[at + 1]!));
  }
  return out;
}

// In 时间轴 a browser is one thing, whatever sites were looked at in it: by `own.app`.

/** The stretches of these uses, in order; a longer pause, or something else for as long, parts them. */
export function stretches(uses: readonly Interval[]): Stretch[] {
  const runs: Node[][] = [];
  let last = -Infinity;
  for (const { start, end, own: { app: { key, kind, name } } } of uses) {
    const seconds = end.t - start.t, node: Node = { start, end, seconds, parts: new Map([[key, { key, kind, name, seconds }]]) };
    if (start.t - last < PAUSE) runs[runs.length - 1]!.push(node); else runs.push([node]);
    last = end.t;
  }
  return runs.flatMap(settle).map((n) => ({ ...n, parts: [...n.parts.values()].sort((a, b) => b.seconds - a.seconds) }));
}

/**
 * Neighbouring uses of one thing that no pause parts, each group one visit.
 * What is brief stays its own here: nothing is taken into another's.
 */
export function visits(uses: readonly Interval[], of: (x: Interval) => { key: string } = (x) => x.own.app): Interval[][] {
  const out: Interval[][] = [];
  for (const x of uses) {
    const last = out[out.length - 1], before = last?.[last.length - 1];
    if (before && of(before).key === of(x).key && x.start.t - before.end.t < PAUSE) last!.push(x);
    else out.push([x]);
  }
  return out;
}
