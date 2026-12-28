// The categories time is counted under: the five everyone begins with, and
// what the user has made of them. A day is stored with one of five words, but
// the category an app is in now counts for all of its time, also for what was
// recorded before it got there.

import { language, type Lang } from '../i18n/lang.ts';
import { both, words } from '../i18n/words.ts';
import type { TargetKind } from './contract.ts';
import { safeText } from './text.ts';

const t = words({ none: both('未分类', 'Uncategorized') });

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
/** Days have the same five in small letters, and names sorted by hand may be in none. */
const STORED = new Map([...FIVE.map((c) => [c.id.toLowerCase(), c.id] as const), [NONE.toLowerCase(), NONE] as const]);
/** A category of the user's own, as a name of the history can be given one. */
const OWN = /^k[0-9a-f]{8}$/;

/**
 * What one is called now among all of them. One of the five that still has its
 * shipped name says it in the language in force, unless another is called that
 * already: the rule of the background's settings/words.go. The English names of
 * the five are their IDs. What is stored keeps its name.
 */
function called(c: Category, all: readonly Category[]): Category {
  if (language() !== 'en' || FIVE.find((f) => f.id === c.id)?.name !== c.name) return c;
  const english = c.id.toLowerCase();
  return all.some((o) => o.id !== c.id && o.name.toLowerCase() === english) ? c : { ...c, name: c.id };
}

/** All there are, in the user's order. */
export interface Kinds {
  readonly all: readonly Category[];
  /** The same as they are kept, which is what taking a removal back puts back. */
  readonly stored: readonly Category[];
  /** What to show for one. A word nobody knows is shown as it is, sanitised. */
  of(id: string): Category;
  /** Its place in the order; whatever is in none comes last. */
  rank(id: string): number;
}

/** `stored`: as they are kept; the names it gives are those of the language in force when asked. */
export function kinds(stored: readonly Category[] = FIVE): Kinds {
  const at = new Map(stored.map((c, i) => [c.id, i]));
  let told: Lang | null = null, named: readonly Category[] = stored;
  const all = () => {
    if (told !== language()) { told = language(); named = stored.map((c) => called(c, stored)); }
    return named;
  };
  return {
    get all() { return all(); },
    stored,
    of: (id) => all()[at.get(id) ?? -1] ?? { id, name: id && id !== NONE ? safeText(id, 16) : t.none, colour: 'grey' },
    rank: (id) => at.get(id) ?? stored.length + (id === NONE ? 1 : 0),
  };
}

/** Which category the time of an app or a site belongs to; `app` is the one a site was looked at in. */
export type Sorter = (target: { kind: TargetKind; name: string }, stored: string, app?: string) => string;

/** A site has no category of its own: it is in that of its browser. `now`: the category an app is in, null when nobody knows; then it is the one the time was stored with, if that is still there. */
export function sorter(k: Kinds, now: (name: string) => string | null): Sorter {
  const known = new Map<string, string | null>();
  return ({ kind, name }, stored, app) => {
    const of = kind === 'app' ? name : app;
    if (of !== undefined) {
      let id = known.get(of);
      if (id === undefined) known.set(of, (id = now(of)));
      if (id !== null) return id;
    }
    const id = STORED.get(stored) ?? (OWN.test(stored) ? stored : undefined);
    return id === undefined ? stored || NONE : k.all.some((c) => c.id === id) ? id : NONE;
  };
}

/** The one with the most seconds, the first of equals. */
export function mostOf(cats: ReadonlyMap<string, number>): string {
  return [...cats].reduce((a, b) => (b[1] > a[1] ? b : a), ['', 0])[0];
}
