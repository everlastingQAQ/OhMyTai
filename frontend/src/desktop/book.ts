// What the pages know about the apps they show: their Windows icons, the
// category each is in, how it is recorded from now on, and which other names are
// the same app. Icons are asked for
// while recording or paused (paused reads existing disk cache only, without
// fetching new icons) and only for apps that may be recorded; the background
// checks both again.

import { kinds, type Category, type Kinds } from '../data/categories.ts';
import type { AppBook } from '../ui/state.ts';
import { validHint, nameError, type AppRow, type CatalogScope, type Preferences } from './catalog.ts';
import { entries, type Entry } from './entries.ts';
import { HostError, type Desktop } from './host.ts';
import { MANY, type Names } from './names.ts';
import type { Registry } from './registry.ts';

/** Null: done. Else why not; undefined when it no longer matters. */
export type Answer = Promise<string | null | undefined>;
/** A change that was made, and how to take it back when it can be. */
export interface Filed { why: string | null | undefined; back: (() => Promise<Filed>) | null }

/**
 * What a change takes as `of` is the id of a listed app, or its name exactly as
 * it shows: a name is that of one app only.
 */

export interface DesktopBook extends AppBook {
  /** What an app says about itself: its own name, product and maker. */
  about(name: string): string;
  /** Why it cannot be called that; null when it can. */
  nameError(of: string, to: string): string | null;
  setOff(of: string, off: boolean): Answer;
  /**
   * Of a merged app: what recording it again would record, by name, and the
   * word for that; null when there is nothing of it to record again.
   */
  resume(of: string): { word: '恢复记录' | '记录'; names: string[]; run(): Answer } | null;
  /**
   * Of a merged app, asked before it is left out: how to take exactly that
   * back, so that what was left out already stays so. Null for any other app.
   */
  undoOff(of: string): (() => Answer) | null;
  /** Its own page is shown: what that says of it is read. */
  shows(name: string): void;
  /** Every app as it is listed, those known from history only among them. */
  entries(): Entry[];
  /** The listed app. */
  entry(of: string): Entry | null;
  /** The category an app is listed in, also one without a row; null for a name nobody knows. */
  shelf(name: string): string | null;
  /** Of a merged app, the names that are not recorded while others are, and the word for recording them. */
  gaps(of: string): { off: string[]; resume: string | null } | null;
  /** These names are one app with `head` from now on. */
  merge(head: Entry, others: readonly Entry[]): Promise<Filed>;
  split(entry: Entry): Promise<Filed>;
  rename(of: string, to: string): Answer;
  /** The apps in a category, by name. */
  within(category: string): string[];
  /** These apps are in that one now. */
  put(names: readonly string[], category: string): Promise<Filed>;
  /** A new one with these apps in it, at `at`. */
  add(c: Category, names?: readonly string[], at?: number): Answer;
  /** One that was removed, as it was kept, with its apps and at its place. */
  restore(c: Category, names: readonly string[], at: number): Answer;
  edit(c: Category): Answer;
  /** Its apps are in none then. */
  remove(id: string): Answer;
  stop(): void;
}

const PNG = /^iVBORw0KGgo[A-Za-z0-9+/]+=*$/;
const MAX_PNG_B64 = 65536; // 48 KiB raw PNG base64-encoded
const FAST_BATCH = 16;
const SLOW_BATCH = 2;
/** An app that is not running has no icon to give; ask again after this long. */
const AGAIN = 60000;
/** A timed-out or busy helper lookup retries sooner without blocking cached icons. */
const RETRY_FAST = 10000;
/** Nobody waits longer than this for the categories. */
const PATIENCE = 800;

/** Until the user's own are known. */
const FIRST = kinds();

export function createBook(d: Desktop, reg: Registry, names: Names): DesktopBook {
  /** By the key the host knows an app by, and by the name shown for it. */
  const byKey = new Map<string, { src: string; about: string }>(), byName = new Map<string, { src: string; about: string }>();
  const fastQueue = new Map<string, string>(), slowQueue = new Map<string, string>();
  const inFlight = new Set<string>(), slowAsked = new Map<string, number>(), pausedChecked = new Set<string>();
  const listeners = new Set<(name?: string, src?: string) => void>();
  let working = false, stopped = false, wasPaused = false;
  const canDescribe = () => d.status?.phase === 'recording' || d.status?.phase === 'paused';
  const isRecording = () => d.status?.phase === 'recording';
  /** The settings read last. While they are read anew or saved they are still shown, but cannot be changed. */
  let last: { prefs: Preferences; scope: CatalogScope; at: Map<string, number> } | null = null;
  /** Whatever becomes of the rules, the categories stay as they were read last. */
  let sorted: { kinds: Kinds; of: Map<string, string> } | null = null, early = true, patience: ReturnType<typeof setTimeout> | null = null;
  /** On their way to another category, by name: it is what was asked for that shows. */
  const pending = new Map<string, string>();

  // Names that differ by case only are two apps, so a name is matched as it is.
  const index = (name: string) => last?.at.get(name) ?? -1;
  const find = (name: string): { row: AppRow; rule: CatalogScope['rules'][number] } | null => {
    const i = index(name);
    return i < 0 ? null : { row: last!.prefs.apps[i]!, rule: last!.scope.rules[i]! };
  };
  const keyOf = (a: AppRow) => a.id || a.exe, keysOf = (names: readonly string[]) => names.map(find).flatMap((a) => (a ? [keyOf(a.row)] : []));
  const tell = () => { listed = null; for (const l of [...listeners]) l(); };
  const waited = () => { if (patience !== null) clearTimeout(patience); patience = null; early = false; };

  const off = reg.listen(() => {
    if (reg.step === 'error' || !d.ready) last = null;
    if (reg.step === 'error') waited();
    else if (early && patience === null) patience = setTimeout(() => { waited(); tell(); }, PATIENCE);
    if (reg.step === 'ready') {
      const { apps, categories } = reg.prefs!;
      last = { prefs: reg.prefs!, scope: reg.scope!, at: new Map(apps.map((a, i) => [a.name, i])) };
      sorted = { kinds: kinds(categories), of: new Map(apps.map((a) => [a.name, a.category])) };
      waited();
      if (reg.prefs!.paused) {
        slowQueue.clear();
      } else if (wasPaused) {
        pausedChecked.clear();
        for (const key of [...slowAsked.keys()]) if (!byKey.get(key)?.src) slowAsked.delete(key);
      }
      wasPaused = reg.prefs!.paused;
      byName.clear();
      reg.prefs!.apps.forEach((a, i) => {
        const k = keyOf(a);
        if (!reg.scope!.rules[i]!.artwork) {
          byKey.delete(k);
          fastQueue.delete(k);
          slowQueue.delete(k);
          slowAsked.delete(k);
          pausedChecked.delete(k);
        } else {
          if (fastQueue.has(k)) fastQueue.set(k, a.name);
          if (slowQueue.has(k)) slowQueue.set(k, a.name);
          const known = byKey.get(k);
          if (known) byName.set(a.name, known);
        }
      });
    }
    tell();
  });

  /** Shows these where they are on their way to; what it gives takes that back. */
  function onTheWay(names: readonly string[], category: string): () => void {
    for (const n of names) pending.set(n, category);
    return () => {
      for (const n of names) if (pending.get(n) === category) pending.delete(n);
      tell();
    };
  }

  /** Rows only: they are saved with the settings, as ever. */
  async function sortRows(some: readonly string[], category: string): Answer {
    const keys = keysOf(some);
    if (!keys.length) return undefined;
    const arrived = onTheWay(some, category);
    try {
      for (let i = 0; i < keys.length; i += MANY) {
        const failed = await reg.save({ categories: { keys: keys.slice(i, i + MANY), category } });
        if (failed !== null) return failed;
      }
      return null;
    } finally { arrived(); }
  }

  /** Takes a change of the names file back, while it is the last one. */
  const takeBack = (undo: number) => (undo ? async (): Promise<Filed> => ({ why: (await names.update({ undo })).why, back: null }) : null);

  async function put(of: readonly string[], category: string): Promise<Filed> {
    const chosen = of.map((x) => entry(x)).filter((e): e is Entry => !!e);
    // A row is found by its own name; with anything else among them, all go in one change.
    const some = chosen.map((e) => e.row?.a.name ?? e.name);
    if (chosen.some((e) => !e.row)) {
      const keys = chosen.map((e) => e.key).filter((k): k is string => !!k);
      if (!keys.length) return { why: undefined, back: null };
      const arrived = onTheWay(some, category);
      tell();
      try {
        let done = { why: null as string | null | undefined, undo: 0 };
        for (let i = 0; i < keys.length && done.why === null; i += MANY) done = await names.update({ categorize: { keys: keys.slice(i, i + MANY), category } });
        return { why: done.why, back: done.why === null && keys.length <= MANY ? takeBack(done.undo) : null };
      } finally { arrived(); }
    }
    const were = new Map<string, string[]>();
    for (const n of some) {
      const was = find(n)!.row.category;
      if (was !== category) were.set(was, [...(were.get(was) ?? []), n]);
    }
    const why = await sortRows(some, category);
    return {
      why,
      back: why === null && were.size ? async () => {
        let failed: string | null | undefined = null;
        for (const [was, those] of were) if (failed === null) failed = await sortRows(those, was);
        return { why: failed, back: null };
      } : null,
    };
  }

  let listed: Entry[] | null = null;
  const all = (): Entry[] => (listed ??= last ? entries(last.prefs, last.scope, names.view, sorted?.kinds ?? FIRST, pending) : []);
  const entry = (of: string) => all().find((e) => e.id === of) ?? all().find((e) => e.name === of) ?? null;
  /** A merged app is turned off and on with all of its rows at once. */
  const merged = (of: string) => { const e = entry(of); return e?.parts.length && e.rows.length && e.key ? e : null; };

  /** The stored name of each row of a merged app. */
  const stored = (e: Entry, x: Entry['rows'][number]) => x.key ?? (x === e.row ? e.key! : '');

  /**
   * What recording a merged app again takes: what was left out, or else, where
   * only the chosen are recorded, what was never chosen. Run later, it still
   * takes only the apps it names.
   */
  function back(e: Entry) {
    const manual = last?.prefs.mode === 'selected';
    const out = e.rows.filter((x) => x.r.excluded);
    const action = out.length ? 'restore' as const : 'select' as const;
    const rows = out.length ? out : manual ? e.rows.filter((x) => x.a.source !== 'user') : [];
    // It is not taken up again if it was never chosen before.
    const word = manual && rows.some((x) => x.a.source !== 'user') ? '记录' as const : '恢复记录' as const;
    const only = rows.map((x) => stored(e, x));
    return rows.length && only.every(Boolean) ? { word, names: rows.map((x) => x.a.name), run: () => reg.save({ group: { action, head: e.key!, only } }) } : null;
  }

  function applyArtwork(batch: readonly [string, string][], map: unknown): { got: Set<string>; updates: [string, string][] } {
    const got = new Set<string>(), updates: [string, string][] = [];
    if (!map || typeof map !== 'object') return { got, updates };
    for (const [key, name] of batch) {
      if (!Object.hasOwn(map, key)) continue;
      const art = (map as Record<string, { png?: unknown; label?: unknown; hint?: unknown } | null>)[key];
      const about = [art?.label, ...(validHint(art?.hint) ? art.hint.split(' · ') : [])].filter(validHint).filter((s, i, all) => s !== name && all.indexOf(s) === i).join(' · ');
      const src = typeof art?.png === 'string' && art.png.length <= MAX_PNG_B64 && PNG.test(art.png) ? `data:image/png;base64,${art.png}` : '';
      if (!src && !about) continue;
      byKey.set(key, { src, about });
      byName.set(name, { src, about });
      got.add(key);
      updates.push([name, src]);
    }
    return { got, updates };
  }

  function notifyArtwork(updates: readonly [string, string][]): void {
    for (const [name, src] of updates) {
      for (const l of [...listeners]) l(name, src);
    }
  }

  async function flush(): Promise<void> {
    if (working) return;
    working = true;
    try {
      while (!stopped && reg.prefs && canDescribe()) {
        if (fastQueue.size > 0) {
          const rev = reg.prefs.rev, phase = d.status?.phase;
          const batch = [...fastQueue].slice(0, FAST_BATCH);
          for (const [key] of batch) { fastQueue.delete(key); inFlight.add(key); }
          let map: unknown = null, errCode: string | null = null;
          try {
            map = await d.call('apps.describe', { rev, keys: batch.map(([key]) => key), cacheOnly: true });
          } catch (e) {
            errCode = e instanceof HostError ? e.code : 'error';
          } finally {
            for (const [key] of batch) inFlight.delete(key);
          }
          // Rules or phase changed meanwhile: whatever still applies is asked for again.
          if (stopped || !reg.prefs || reg.prefs.rev !== rev || d.status?.phase !== phase) return;
          const now = Date.now();
          if (errCode !== null) {
            const wait = errCode === 'timeout' || errCode === 'busy' ? RETRY_FAST : AGAIN;
            if (phase === 'recording') {
              for (const [key] of batch) slowAsked.set(key, now + wait);
            } else if (errCode !== 'timeout' && errCode !== 'busy') {
              for (const [key] of batch) pausedChecked.add(key);
            }
            continue;
          }
          const { got, updates } = applyArtwork(batch, map);
          for (const [key, name] of batch) {
            if (byKey.get(key)?.src) continue;
            if (got.has(key)) {
              if (phase === 'recording') slowAsked.set(key, now + AGAIN);
              else pausedChecked.add(key);
              continue;
            }
            if (phase === 'recording') {
              if (now >= (slowAsked.get(key) ?? 0)) slowQueue.set(key, name);
            } else {
              pausedChecked.add(key);
            }
          }
          notifyArtwork(updates);
          continue;
        }
        if (slowQueue.size > 0 && isRecording()) {
          const rev = reg.prefs.rev, phase = d.status?.phase;
          const batch = [...slowQueue].slice(0, SLOW_BATCH);
          for (const [key] of batch) { slowQueue.delete(key); inFlight.add(key); }
          let map: unknown = null, errCode: string | null = null;
          try {
            map = await d.call('apps.describe', { rev, keys: batch.map(([key]) => key) });
          } catch (e) {
            errCode = e instanceof HostError ? e.code : 'error';
          } finally {
            for (const [key] of batch) inFlight.delete(key);
          }
          // Rules or phase changed meanwhile: whatever still applies is asked for again.
          if (stopped || !reg.prefs || reg.prefs.rev !== rev || d.status?.phase !== phase) return;
          const now = Date.now();
          if (errCode !== null) {
            const wait = errCode === 'timeout' || errCode === 'busy' ? RETRY_FAST : AGAIN;
            for (const [key] of batch) slowAsked.set(key, now + wait);
            continue;
          }
          const { updates } = applyArtwork(batch, map);
          for (const [key] of batch) {
            if (!byKey.get(key)?.src) slowAsked.set(key, now + AGAIN);
          }
          notifyArtwork(updates);
          continue;
        }
        break;
      }
    } finally { working = false; }
  }

  const offNames = names.listen(tell);
  /** A category made or restored, with these apps in it. */
  const insert = async (action: 'add' | 'restore', c: Category, some: readonly string[], at?: number) => {
    // Rows by their own names; the rest as they were given.
    const own = (x: string) => entry(x)?.row?.a.name ?? (find(x) ? x : null);
    const rows = some.map(own).filter((n): n is string => !!n), first = rows.slice(0, MANY), rest = [...rows.slice(MANY), ...some.filter((x) => !own(x))];
    const keys = keysOf(first);
    const failed = await reg.save({ category: { action, id: c.id, name: c.name, colour: c.colour, ...(keys.length ? { apps: keys } : {}), ...(at === undefined ? {} : { at }) } });
    return failed === null && rest.length ? (await put(rest, c.id)).why : failed;
  };

  return {
    shows(name) {
      // One with a row may only have other names; one without is known by passing over history.
      if (canDescribe()) void (find(name) ? names.glance() : names.want(Infinity));
    },
    entries: all,
    entry,
    shelf: (of) => entry(of)?.category ?? null,
    resume(of) {
      const e = merged(of);
      return e ? back(e) : null;
    },
    undoOff(of) {
      const e = merged(of);
      if (!e) return null;
      const only = e.rows.filter((x) => !x.r.excluded).map((x) => stored(e, x));
      return only.every(Boolean) && only.length ? () => reg.save({ group: { action: 'unexclude', head: e.key!, only } }) : null;
    },
    gaps(of) {
      const e = merged(of);
      if (!e) return null;
      const off = e.rows.some((x) => x.r.included) ? e.rows.filter((x) => !x.r.included).map((x) => x.a.name) : [];
      return { off, resume: back(e)?.word ?? null };
    },
    async merge(head, others) {
      const keys = others.map((e) => e.key).filter((k): k is string => !!k);
      if (!head.key || keys.length !== others.length) return { why: undefined, back: null };
      const done = await names.update({ merge: { head: head.key, names: keys } });
      return { why: done.why, back: takeBack(done.undo) };
    },
    async split(e) {
      if (!e.key) return { why: undefined, back: null };
      const done = await names.update({ split: { head: e.key } });
      return { why: done.why, back: takeBack(done.undo) };
    },
    get busy() { return reg.step !== 'ready' || !['recording', 'paused'].includes(d.status?.phase ?? ''); },
    icon: (name) => byName.get(name)?.src || null,
    about: (name) => byName.get(name)?.about ?? '',
    get early() { return early; },
    get kinds() { return sorted?.kinds ?? FIRST; },
    category: (name) => pending.get(name) ?? sorted?.of.get(name) ?? null,
    rule(name) {
      const e = merged(name), rules = e ? e.rows.map((x) => x.r) : find(name) ? [find(name)!.rule] : [];
      return rules.length ? { off: rules.every((r) => r.excluded || r.inactive), counts: rules.some((r) => r.included) } : null;
    },
    nameError: (of, to) => (last ? nameError(to, last.prefs.apps, index(entry(of)?.row?.a.name ?? of)) : null),
    within: (category) => (last?.prefs.apps ?? []).filter((a) => a.category === category).map((a) => a.name),
    put,
    add: (c, some = [], at) => insert('add', c, some, at),
    restore: (c, some, at) => insert('restore', c, some, at),
    edit: (c) => reg.save({ category: { action: 'edit', id: c.id, name: c.name, colour: c.colour } }),
    remove: (id) => reg.save({ category: { action: 'remove', id } }),
    async setOff(of, off) {
      const e = merged(of);
      if (e) return off ? reg.save({ group: { action: 'exclude', head: e.key! } }) : back(e)?.run();
      const a = find(entry(of)?.row?.a.name ?? of);
      return a ? reg.save({ change: { action: off ? 'exclude' : a.rule.excluded ? 'restore' : 'select', id: a.row.id, exe: a.row.exe } }) : undefined;
    },
    async rename(of, to) {
      const a = find(entry(of)?.row?.a.name ?? of);
      return a ? reg.save({ change: { action: 'edit', id: a.row.id, exe: a.row.exe, name: to, category: a.row.category } }) : undefined;
    },
    want(names) {
      if (!canDescribe()) return;
      const now = Date.now(), paused = d.status?.phase === 'paused';
      for (const name of names) {
        const a = find(name), key = a && keyOf(a.row);
        if (!key || !a.rule.artwork || byKey.get(key)?.src) continue;
        if (fastQueue.has(key) || slowQueue.has(key) || inFlight.has(key)) continue;
        if (paused) {
          if (!pausedChecked.has(key)) fastQueue.set(key, a.row.name);
        } else if (now >= (slowAsked.get(key) ?? 0)) {
          fastQueue.set(key, a.row.name);
        }
      }
      void flush();
    },
    listen(cb) {
      listeners.add(cb);
      return () => listeners.delete(cb);
    },
    stop() { offNames(); stopped = true; if (patience !== null) clearTimeout(patience); patience = null; off(); listeners.clear(); fastQueue.clear(); slowQueue.clear(); inFlight.clear(); slowAsked.clear(); pausedChecked.clear(); },
  };
}
