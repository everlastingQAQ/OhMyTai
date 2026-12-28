// The list of every app the statistics ever show, with its time, and the one
// change at a time to what belongs together and what old names are sorted as.
// The background keeps and applies that; nothing is merged here. It is read
// only when a page needs it.

import { both, words } from '../i18n/words.ts';
import { HostError, type Desktop } from './host.ts';
import type { Registry } from './registry.ts';

export interface NamePart { key: string; name: string; seconds: number; row: boolean }
export interface NameApp {
  /** What the records call it. */
  key: string;
  name: string;
  seconds: number;
  /** It has a row in the settings, which says its category and rules. */
  row: boolean;
  /** Of an app without a row: what it was sorted as by hand, and what most of its records say. */
  category: string;
  stored: string;
  parts: NamePart[];
  /** The merged apps among these names that taking it apart gives back, by their keys, its own first. */
  earlier: string[][];
}
export interface NamesView { rev: number; namesRev: number; counted: boolean; state: string; apps: NameApp[] }

export type NamesPatch =
  | { categorize: { keys: string[]; category: string } }
  | { merge: { head: string; names: string[] } }
  | { split: { head: string } }
  /** The offered categories: take some, turn others down, or both as one. */
  | { suggest: { keys: string[] }; decline?: { keys: string[] } }
  | { decline: { keys: string[] } }
  | { undo: number };

/** `why` null: done, and `undo` takes it back while nothing else has changed. Undefined: it no longer matters. */
export interface Changed { why: string | null | undefined; undo: number }

export interface Names {
  /** What was read last; null before that. */
  readonly view: NamesView | null;
  /** The history has been passed over and the times are there. */
  readonly counted: boolean;
  /**
   * Reads what is needed and nothing more: the times anew when they are older
   * than `age`, else only what a change has made stale.
   */
  want(age?: number): Promise<void>;
  /** Reads only what was merged and sorted, without passing over history. */
  glance(): Promise<void>;
  /** In how many milliseconds the times may be read anew. */
  due(): number;
  /** Null: done. Else why not. One change is made after another. */
  update(patch: NamesPatch): Promise<Changed>;
  listen(cb: () => void): () => void;
  reset(): void;
}

/** So many names fit into one change. */
export const MANY = 512;
/** The times are read again no sooner than this, and later when that takes long. */
export const AGAIN = 30000;
/** So much longer than it took. */
const SLOWLY = 30;

const object = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);
const count = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v) && v >= 0;
const text = (v: unknown): v is string => typeof v === 'string' && v.length <= 1024;

function part(raw: unknown): NamePart {
  const { key, name, seconds, row } = object(raw) ? raw : {};
  if (!text(key) || !key || !text(name) || !name || !count(seconds) || typeof row !== 'boolean') throw new Error('Invalid name');
  return { key, name, seconds, row };
}

export function namesView(raw: unknown): NamesView {
  const { rev, namesRev, counted, state, apps } = object(raw) ? raw : {};
  if (!count(rev) || !count(namesRev) || typeof counted !== 'boolean' || !text(state) || !Array.isArray(apps)) throw new Error('Invalid names');
  return {
    rev, namesRev, counted, state,
    apps: apps.map((a: unknown): NameApp => {
      const { category, stored, parts, earlier } = object(a) ? a : {};
      if (!text(category) || !text(stored) || !Array.isArray(parts) || !Array.isArray(earlier) ||
        !earlier.every((g) => Array.isArray(g) && g.every(text))) throw new Error('Invalid name');
      return { ...part(a), category, stored, parts: parts.map(part), earlier: earlier as string[][] };
    }),
  };
}

const t = words({
  conflict: both('名单刚刚变了，再试一次。', 'The list just changed. Try again.'),
  invalid: both('现在做不了这个改动，核对一下再试。', 'This change can’t be made now. Check and try again.'),
  storage: both('没能保存，还是原来的样子。', 'Couldn’t save. Nothing changed.'),
  unavailable: both('现在改不了，过一会儿再试。', 'Can’t change this now. Try again later.'),
  timeout: both('不确定有没有改成，核对一下。', 'Not sure the change was made. Please check.'),
  busy: both('后台正忙，过一会儿再试。', 'OhMyTai is busy. Try again later.'),
  unmade: both('没有改成，核对一下。', 'The change wasn’t made. Please check.'),
  frozen: both('名字文件现在不能改。', 'The names file can’t be changed right now.'),
});
const WHY: Record<string, () => string> = {
  conflict: () => t.conflict,
  invalid: () => t.invalid,
  storage: () => t.storage,
  unavailable: () => t.unavailable,
  timeout: () => t.timeout,
  busy: () => t.busy,
};
const why = (e: unknown) => {
  if (!(e instanceof HostError)) return t.unmade;
  // A file from a later version, or one that cannot be read, is not written over.
  if (e.code === 'storage' && !e.body.retry) return t.frozen;
  return WHY[e.code]?.() ?? t.unmade;
};

export function createNames(d: Desktop, reg: Registry, clock: () => number = () => Date.now()): Names {
  const listeners = new Set<() => void>();
  let view: NamesView | null = null, epoch = 0;
  /** When the times were last read, and how long that took. */
  let countedAt = 0, took = 0;
  /** One read at a time of each kind. */
  let counting: Promise<void> | null = null, looking: Promise<void> | null = null;
  /** The corrections the list was counted under; they change the times and nothing else says so. */
  let corrected = 0;
  /** A read that failed is not tried again at once. */
  let failedAt = -Infinity;
  /** Settles when the last change asked for is done. */
  let last: Promise<unknown> = Promise.resolve();

  const tell = () => { for (const l of [...listeners]) l(); };
  const behind = () => !view || view.namesRev !== (d.status?.namesRev ?? view.namesRev) || view.rev !== (d.status?.settingsRev ?? view.rev) || corrected !== (d.status?.correctionsRev ?? 0);

  /**
   * Takes what was answered for what shows. An answer without the times does
   * not take the place of a list that has them, as after the background opened
   * the data anew: the last list stays until the times are counted again.
   * True: they have to be.
   */
  function take(next: NamesView): boolean {
    if (view?.counted && !next.counted) { countedAt = -Infinity; return true; }
    view = next;
    return false;
  }
  const recount = (): Promise<void> => (counting ??= read(true).finally(() => { counting = null; }));

  async function read(full: boolean): Promise<void> {
    const at = epoch, from = clock(), under = d.status?.correctionsRev ?? 0;
    try {
      const next = namesView(await d.call('names.read', { count: full }));
      if (at !== epoch) return;
      if (full) { countedAt = clock(); took = countedAt - from; }
      // An answer that was overtaken says nothing.
      if (view && (next.namesRev < view.namesRev || next.rev < view.rev)) return;
      if (take(next)) {
        if (!full) await recount();
        return;
      }
      corrected = under;
    } catch {
      if (at !== epoch) return;
      failedAt = clock();
    }
    tell();
  }

  const due = (age = AGAIN) => (view?.counted ? countedAt + Math.max(age, took * SLOWLY) - clock() : 0);

  function want(age = AGAIN): Promise<void> {
    if (clock() - failedAt < AGAIN) return Promise.resolve();
    if (due(age) <= 0) return recount();
    if (behind()) return (looking ??= read(false).finally(() => { looking = null; }));
    return counting ?? looking ?? Promise.resolve();
  }

  async function change(patch: NamesPatch): Promise<Changed> {
    const at = epoch, rev = reg.prefs?.rev;
    if (reg.step !== 'ready' || !rev || !view) return { why: t.unavailable, undo: 0 };
    let undo = 0, failed: string | null = null, moved = rev;
    try {
      const answer = await d.call('names.update', { rev, namesRev: view.namesRev, patch });
      if (at !== epoch) return { why: undefined, undo: 0 };
      if (!object(answer) || !count(answer.rev) || !count(answer.namesRev) || !count(answer.undo)) throw new Error('Invalid answer');
      undo = answer.undo;
      moved = answer.rev;
    } catch (e) {
      if (at !== epoch) return { why: undefined, undo: 0 };
      failed = why(e);
    }
    // What shows next shows what is saved now.
    if (moved > rev || failed !== null) await reg.load();
    const next = await d.call('names.read', { count: false }).then(namesView, () => null);
    if (at !== epoch) return { why: undefined, undo: 0 };
    if (next) {
      if (take(next)) await recount();
      else tell();
    }
    return { why: failed, undo };
  }

  return {
    get view() { return view; },
    get counted() { return view?.counted === true; },
    want,
    glance() {
      if (clock() - failedAt < AGAIN || !behind()) return counting ?? looking ?? Promise.resolve();
      return (looking ??= read(false).finally(() => { looking = null; }));
    },
    due: () => due(),
    update(patch) {
      // What was asked for before another background answered is dropped.
      const at = epoch, mine = last.then(() => (at === epoch ? change(patch) : { why: undefined, undo: 0 }));
      last = mine.catch(() => {});
      return mine;
    },
    listen(cb) {
      listeners.add(cb);
      return () => listeners.delete(cb);
    },
    reset() {
      epoch++;
      view = null;
      counting = looking = null;
      countedAt = took = 0;
      failedAt = -Infinity;
      tell();
    },
  };
}
