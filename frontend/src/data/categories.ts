// The categories time is counted under: the five everyone begins with, and
// what the user has made of them. A day is stored with one of five words, but
// the category an app is in now counts for all of its time, also for what was
// recorded before it got there.

import type { TargetKind } from './contract.ts';
import { safeText } from './text.ts';

/** `colour` is a word: which one of the page's colours it stands for is up to ui/tile.ts. */
export interface Category { id: string; name: string; colour: string }

/** The category of what is in none. */
export const NONE = 'Uncategorized';

export const FIVE: readonly Category[] = [
  { id: 'Work', name: '工作', colour: 'lake' },
  { id: 'Study', name: '学习', colour: 'amber' },
  { id: 'Communication', name: '沟通', colour: 'violet' },
  { id: 'Entertainment', name: '娱乐', colour: 'coral' },
  { id: 'Other', name: '其他', colour: 'grey' },
];
/** Days have the same five in small letters. */
const STORED = new Map(FIVE.map((c) => [c.id.toLowerCase(), c.id]));

/** All there are, in the user's order. */
export interface Kinds {
  readonly all: readonly Category[];
  /** What to show for one. A word nobody knows is shown as it is, sanitised. */
  of(id: string): Category;
  /** Its place in the order; whatever is in none comes last. */
  rank(id: string): number;
}

export function kinds(all: readonly Category[] = FIVE): Kinds {
  const at = new Map(all.map((c, i) => [c.id, i]));
  return {
    all,
    of: (id) => all[at.get(id) ?? -1] ?? { id, name: id && id !== NONE ? safeText(id, 16) : '未分类', colour: 'grey' },
    rank: (id) => at.get(id) ?? all.length + (id === NONE ? 1 : 0),
  };
}

/** Which category the time of an app or a site belongs to. */
export type Sorter = (target: { kind: TargetKind; name: string }, stored: string) => string;

/** `now`: the category an app is in, null when nobody knows; then it is the one the time was stored with, if that is still there. */
export function sorter(k: Kinds, now: (name: string) => string | null): Sorter {
  const known = new Map<string, string | null>();
  return ({ kind, name }, stored) => {
    if (kind === 'app') {
      let id = known.get(name);
      if (id === undefined) known.set(name, (id = now(name)));
      if (id !== null) return id;
    }
    const id = STORED.get(stored);
    return id === undefined ? stored || NONE : k.all.some((c) => c.id === id) ? id : NONE;
  };
}

/** The one with the most seconds, the first of equals. */
export function mostOf(cats: ReadonlyMap<string, number>): string {
  return [...cats].reduce((a, b) => (b[1] > a[1] ? b : a), ['', 0])[0];
}
