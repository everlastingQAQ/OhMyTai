// The apps as the pages list them: those with a row in the settings and those
// known from history only, the merged ones as one. Which names belong together
// is what the background says; here it is only laid out.

import { NONE, type Kinds } from '../data/categories.ts';
import { catalogKey, matchKey, type AppRow, type CatalogScope, type Preferences } from './catalog.ts';
import type { NameApp, NamePart, NamesView } from './names.ts';

/** `key`: what the records call it, where that is known. */
export interface Member { a: AppRow; r: CatalogScope['rules'][number]; key?: string }

export interface Entry {
  /** Stays the same while the page is open. */
  id: string;
  name: string;
  /** What the records call it; null until the list of names was read. */
  key: string | null;
  seconds: number;
  category: string;
  /** The row that says what it is called, what it is in and how it is recorded; null: known from history only. */
  row: Member | null;
  /** Every row among the names that are this app, its own first. */
  rows: Member[];
  /** The other names that are this app. */
  parts: NamePart[];
  /** The merged apps among these names that taking it apart gives back. */
  earlier: string[][];
}

/** Whether any of it is recorded; what has no row at all is only in the history, and is listed with the rest. */
export const listed = (e: Entry): boolean => !e.rows.length || e.rows.some((x) => x.r.included);
/** Some of its names are recorded and some are not. */
export const partly = (e: Entry): boolean => e.rows.some((x) => x.r.included) && e.rows.some((x) => !x.r.included);

const rowKey = (a: AppRow) => (a.id ? `OMT-${a.id}` : null);

/**
 * `pending`: apps on their way to another category, by their names. A name is
 * that of one app only, and is matched as it is, never regardless of case.
 */
export function entries(prefs: Preferences, scope: CatalogScope, view: NamesView | null, kinds: Kinds, pending?: ReadonlyMap<string, string>): Entry[] {
  const members = prefs.apps.map((a, i): Member => ({ a, r: scope.rules[i]! }));
  const byKey = new Map<string, Member>(), byName = new Map<string, Member>();
  for (const m of members) {
    const k = rowKey(m.a);
    if (k) byKey.set(k, m);
    byName.set(m.a.name, m);
  }
  const member = (x: { key: string; name: string; row: boolean }): Member | undefined => {
    const m = x.row ? byKey.get(x.key) ?? byName.get(x.name) : undefined;
    if (m) m.key = x.key;
    return m;
  };
  const known = new Map<Member, NameApp>(), inside = new Set<Member>();
  for (const a of view?.apps ?? []) {
    const own = member(a);
    if (own) known.set(own, a);
    for (const p of a.parts) { const m = member(p); if (m) inside.add(m); }
  }
  const there = (id: string) => (kinds.all.some((c) => c.id === id) ? id : NONE);
  const sorted = (name: string, id: string) => pending?.get(name) ?? there(id);

  // Those added last come first until the times say otherwise.
  const out = members.slice().reverse().filter((m) => !inside.has(m)).map((m): Entry => {
    const v = known.get(m), parts = v?.parts ?? [];
    return {
      id: matchKey(m.a), name: m.a.name, key: v?.key ?? rowKey(m.a), seconds: v?.seconds ?? 0, category: sorted(m.a.name, m.a.category),
      row: m, rows: [m, ...parts.map(member).filter((x): x is Member => !!x)], parts, earlier: v?.earlier ?? [],
    };
  });
  for (const a of view?.apps ?? []) {
    if (a.row) continue;
    out.push({ id: `h:${a.key}`, name: a.name, key: a.key, seconds: a.seconds, category: sorted(a.name, a.category || a.stored), row: null, rows: a.parts.map(member).filter((x): x is Member => !!x), parts: a.parts, earlier: a.earlier });
  }
  return out;
}

/**
 * What is left of a name without what tells two copies of one software apart.
 * A stored name holds no bracket and no dot: what is in brackets and a version
 * with dots are only ever found in the file names of the rows.
 */
export function bare(name: string): string {
  // The background makes these up in the language in force (supervisor/words.go).
  if (name.startsWith('未命名应用 ') || name.startsWith('Unnamed app ')) return '';
  return catalogKey(name)
    .replace(/( 历史| - old)+$/, '')
    .replace(/\.exe$/, '')
    .replace(/\((x86|x64|32[ -]?bit|64[ -]?bit|32 ?位|64 ?位)\)/g, ' ')
    .replace(/(?<![a-z0-9])(x86_64|amd64|arm64|x64|x86|win32|win64|32[ -]?bit|64[ -]?bit)(?![a-z0-9])/g, ' ')
    .trim()
    // A version: with dots or a v, a year, or one or two digits on their own.
    .replace(/(([ _-]+(v\d+|(19|20)\d\d|\d{1,2}))|([ _-]*v?\d+(\.\d+)+))$/, '')
    .replace(/(?<=\p{L})(32|64)$/u, '')
    .replace(/[\s_.-]+/g, '');
}

const forms = (e: Entry): Set<string> => new Set([e.name, ...e.parts.map((p) => p.name), ...e.rows.map((x) => x.a.exe)].map(bare).filter(Boolean));

/** Whether two apps look like one software. It only puts them first in the list: nothing is merged by itself. */
export function alike(of: Entry): (other: Entry) => boolean {
  const mine = forms(of);
  return (other) => [...forms(other)].some((f) => mine.has(f));
}

/**
 * The one the others are merged into, which gives the name and the icon: the
 * app that was chosen first, but one with a row goes before one without.
 */
export function headOf(first: Entry, others: readonly Entry[]): Entry {
  if (first.row) return first;
  return others.filter((e) => e.row).sort((a, b) => b.seconds - a.seconds)[0] ?? first;
}
