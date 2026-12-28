// The corrections the background keeps, as the window knows them: the list,
// whether it can be changed, and the two changes. The background holds the
// rules; nothing is corrected here, and what shows is only what was read.

import { correctionsView, type Correction, type CorrectionsView, type Span } from '../data/edits.ts';
import type { DayEdits } from '../ui/line-edit.ts';
import { both, words } from '../i18n/words.ts';
import { BETWEEN, HostError, type Desktop } from './host.ts';

/** Phases that tell the list, and those in which it can be changed. */
const READABLE = new Set(['recording', 'paused', 'source_retry', 'source_error']);
const CHANGEABLE = new Set(['recording', 'paused']);
/** So many stretches fit into one change. */
export const MOST_TOGETHER = 1000;

export interface Edits extends DayEdits {
  /** Reads the list anew; null when it could not be. */
  read(): Promise<CorrectionsView | null>;
  /**
   * Takes these stretches out, or gives them to `app`: all or none. `rev` is
   * that of the corrections the day was read at. Either what was made, or why not.
   */
  add(rev: number, stretches: readonly Span[], app: string): Promise<{ made: Correction[] } | { why: string }>;
  /** Undoes what was made together, if it is still there as it was. Null: done. Else why not. */
  undo(entries: readonly Correction[]): Promise<string | null>;
  /** After each status. */
  follow(): void;
  /** Another connection: ids and the revision may be used again. */
  reset(): void;
}

type Verb = 'change' | 'undo';
const zh = (verb: Verb) => (verb === 'change' ? '改' : '撤销');
const t = words({
  unsure: both((verb: Verb) => `不确定有没有${zh(verb)}成，看一下`, (verb: Verb) => (verb === 'change' ? 'The change may not have been saved. Please check' : 'The undo may not have worked. Please check')),
  moved: both((verb: Verb) => `记录刚刚变了，没${zh(verb)}成`, (verb: Verb) => `The records just changed, so nothing was ${verb === 'change' ? 'changed' : 'undone'}`),
  full: both('最多改 10000 处，先撤销几处', 'The limit is 10,000 changes. Undo a few first'),
  notSaved: both('没能保存，还是原来的样子', 'Couldn’t save, so nothing changed'),
  locked: both('改过的记录现在改不了', 'Changes to records can’t be saved right now'),
  notNow: both((verb: Verb) => `现在${zh(verb)}不了，过一会儿再试`, (verb: Verb) => `Can’t ${verb} right now. Try again soon`),
  failed: both((verb: Verb) => `没${zh(verb)}成，再试一次`, (verb: Verb) => `Couldn’t ${verb} that. Try again`),
});

function why(e: unknown, verb: Verb): string {
  // The call may have got through before the connection was lost.
  if (!(e instanceof HostError)) return t.unsure(verb);
  switch (e.code) {
    case 'conflict': return t.moved(verb);
    case 'too_large': return t.full;
    case 'storage': return e.body.retry ? t.notSaved : t.locked;
    case 'unavailable': case 'busy': return t.notNow(verb);
    case 'invalid': case 'bad_request': return t.failed(verb);
    default: return t.unsure(verb);
  }
}

const same = (a: Correction, b: Correction) => a.id === b.id && a.start === b.start && a.end === b.end && a.app === b.app && a.made === b.made;

export function createEdits(d: Desktop): Edits {
  const listeners = new Set<(refused?: boolean) => void>();
  let view: CorrectionsView | null = null, store = 0, changeable = false;
  let reading: Promise<CorrectionsView | null> | null = null, again = false;
  /** Counts the connections. */
  let epoch = 0;
  const tell = (refused?: boolean) => { for (const l of [...listeners]) l(refused); };

  function read(): Promise<CorrectionsView | null> {
    // One in flight may have been asked before the change that is to be seen.
    if (reading) { again = true; return reading; }
    const mine = epoch;
    return (reading = (async () => {
      let got: CorrectionsView | null = null;
      do {
        again = false;
        try { got = correctionsView(await d.call('corrections.read', {})); } catch { got = null; }
      } while (again && mine === epoch);
      if (mine !== epoch) return null;
      reading = null;
      if (got) {
        const news = !view || view.rev !== got.rev || view.state !== got.state;
        view = got;
        if (news) tell();
      }
      return got;
    })());
  }

  return {
    // A file from a later version, or one that cannot be read, is not written over.
    get can() { return changeable && !!view && (view.state === '' || view.state === 'reset'); },
    get list() { return view?.corrections ?? []; },
    listen(cb) {
      listeners.add(cb);
      return () => listeners.delete(cb);
    },
    read,
    async add(rev, stretches, app) {
      const [[start, end], ...more] = stretches as [Span, ...Span[]];
      let ids: number[];
      try {
        const r = await d.call('corrections.update', { rev, add: { start, end, ...(app ? { app } : {}), ...(more.length ? { more: more.map(([start, end]) => ({ start, end })) } : {}) } }) as { id: number; more?: number[] };
        ids = [r.id, ...(r.more ?? [])];
      } catch (e) {
        await read();
        // The day it was made on may be one whose new read failed, and nothing else need ever read it again.
        if (e instanceof HostError && e.code === 'conflict') tell(true);
        return { why: why(e, 'change') };
      }
      const now = await read();
      return { made: now?.corrections.filter((c) => ids.includes(c.id)) ?? [] };
    },
    async undo(entries) {
      const now = await read();
      if (!now) return t.notNow('undo');
      // After a reconnect or a restore an id may stand for something else.
      if (!entries.every((e) => now.corrections.some((c) => same(c, e)))) return t.moved('undo');
      const [first, ...more] = entries.map((e) => e.id);
      let failed: string | null = null;
      try {
        await d.call('corrections.update', { rev: now.rev, undo: first, ...(more.length ? { undoMore: more } : {}) });
      } catch (e) { failed = why(e, 'undo'); }
      await read();
      return failed;
    },
    follow() {
      const s = d.status;
      if (!s) return;
      // New settings pass in a blink: what can be done stays as it was.
      if (!BETWEEN.has(s.phase) && changeable !== CHANGEABLE.has(s.phase)) { changeable = !changeable; tell(); }
      const replaced = s.storeGen !== store;
      if (READABLE.has(s.phase) && (!view || replaced || (s.correctionsRev ?? 0) > view.rev)) {
        store = s.storeGen;
        void read();
      }
    },
    reset() {
      epoch++;
      view = null;
      reading = null;
      again = false;
      store = 0;
      changeable = false;
      tell();
    },
  };
}
