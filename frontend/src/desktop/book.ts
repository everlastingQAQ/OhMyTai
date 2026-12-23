// What the pages know about the apps they show: their Windows icons, the
// category each is in, and how it is recorded from now on. Icons are asked for
// while recording or paused (paused reads existing disk cache only, without
// fetching new icons) and only for apps that may be recorded; the background
// checks both again.

import { kinds, type Category, type Kinds } from '../data/categories.ts';
import type { AppBook } from '../ui/state.ts';
import { validHint, catalogKey, nameError, type AppRow, type CatalogScope, type Preferences } from './catalog.ts';
import { HostError, type Desktop } from './host.ts';
import type { Registry } from './registry.ts';

/** Null: done. Else why not; undefined when it no longer matters. */
export type Answer = Promise<string | null | undefined>;

export interface DesktopBook extends AppBook {
  /** What an app says about itself: its own name, product and maker. */
  about(name: string): string;
  /** Why it cannot be called that; null when it can. */
  nameError(name: string, to: string): string | null;
  setOff(name: string, off: boolean): Answer;
  rename(name: string, to: string): Answer;
  /** The apps in a category, by name. */
  within(category: string): string[];
  /** These apps are in that one now. */
  put(names: readonly string[], category: string): Answer;
  /** A new one with these apps in it. `at`: its place, when it had one before. */
  add(c: Category, names?: readonly string[], at?: number): Answer;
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
/** So many apps fit into one change. */
const MANY = 512;
/** Nobody waits longer than this for the categories. */
const PATIENCE = 800;

/** Until the user's own are known. */
const FIRST = kinds();

export function createBook(d: Desktop, reg: Registry): DesktopBook {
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
  /** On their way to another category: it is what was asked for that shows. */
  let pending: { names: Set<string>; category: string } | null = null;

  const index = (name: string) => last?.at.get(catalogKey(name)) ?? -1;
  const find = (name: string): { row: AppRow; rule: CatalogScope['rules'][number] } | null => {
    const i = index(name);
    return i < 0 ? null : { row: last!.prefs.apps[i]!, rule: last!.scope.rules[i]! };
  };
  const keyOf = (a: AppRow) => a.id || a.exe, keysOf = (names: readonly string[]) => names.map(find).flatMap((a) => (a ? [keyOf(a.row)] : []));
  const tell = () => { for (const l of [...listeners]) l(); };
  const waited = () => { if (patience !== null) clearTimeout(patience); patience = null; early = false; };

  const off = reg.listen(() => {
    if (reg.step === 'error' || !d.ready) last = null;
    if (reg.step === 'error') waited();
    else if (early && patience === null) patience = setTimeout(() => { waited(); tell(); }, PATIENCE);
    if (reg.step === 'ready') {
      const { apps, categories } = reg.prefs!;
      last = { prefs: reg.prefs!, scope: reg.scope!, at: new Map(apps.map((a, i) => [catalogKey(a.name), i])) };
      sorted = { kinds: kinds(categories), of: new Map(apps.map((a) => [catalogKey(a.name), a.category])) };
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
          if (known) byName.set(catalogKey(a.name), known);
        }
      });
    }
    tell();
  });

  async function put(names: readonly string[], category: string): Answer {
    const keys = keysOf(names);
    if (!keys.length) return undefined;
    pending = { names: new Set(names.map(catalogKey)), category };
    try {
      for (let i = 0; i < keys.length; i += MANY) {
        const failed = await reg.save({ categories: { keys: keys.slice(i, i + MANY), category } });
        if (failed !== null) return failed;
      }
      return null;
    } finally { pending = null; tell(); }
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
      byName.set(catalogKey(name), { src, about });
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

  return {
    get busy() { return reg.step !== 'ready' || !['recording', 'paused'].includes(d.status?.phase ?? ''); },
    icon: (name) => byName.get(catalogKey(name))?.src || null,
    about: (name) => byName.get(catalogKey(name))?.about ?? '',
    get early() { return early; },
    get kinds() { return sorted?.kinds ?? FIRST; },
    category(name) {
      const key = catalogKey(name);
      return (pending?.names.has(key) ? pending.category : sorted?.of.get(key)) ?? null;
    },
    rule(name) {
      const a = find(name);
      return a && { off: a.rule.excluded || a.rule.inactive, counts: a.rule.included };
    },
    nameError: (name, to) => (last ? nameError(to, last.prefs.apps, index(name)) : null),
    within: (category) => (last?.prefs.apps ?? []).filter((a) => a.category === category).map((a) => a.name),
    put,
    async add(c, names = [], at) {
      const keys = keysOf(names).slice(0, MANY);
      const failed = await reg.save({ category: { action: 'add', id: c.id, name: c.name, colour: c.colour, ...(keys.length ? { apps: keys } : {}), ...(at === undefined ? {} : { at }) } });
      return failed === null && names.length > MANY ? put(names.slice(MANY), c.id) : failed;
    },
    edit: (c) => reg.save({ category: { action: 'edit', id: c.id, name: c.name, colour: c.colour } }),
    remove: (id) => reg.save({ category: { action: 'remove', id } }),
    async setOff(name, off) {
      const a = find(name);
      return a ? reg.save({ change: { action: off ? 'exclude' : a.rule.excluded ? 'restore' : 'select', id: a.row.id, exe: a.row.exe } }) : undefined;
    },
    async rename(name, to) {
      const a = find(name);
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
    stop() { stopped = true; if (patience !== null) clearTimeout(patience); patience = null; off(); listeners.clear(); fastQueue.clear(); slowQueue.clear(); inFlight.clear(); slowAsked.clear(); pausedChecked.clear(); },
  };
}
