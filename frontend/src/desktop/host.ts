// Desktop host adapter: the page's DaySource over the background's -ui pipe
// (340 02-ipc §5, §7, §8, §9). The window process forwards calls and events
// unchanged; this module keeps the zone run table, status and data
// revisions, buffers events during a resync and drops stale results.

import type { CaptureControl, CaptureState, DaySource, PauseFor } from '../data/source.ts';
import { setLanguage, type Lang } from '../i18n/lang.ts';
import { takenParts, type DayCorrections } from '../data/edits.ts';
import { isDate } from '../data/time.ts';
import type { Mode } from '../ui/light.ts';
import type { Tint } from '../ui/tint.ts';

export interface HostErrorBody { code: string; retry?: boolean; [k: string]: unknown }

/** A failed pipe call. Only the fixed code and fields; never system text. */
export class HostError extends Error {
  readonly body: HostErrorBody;
  constructor(body: HostErrorBody) {
    super(`host: ${body.code}`);
    this.name = 'HostError';
    this.body = body;
  }
  get code(): string { return this.body.code; }
}

export interface Ref { epoch: string; generation: number }
export interface ConnInfo extends Ref { state: 'connected' | 'disconnected' | 'mismatch' | 'exiting'; sinceMs: number; canStart: boolean; stopping: boolean }

export interface HostEvent extends Ref { n: string; p: unknown }

export interface AboutInfo { build: string; hasDataDir?: boolean; os?: string }
export type AboutLinkKey = 'repo' | 'releases';

/** What the window process offers the page (Wails binding or a test fake). */
export interface Transport {
  call(method: string, params: unknown, signal: AbortSignal, ref: Ref): Promise<unknown>;
  onEvent(cb: (ev: HostEvent) => void): (() => void) | void;
  onConn(cb: (c: ConnInfo) => void): (() => void) | void;
  connection(): Promise<ConnInfo>;
  pickApp(ref: Ref): Promise<unknown>;
  listApps(source: 'running' | 'system', ref: Ref): Promise<unknown>;
  startBackground(ref: Ref): Promise<boolean>;
  reconnect(): Promise<void>;
  /** The colour at the top of the page, for the window's title bar. */
  light?(top: string, dark: boolean): void;
  /** Keeps how the window is to look from now on; false when that failed. */
  setLook?(look: SavedLook): Promise<boolean>;
  /** Purely local build/platform metadata for 设置. */
  about?(): Promise<AboutInfo | null>;
  /** Opens this app's verified local data directory in Explorer. */
  openDataDir?(): Promise<boolean>;
  /** Opens an allowlisted project URL in the system browser. */
  openLink?(key: AboutLinkKey): Promise<boolean>;
  /** The window's own dialog, then the data job on the file picked there. Null: nothing was picked. */
  backup?(ref: Ref): Promise<unknown>;
  exportCSV?(ask: ExportAsk, ref: Ref): Promise<unknown>;
  chooseBackup?(ref: Ref): Promise<unknown>;
  /** The look as the window keeps it, which restoring a backup may have changed. */
  savedLook?(): Promise<SavedLook | null>;
  /** Only the tray panel's page uses these. */
  panel?: PanelWindow;
}

/** What the tray panel's page asks of its window, and hears of it. */
export interface PanelWindow {
  /** The page has drawn itself, this many pixels high. */
  drawn(height: number): void;
  close(): void;
  /** To the main window. */
  main(): void;
  /** The panel has come on to the screen, or left it. */
  onView(cb: (v: { open: boolean; keyboard: boolean }) => void): (() => void) | void;
}

/** Which rows a CSV file is to have, and of which days. */
export interface ExportAsk { kind: 'intervals' | 'daily'; from: string; to: string }

/** `pane`: the colour of the window before its page is there. */
export interface SavedLook { mode: Mode; day: Tint & { pane: string }; night: Tint & { pane: string } }

export interface Run { start: number; end: number; date: string }
export interface ZoneTable { zoneRev: number; runs: Run[]; validFrom: number; validUntil: number }

export interface WriteView { state: string; class?: string; skipped?: number; ok: boolean; lost: number; unconfirmed: number; pending: number; committed: number; full: boolean; near: boolean; delayed: boolean }

export interface Status {
  statusRev: number;
  phase: string;
  stop: string | null;
  code?: string;
  captureRev: number;
  paused: boolean;
  /** When a pause with an end goes on: "18:03", "明天" or a date. */
  resumes?: string;
  /** A pause has passed its end and could not be ended. */
  overdue?: boolean;
  consent: boolean;
  apps: number;
  tray: string;
  ipc: string;
  read: string;
  settings: string;
  settingsRev: number;
  autostartState?: 'unknown' | 'mismatch';
  zone: string;
  sites: { enabled: boolean; available: boolean };
  ui: { webview2: string };
  write: WriteView;
  seenLost?: number;
  seenUnconfirmed?: number;
  firstDate?: string;
  lastExit: string | null;
  lastLost?: number;
  lastUnconfirmed?: number;
  unclean: boolean;
  /** Paused because a change was not saved, not by the user. */
  held?: boolean;
  settled?: 'first' | 'update';
  storeGen: number;
  /** What became of the file of merged names, when it could not be used as it is; and its changes. */
  names?: string;
  namesRev?: number;
  /** The same of the corrections of recorded time. */
  corrections?: string;
  correctionsRev?: number;
  /** Counts changes of the website settings and of which browsers are connected. */
  websitesRev?: number;
  /** Recording is stopped on something a backup can be restored over. */
  restorable?: boolean;
  /** The language in force, and what the user set it by. */
  language?: Lang;
  languageChoice?: 'system' | Lang;
}

export const ConsentTextVersion = 3;

const FQN = 'ohmytai/desktop/internal/ui.HostService.';

interface Cancellable<T> extends Promise<T> { cancel?(): void }
interface WailsRuntime {
  Call: { ByName(name: string, ...args: unknown[]): Cancellable<unknown> };
  Events: { On(name: string, cb: (e: { data: unknown }) => void): () => void };
}

export interface WailsGlobals {
  _wails?: { setResizable?: ((value: boolean) => void) | undefined } | undefined;
}

/**
 * Turns off Wails's JS client-area resize handles on our native framed Windows
 * window. Wails v3 drag.ts gates client-area edge resize on `frameless` for
 * Linux but leaves it on unconditionally for Windows, creating a duplicate top
 * resize edge right under the native title bar (and duplicate inner edges and
 * corners around the viewport) while Win32 WS_THICKFRAME already handles
 * native outer-frame resizing.
 */
export function disableWailsClientResize(host: WailsGlobals = globalThis as WailsGlobals): void {
  const wails = host._wails;
  if (!wails) return;
  wails.setResizable?.(false);
  wails.setResizable = () => {};
}

/** The Wails runtime the asset server provides at /wails/runtime.js (no npm dependency). */
export async function wailsTransport(): Promise<Transport> {
  const url = '/wails/runtime.js';
  const rt = (await import(url)) as WailsRuntime;
  disableWailsClientResize();
  const by = (m: string, ...args: unknown[]) => rt.Call.ByName(FQN + m, ...args);
  /** What came back over the pipe, if it is from the connection that was asked. */
  const result = (answer: unknown, ref: Ref): unknown => {
    const r = answer as (Ref & { result?: unknown; error?: HostErrorBody }) | null;
    if (!r) throw new HostError({ code: 'internal' });
    if (r.generation !== ref.generation || r.epoch !== ref.epoch) throw new HostError({ code: 'disconnected' });
    if (r.error) throw new HostError(r.error);
    return r.result ?? null;
  };
  const picked = async (ref: Ref, m: string, ...args: unknown[]) => {
    const r = await by(m, ...args, ref);
    return r ? result(r, ref) : null;
  };
  return {
    async call(method, params, signal, ref) {
      if (signal?.aborted) throw new DOMException('aborted', 'AbortError');
      const p = by('Call', method, params ?? {}, ref);
      const onAbort = () => p.cancel?.();
      signal?.addEventListener('abort', onAbort, { once: true });
      try {
        const r = await p;
        if (signal?.aborted) throw new DOMException('aborted', 'AbortError');
        return result(r, ref);
      } finally {
        signal?.removeEventListener('abort', onAbort);
      }
    },
    onEvent(cb) { return rt.Events.On('ohmytai:evt', (e) => {
      const ev = e.data as HostEvent;
      if (typeof ev?.n === 'string' && ev.generation > 0 && ev.epoch) cb(ev);
    }); },
    onConn(cb) { return rt.Events.On('ohmytai:conn', (e) => cb(e.data as ConnInfo)); },
    async connection() { return (await by('Connection')) as ConnInfo; },
    pickApp(ref) { return by('PickApp', ref); },
    listApps(source, ref) { return by('ListApps', source, ref); },
    async startBackground(ref) { return (await by('StartBackground', ref)) === true; },
    async reconnect() { await by('Reconnect'); },
    light(top, dark) { by('Light', top, dark).catch(() => {}); },
    async setLook(look) { return (await by('SetLook', look)) === true; },
    async about() {
      const r = (await by('About')) as AboutInfo | null;
      return r && typeof r.build === 'string' ? r : null;
    },
    async openDataDir() { return (await by('OpenDataDir')) === true; },
    async openLink(key) { return (await by('OpenLink', key)) === true; },
    backup(ref) { return picked(ref, 'Backup'); },
    exportCSV(ask, ref) { return picked(ref, 'ExportCSV', ask.kind, ask.from, ask.to); },
    chooseBackup(ref) { return picked(ref, 'ChooseBackup'); },
    async savedLook() { return ((await by('SavedLook')) as SavedLook | null) ?? null; },
    panel: {
      drawn(height) { by('PanelDrawn', height).catch(() => {}); },
      close() { by('PanelClose').catch(() => {}); },
      main() { by('PanelMain').catch(() => {}); },
      onView(cb) { return rt.Events.On('ohmytai:panel', (e) => {
        const v = e.data as { open?: unknown; keyboard?: unknown } | null;
        cb({ open: v?.open === true, keyboard: v?.keyboard === true });
      }); },
    },
  };
}

const sleep = (ms: number, life: AbortSignal, signal?: AbortSignal) => new Promise<void>((res, rej) => {
  const clean = () => {
    clearTimeout(t);
    signal?.removeEventListener('abort', stop);
    life.removeEventListener('abort', stop);
  };
  const stop = () => { clean(); rej(new DOMException('aborted', 'AbortError')); };
  const t = setTimeout(() => { clean(); res(); }, ms);
  if (signal?.aborted || life.aborted) { stop(); return; }
  signal?.addEventListener('abort', stop, { once: true });
  life.addEventListener('abort', stop, { once: true });
});

/** Civil date of an instant from the run table; throws outside it (the page keeps its last date). */
export function dateIn(table: ZoneTable | null, nowMs: number): string {
  if (!table) throw new Error('no zone table');
  const t = Math.floor(nowMs / 1000);
  if (t < table.validFrom || t >= table.validUntil) throw new Error('outside the zone table');
  for (const r of table.runs) if (t >= r.start && t < r.end) return r.date;
  throw new Error('no run');
}

interface AdapterOptions {
  clock?: () => number;
  onSyncError?: () => void;
}
interface DayChange { dataRev: number; storeGen: number; zoneRev: number; dates: string[] }
/** What day.read and days.read answer: how new it is, and the rest. */
interface Answer { zoneRev: number; dataRev: number; storeGen: number; day?: unknown; corrected?: unknown }

/** Adds a later event to a waiting one, as the background does for a slow pipe: the newest status, and all changed days. */
function merged(old: HostEvent, ev: HostEvent): boolean {
  if (ev.n !== old.n) return false;
  if (ev.n === 'status.changed') {
    if ((ev.p as Status).statusRev > (old.p as Status).statusRev) old.p = ev.p;
    return true;
  }
  if (ev.n !== 'day.changed') return false;
  const a = old.p as DayChange, b = ev.p as DayChange;
  if (a.storeGen !== b.storeGen || a.zoneRev !== b.zoneRev) return false;
  old.p = { ...b, dataRev: Math.max(a.dataRev, b.dataRev), dates: [...new Set([...(a.dates ?? []), ...(b.dates ?? [])])] };
  return true;
}

type ChangeListener = (dates: readonly string[] | 'all') => void;

class Session {
  ref: Ref;
  abort = new AbortController();
  ready = false;
  queue: HostEvent[] = [];
  syncing: Promise<void> | null = null;
  again = false;
  renewing: Promise<void> | null = null;
  constructor(ref: Ref) { this.ref = { generation: ref.generation, epoch: ref.epoch }; }
}

const disconnected = () => new HostError({ code: 'disconnected' });
const stale = () => new HostError({ code: 'zone_stale' });
const unavailable = () => new HostError({ code: 'unavailable' });
const readable = new Set(['recording', 'paused', 'source_retry', 'source_error']);
/** A change of settings closes the database and opens it again; both usually pass in a blink. */
export const BETWEEN = new Set(['reconfiguring', 'opening']);

/** Each handshake owns its requests, event queue and revision baselines. */
export class Desktop {
  private readonly t: Transport;
  private readonly options: AdapterOptions;
  private readonly off: (() => void) | void;
  private session: Session | null = null;
  private storeGen = 0;
  private zoneRev = 0;
  private readonly dateRev = new Map<string, number>();
  /** What each answer of readDay said of corrections. */
  private readonly held = new WeakMap<object, DayCorrections>();
  private readonly listeners = new Set<ChangeListener>();
  private readonly statusListeners = new Set<(s: Status) => void>();
  status: Status | null = null;
  table: ZoneTable | null = null;
  unsavedPause = false;

  constructor(t: Transport, options: AdapterOptions = {}) {
    this.t = t;
    this.options = options;
    this.off = t.onEvent((ev) => this.onEvent(ev));
  }

  get ready(): boolean { return this.session?.ready === true; }
  get signal(): AbortSignal | undefined { return this.session?.abort.signal; }

  disconnect(): void {
    const old = this.session;
    this.session = null;
    old?.abort.abort();
  }

  destroy(): void {
    this.disconnect();
    this.off?.();
    this.listeners.clear();
    this.statusListeners.clear();
  }

  private live(session = this.session): Session {
    if (!session || session !== this.session || session.abort.signal.aborted) throw disconnected();
    return session;
  }

  /** Capture the connection before handing control to Wails. */
  async call(method: string, params?: unknown, signal?: AbortSignal): Promise<unknown> {
    const s = this.live();
    const life = s.abort.signal;
    if (signal?.aborted) throw new DOMException('aborted', 'AbortError');
    const both = signal && new AbortController();
    const abort = () => both?.abort();
    if (both) {
      signal!.addEventListener('abort', abort, { once: true });
      life.addEventListener('abort', abort, { once: true });
    }
    try {
      const value = await this.t.call(method, params, both?.signal ?? life, s.ref);
      this.live(s);
      if (signal?.aborted) throw new DOMException('aborted', 'AbortError');
      return value;
    } finally {
      signal?.removeEventListener('abort', abort);
      life.removeEventListener('abort', abort);
    }
  }

  onStatus(cb: (s: Status) => void): () => void {
    this.statusListeners.add(cb);
    return () => this.statusListeners.delete(cb);
  }

  private emit(dates: readonly string[] | 'all'): void {
    for (const l of [...this.listeners]) l(dates);
  }

  private advance(storeGen: number, zoneRev: number): void {
    if (storeGen > this.storeGen || zoneRev > this.zoneRev) this.dateRev.clear();
    this.storeGen = Math.max(storeGen, this.storeGen);
    this.zoneRev = Math.max(zoneRev, this.zoneRev);
  }

  private applyStatus(status: Status): void {
    const old = this.status;
    if ((old && status.statusRev <= old.statusRev) || status.storeGen < this.storeGen) return;
    this.status = status;
    // Before anyone hears of the status: what is drawn from it is worded in its language.
    const reworded = setLanguage(status.language);
    this.advance(status.storeGen, this.zoneRev);
    if (status.settings !== 'unsaved') this.unsavedPause = false;
    for (const l of [...this.statusListeners]) l(status);
    // The background makes some names up, in its language: they are read again.
    if (old && (reworded || old.storeGen !== status.storeGen || old.firstDate !== status.firstDate || old.namesRev !== status.namesRev)) this.emit('all');
    // A change is sent with the revision its day was read at: every day at hand is read again.
    else if (old && old.correctionsRev !== status.correctionsRev && this.dateRev.size) this.emit([...this.dateRev.keys()]);
  }

  private applyZone(table: ZoneTable, now?: number): boolean {
    if (table.zoneRev < this.zoneRev) return false;
    const prev = this.table;
    if (prev && prev.zoneRev === table.zoneRev) {
      // The relevant time can move backwards. A late window for the old
      // future must not displace one that covers the current clock.
      const at = this.options.clock ? this.options.clock() / 1000 : now;
      const covers = (z: ZoneTable) => at !== undefined && at >= z.validFrom && at < z.validUntil;
      if (covers(prev) && !covers(table)) return false;
      if (table.validUntil <= prev.validUntil && (covers(prev) || !covers(table))) return false;
    }
    this.advance(this.storeGen, table.zoneRev);
    this.table = table;
    return true;
  }

  /** Initial/reconnect sync. A transport without identity starts a fresh session. */
  resync(ref?: Ref): Promise<void> {
    const active = this.session;
    if (ref && active && ref.generation === active.ref.generation && ref.epoch === active.ref.epoch) {
      if (!active.abort.signal.aborted) return this.sync(active);
      // A failed sync retired the view and its pending commands. A retry
      // keeps this handshake's baselines and queued corrections only.
      this.session = new Session(ref);
      this.session.queue = active.queue;
      return this.sync(this.session);
    }
    this.disconnect();
    this.status = this.table = null;
    this.storeGen = this.zoneRev = 0;
    this.unsavedPause = false;
    this.dateRev.clear();
    this.session = new Session(ref ?? { epoch: '', generation: 0 });
    return this.sync(this.session);
  }

  /** Same-connection resync preserves high-water marks. At most one extra
   * pass is pending and an event flood becomes a full refresh. */
  private sync(s: Session): Promise<void> {
    if (s.syncing) { s.again = true; return s.syncing; }
    // Establish the barrier before dispatch, then retire it in the same
    // turn as the replay so there is no unobserved queue between passes.
    s.syncing = Promise.resolve().then(async () => {
      try {
        let passes = 0;
        do {
          this.live(s);
          // A continuous stream of resync requests cannot monopolize
          // the pipe. Fail visibly and wait for an explicit retry.
          if (++passes > 2) throw new HostError({ code: 'busy' });
          s.again = false;
          await this.refreshStatus();
          this.live(s);
          const table = await this.call('zone.get') as ZoneTable;
          this.live(s);
          this.applyZone(table);
          this.emit('all');
          const q = s.queue;
          s.queue = [];
          for (const ev of q) this.apply(s, ev);
          if (this.status?.storeGen !== this.storeGen || this.table?.zoneRev !== this.zoneRev) s.again = true;
        } while (s.again);
        s.ready = true;
      } catch (e) {
        if (this.session === s) {
          s.ready = false;
          s.abort.abort();
          this.options.onSyncError?.();
        }
        throw e;
      } finally {
        s.syncing = null;
      }
    });
    return s.syncing;
  }

  private onEvent(ev: HostEvent): void {
    const s = this.session;
    if (!s || (ev.generation ?? 0) !== s.ref.generation || (ev.epoch ?? '') !== s.ref.epoch) return;
    if (s.syncing || !s.ready) {
      // The resync snapshot has no per-day data revision. Keep the
      // announced minima even when the replay queue has to be discarded.
      if (ev.n === 'day.changed') this.remember(ev.p as DayChange);
      if (s.queue.some((q) => merged(q, ev))) return;
      if (s.queue.length >= 64) {
        s.queue = [];
        s.again = true;
      }
      s.queue.push({ ...ev });
      return;
    }
    this.apply(s, ev);
  }

  private remember(p: DayChange): string[] {
    if (p.storeGen < this.storeGen || p.zoneRev < this.zoneRev) return [];
    this.advance(p.storeGen, p.zoneRev);
    const dates = (p.dates ?? []).filter(isDate);
    for (const date of dates) this.dateRev.set(date, Math.max(this.dateRev.get(date) ?? 0, p.dataRev));
    return dates;
  }

  private apply(s: Session, ev: HostEvent): void {
    switch (ev.n) {
      case 'day.changed': {
        const p = ev.p as DayChange;
        if (p.storeGen < this.storeGen) return;
        if (p.zoneRev < this.zoneRev) { this.emit('all'); return; }
        const dates = this.remember(p);
        if (this.status?.storeGen !== p.storeGen || this.table?.zoneRev !== p.zoneRev) {
          void this.sync(s).catch(() => {});
        } else if (dates.length) this.emit(dates);
        return;
      }
      case 'zone.changed':
        if (this.applyZone(ev.p as ZoneTable)) this.emit('all');
        return;
      case 'status.changed':
        this.applyStatus(ev.p as Status);
        return;
      case 'resync':
        void this.sync(s).catch(() => {});
        return;
    }
  }

  async refreshZone(nowMs?: number): Promise<void> {
    const s = this.live();
    if (s.renewing) return s.renewing;
    s.renewing = (async () => {
      const table = await this.call('zone.get') as ZoneTable;
      this.live(s);
      if (this.applyZone(table, nowMs === undefined ? undefined : nowMs / 1000)) this.emit('all');
    })().finally(() => { s.renewing = null; });
    return s.renewing;
  }

  async refreshStatus(): Promise<Status | null> {
    const s = this.live();
    const status = await this.call('status.get') as Status;
    this.live(s);
    this.applyStatus(status);
    return this.status;
  }

  /** The next status, the end of this connection or that of `signal`. */
  private nextStatus(s: Session, signal?: AbortSignal): Promise<void> {
    return new Promise((res) => {
      const ends = [s.abort.signal, ...(signal ? [signal] : [])];
      const done = () => { off(); for (const e of ends) e.removeEventListener('abort', done); res(); };
      const off = this.onStatus(done);
      for (const e of ends) e.addEventListener('abort', done);
      if (ends.some((e) => e.aborted)) done();
    });
  }

  async readDay(date: string, signal?: AbortSignal): Promise<unknown> {
    const s = this.live();
    for (;;) {
      if (s.syncing) await s.syncing;
      // Taken before asking, so it is never newer than the day. One that moved
      // meanwhile may have passed this date by: then the day is asked for again.
      const rev = this.status?.correctionsRev ?? 0;
      const { day, corrected } = await this.read('day.read', { date }, date, signal);
      if (day == null) throw new HostError({ code: 'internal' });
      if (rev !== (this.status?.correctionsRev ?? 0)) continue;
      this.held.set(day, { rev, taken: takenParts(corrected) });
      return day;
    }
  }

  /** Days that change meanwhile are the caller's to read again: it hears of them like everyone. */
  async readSums(from: string, to: string, signal?: AbortSignal): Promise<unknown> {
    return this.read('days.read', { from, to }, null, signal);
  }

  /** A change of settings in the middle is no failure: it is read once the store is open again. */
  private async read(method: string, params: object, date: string | null, signal?: AbortSignal): Promise<Answer> {
    const s = this.live();
    for (;;) {
      if (s.syncing) await s.syncing;
      while (BETWEEN.has(this.status?.phase ?? '') && !signal?.aborted) {
        await this.nextStatus(s, signal);
        this.live(s);
      }
      try { return await this.readOnce(s, method, params, date, signal); }
      catch (e) {
        if (signal?.aborted) throw e;
        // The refusal can be here before the status that explains it.
        if (e instanceof HostError && BETWEEN.has(String(e.body.phase))) await this.refreshStatus();
        else if (!BETWEEN.has(this.status?.phase ?? '')) throw e;
      }
    }
  }

  /** A date's floor is the maximum of notifications and accepted results.
   * Recheck it on every return, including the one permitted stale reread. */
  private async readOnce(s: Session, method: string, params: object, date: string | null, signal?: AbortSignal): Promise<Answer> {
    const store = this.storeGen, zone = this.zoneRev;
    const check = () => {
      this.live(s);
      if (signal?.aborted) throw new DOMException('aborted', 'AbortError');
      if (!s.ready || !this.status || !readable.has(this.status.phase) || this.status.storeGen !== store || store !== this.storeGen) throw unavailable();
      if (!zone || this.table?.zoneRev !== zone || zone !== this.zoneRev) throw stale();
    };
    const delays = [250, 1000];
    let retries = 0;
    let reread = false;
    for (;;) {
      check();
      let r: Answer;
      try {
        r = await this.call(method, { ...params, zoneRev: zone }, signal) as Answer;
      } catch (e) {
        check();
        if (e instanceof HostError && (e.code === 'busy' || e.code === 'timeout') && retries < delays.length) {
          await sleep(delays[retries++]!, s.abort.signal, signal);
          continue;
        }
        if (e instanceof HostError && e.code === 'zone_stale') await this.refreshZone().catch(() => {});
        throw e;
      }
      if (s.syncing) await s.syncing;
      check();
      if (r.zoneRev !== zone) throw stale();
      if (!Number.isSafeInteger(r.dataRev) || r.dataRev < 0) throw new HostError({ code: 'internal' });
      if (r.storeGen !== store || (date !== null && r.dataRev < (this.dateRev.get(date) ?? 0))) {
        if (reread) throw unavailable();
        reread = true;
        continue;
      }
      if (date !== null) this.dateRev.set(date, r.dataRev);
      return r;
    }
  }

  source(): DaySource {
    const self = this;
    const owner = this.session;
    // Only a completed capture-state read or command can advance the
    // revision represented by this page's pause/resume control.
    let displayedRev = this.status?.captureRev;
    const capture: CaptureControl = {
      async state() {
        self.live(owner);
        const s = await self.refreshStatus();
        self.live(owner);
        if (s?.phase === 'source_retry') return 'retrying';
        if (s && BETWEEN.has(s.phase)) return 'loading';
        if (!s || !['recording', 'paused'].includes(s.phase)) throw unavailable();
        displayedRev = s.captureRev;
        return s.paused ? 'paused' : 'recording';
      },
      timed: true,
      resumes: () => (self.status?.paused ? self.status.resumes ?? '' : ''),
      async setPaused(paused: boolean, length?: PauseFor): Promise<CaptureState> {
        self.live(owner);
        if (!self.ready || !self.status || !['recording', 'paused'].includes(self.status.phase)) throw unavailable();
        const baseRev = self.status.captureRev;
        if (displayedRev !== undefined && displayedRev < baseRev) throw new HostError({ code: 'conflict' });
        const r = await self.call('capture.setPaused', { paused, baseRev, ...(paused && length ? { for: length } : {}) }) as { paused: boolean; captureRev: number; saved: boolean };
        self.live(owner);
        self.unsavedPause = r.paused && !r.saved;
        await self.refreshStatus().catch(() => null);
        self.live(owner);
        if (self.status.captureRev > r.captureRev) {
          self.unsavedPause = self.status.settings === 'unsaved' && self.status.paused;
          throw new HostError({ code: 'conflict' });
        }
        if (!['recording', 'paused'].includes(self.status.phase)) throw unavailable();
        displayedRev = r.captureRev;
        return r.paused ? 'paused' : 'recording';
      },
    };
    return {
      kind: 'host',
      version: 2,
      get firstDate() { return self.status?.firstDate || undefined; },
      today: (nowMs: number) => {
        try { return dateIn(self.table, nowMs); }
        catch (e) {
          if (owner && self.session === owner) void self.refreshZone(nowMs).catch(() => {});
          throw e;
        }
      },
      zoneRules: () => self.table?.zoneRev,
      readDay: async (date, signal) => { self.live(owner); return self.readDay(date, signal); },
      corrections: (answer) => self.held.get(answer as object),
      readSums: async (from, to, signal) => { self.live(owner); return self.readSums(from, to, signal); },
      capture,
      changes(listener) {
        self.listeners.add(listener);
        return () => { self.listeners.delete(listener); };
      },
    } as DaySource;
  }
}
