// The categories the background suggests for apps that are in none
// (suggestions.read). The answer may take a pass over all history, so it is
// asked for only while 应用 is shown and something it rests on has changed,
// and nothing waits for it.

import type { Desktop } from './host.ts';
import type { Names } from './names.ts';

export interface Suggested { key: string; category: string; seconds: number }

export interface Suggestions {
  /** Those to offer, the most used first. Empty before an answer and where nothing can be taken. */
  readonly apps: readonly Suggested[];
  /** Asks if what was answered may no longer hold. Only while 应用 is shown. */
  sync(): void;
  /** Asks now. */
  read(): Promise<void>;
  /** 应用 was left: an answer that failed is asked for again next time. */
  leave(): void;
  listen(cb: () => void): () => void;
  /** Another connection. */
  reset(): void;
}

/** Phases in which an offer can be taken. */
const CHANGEABLE = new Set(['recording', 'paused']);

const object = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);
const count = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v) && v >= 0;
const text = (v: unknown): v is string => typeof v === 'string' && v.length <= 1024;

/** A suggestions.read answer; throws on one that does not add up. What was turned down is not offered here. */
export function suggestedApps(raw: unknown): Suggested[] {
  const { apps } = object(raw) ? raw : {};
  if (!Array.isArray(apps)) throw new Error('Invalid suggestions');
  return apps.map((a: unknown): Suggested => {
    const { key, category, seconds } = object(a) ? a : {};
    if (!text(key) || !key || !text(category) || !category || !count(seconds)) throw new Error('Invalid suggestion');
    return { key, category, seconds };
  });
}

export function createSuggestions(d: Desktop, names: Names): Suggestions {
  const listeners = new Set<() => void>();
  let apps: Suggested[] = [];
  /** What the last question rested on, and whether it failed. */
  let asked = '', failed = false;
  let reading: Promise<void> | null = null, epoch = 0;

  const tell = () => { for (const l of [...listeners]) l(); };
  /** An app, a category or a name has changed, or the records are others. Time alone changes none of this. */
  const basis = () => { const s = d.status; return s ? `${s.storeGen}/${s.settingsRev}/${s.namesRev ?? 0}/${s.correctionsRev ?? 0}` : ''; };
  const open = () => CHANGEABLE.has(d.status?.phase ?? '');

  function read(): Promise<void> {
    if (reading) return reading.then(() => (asked === basis() || !open() ? undefined : read()));
    const at = epoch;
    asked = basis();
    return (reading = (async () => {
      let got: Suggested[] | null = null;
      try { got = suggestedApps(await d.call('suggestions.read', {})); } catch { got = null; }
      if (at !== epoch) return;
      reading = null;
      failed = got === null;
      apps = got ?? [];
      tell();
    })());
  }

  return {
    get apps() { return open() ? apps : []; },
    sync() {
      // Once the list has its times the background has passed over the history, and need not again.
      if (open() && names.counted && !reading && asked !== basis()) void read();
    },
    read,
    leave() { if (failed) { asked = ''; failed = false; } },
    listen(cb) {
      listeners.add(cb);
      return () => listeners.delete(cb);
    },
    reset() {
      epoch++;
      apps = [];
      asked = '';
      failed = false;
      reading = null;
    },
  };
}
