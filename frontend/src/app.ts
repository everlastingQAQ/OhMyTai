// Controller of 概览 and the pages of single apps: owns what is looked at,
// loads days through the injected source, draws the page and routes events.
// The views stay pure functions of ViewCtx. The bar on top, the messages at
// the foot and any other page belong to whoever mounts it.

import { kinds, NONE, sorter } from './data/categories.ts';
import { diagnostic, parseSnapshot } from './data/contract.ts';
import { buildDay, emptySnapshot, sortedDay, type DayModel } from './data/model.ts';
import { dayBounds, readRules, sourceToday, type DaySource } from './data/source.ts';
import { lengthOf, shifted, turned, type By } from './data/stats.ts';
import { createSums, sorted, type DaySum } from './data/sums.ts';
import type { Snapshot } from './data/contract.ts';
import { addDays, clampDate, isDate, localDate, selectable } from './data/time.ts';
import { along, clockSpans, hourWithin, pickedHour, stepped, type Within } from './data/within.ts';
import { onLanguage } from './i18n/lang.ts';
import { h, inHand, scroller } from './ui/dom.ts';
import { dragToZoom } from './ui/drag.ts';
import { needs, spanAt } from './ui/look.ts';
import { chartKey, pageKey } from './ui/keys.ts';
import { createMotion } from './ui/motion.ts';
import type { DayEdits } from './ui/line-edit.ts';
import { dayPage } from './ui/pages.ts';
import { pickRange } from './ui/range-picker.ts';
import { hang } from './ui/scene.ts';
import { GATHERED, START, type AppBook, type SiteIcons, type UiState } from './ui/state.ts';
import { dress } from './ui/tile.ts';
import { entry, push, replace, settled, stepBack } from './ui/trail.ts';

export interface MountOptions {
  /** Null shows that nothing is connected. */
  source: DaySource | null;
  /** Icons and rules of the apps shown, from a desktop host. */
  book?: AppBook;
  /** Corrections of recorded time, from a desktop host. */
  edits?: DayEdits;
  /** The sites' own icons, likewise; without it every site shows its letter. */
  sites?: SiteIcons;
  /** Epoch milliseconds. */
  clock?: () => number;
  /** Re-read today this often while visible; 0 disables. */
  refreshMs?: number;
  /** Hears of every page shown: 概览, or an app's page and where that was opened from. */
  onPage?: (under: 'time' | 'apps') => void;
  /** Handed from one mount to the next, so what was looked at is still there after a new connection. */
  memory?: Memory;
}

/**
 * How each history entry was left, by its number, and on which day; 概览 as it was seen last, the range picked last,
 * which browsers have their sites shown, and whether dragging was told of. None of it outlives the window.
 */
export interface Memory { places: Map<number, { state: UiState; scroll: number; focus: string | null; on: string }>; home: UiState; range: UiState['range']; opened: Map<string, boolean>; hinted: boolean }
export const createMemory = (): Memory => ({ places: new Map(), home: START, range: null, opened: new Map(), hinted: false });

/** Nothing is read or drawn before the first of show, home and open. */
export interface AppHandle {
  readonly state: Readonly<UiState>;
  /** Shows what the present history entry stands for, as it was left. */
  show(): void;
  /** 概览 as it was left; from 概览 itself, today. */
  home(): void;
  /** The page of an app picked from the list of all. */
  open(name: string): void;
  back(): void;
  /** These are to have the focus, the first that is there, once what has it is gone; until the user's next move. */
  aim(keys: string[]): void;
  /** An app is called something else from now on, and always was. */
  renamed(from: string, to: string): void;
  /** Another page takes its place: nothing is read or drawn until one of ours is shown again. */
  sleep(): void;
  destroy(): void;
}

type DayEntry = { status: 'loading' } | { status: 'ready'; snapshot: Snapshot } | { status: 'error' };

const ADDRESS = /^#\/(app\/)?(day|week|month|year|range)(?:\/(\d{4}-\d{2}-\d{2})(?:_(\d{4}-\d{2}-\d{2}))?)?$/;
function address(s: UiState): string {
  if (s.page === 'time' && s.by === 'day' && s.date === null) return '';
  const when = s.by === 'range' ? s.range?.join('_') : s.date;
  return `#/${s.page === 'app' ? 'app/' : ''}${s.by}${when ? `/${when}` : ''}`;
}
/** The page an address stands for; names are not in it. */
function addressed(hash: string): UiState {
  const [, , by, a, b] = ADDRESS.exec(hash) ?? [], date = a && isDate(a) ? a : null;
  if (by !== 'range') return { ...START, by: (by as By | undefined) ?? 'day', date };
  return date && b && isDate(b) && date <= b ? { ...START, by, range: [date, b] } : START;
}
/** What a look at something else does not keep. */
const FRESH = { part: false, within: null, all: false, more: 0 } as const;

export function mount(root: HTMLElement, opts: MountOptions): AppHandle {
  const { source, book = null, sites = null, edits = null, memory = createMemory() } = opts, { places } = memory, clock = opts.clock ?? (() => Date.now());
  /** The source's answer now; a missing or invalid one keeps the last valid date. */
  const readToday = (fallback: string): string => {
    const t = sourceToday(source, clock());
    if (t === null) console.warn('OhMyTai: invalid today from source');
    return t ?? fallback;
  };
  // "Today" changes only in sync(), together with the days read under it.
  let today = readToday(localDate(clock()));
  const first = () => source?.firstDate ?? null;
  const inRange = (d: string) => selectable(d, first(), today);
  /** A date as the state keeps it: one that is offered, and none for today. */
  const dated = (d: string | null) => { const at = d === null ? today : clampDate(d, first(), today); return at === today ? null : at; };
  /** A range as it can be looked at: no day of it that is not offered. */
  const ranged = (r: UiState['range']): UiState['range'] => {
    if (!r) return null;
    const a = clampDate(r[0], first(), today), b = clampDate(r[1], first(), today);
    return a === r[0] && b === r[1] ? r : [a, b];
  };

  let state = START;
  const days = new Map<string, DayEntry>();
  const inflight = new Map<string, AbortController>();
  /** Days still shown after 'all' changed: they stay until their answer, whatever it is. */
  const doubted = new Set<string>();
  /** Days that changed while another page was shown. */
  const stale = new Set<string>();
  /** A V2 source: complete V2 days only, each with its own Zone; nothing is bisected. */
  const v2 = source?.version === 2;
  /** V1 sources with today(): bounds of each date under the source's rule when it was read (dayBounds). */
  const bounds = new Map<string, string>();
  /** The source's zone rule marker as of the last sync; reads started under another are stale. */
  let rules = readRules(source);
  /** The same for V1 sources: where the last today began and ended. */
  let edges = v2 ? null : dayBounds(source, today);
  let asleep = true, here = 0;
  /** The entry of history a zoom made is being left: what is shown now takes the place of the one under it. */
  let dropping = false;
  /** Controls that are to have the focus, the first that is there; a move of the user's own ends that. So does it for the place on the page. */
  let wanted: string[] = [], place: number | null = null, ownFocus = false;
  let aimed: string[] = [];

  const page = h('main', { id: 'app' }), tip = h('div', { class: 'tip', role: 'tooltip' });
  root.replaceChildren(page, tip);
  const motion = createMotion(page);

  // ---------- categories ----------
  /** The category an app is in now counts for all of its time. */
  const sorting = () => { const k = book?.kinds ?? kinds(); return { kinds: k, sort: sorter(k, (name) => book?.category(name) ?? null), done: new WeakMap<DaySum, DaySum>() }; };
  let now = sorting();
  function sumOf(date: string): DaySum | undefined {
    const raw = sums?.get(date);
    if (!raw) return undefined;
    let s = now.done.get(raw);
    if (!s) now.done.set(raw, (s = sorted(raw, now.sort)));
    return s;
  }
  /** Nobody can look at a category that has been taken away. */
  const there = (cat: string | null) => (cat === null || !book || cat === NONE || now.kinds.all.some((c) => c.id === cat) ? cat : null);

  // ---------- data ----------
  const sums = source && createSums(source, clock, (moved) => { if (moved) sync(); else redraw(); });

  function load(date: string, force = false): void {
    if (!source) return;
    if (!inRange(date)) {
      // Not offered (only today is, when first lies after it): an empty day, never a pending read.
      if (!days.has(date)) days.set(date, { status: 'ready', snapshot: emptySnapshot(date) });
      return;
    }
    const cur = days.get(date);
    if (!force && cur && cur.status !== 'error') return;
    inflight.get(date)?.abort();
    const ac = new AbortController();
    inflight.set(date, ac);
    const b = v2 ? null : dayBounds(source, date);
    if (b === null) bounds.delete(date); else bounds.set(date, b);
    const mark = rules;
    if (!cur || cur.status !== 'ready') days.set(date, { status: 'loading' });
    // Never log source text, error names or paths a source could choose.
    const fail = (why: string) => {
      console.warn('OhMyTai: day not shown', date, why);
      // A host that announces changes re-reads shown days; a failed re-read keeps the last good day.
      const had = days.get(date);
      if (source.changes && had?.status === 'ready' && cur?.status === 'ready' && !doubted.delete(date)) return;
      days.set(date, { status: 'error' });
    };
    source.readDay(date, ac.signal).then(
      (raw) => {
        if (ac.signal.aborted) return;
        inflight.delete(date);
        // Read under a rule the source has since left: the next sync drops it and reads anew.
        if (source.zoneRules && !Object.is(readRules(source), mark)) { sync(); return; }
        try {
          if (raw === null && v2) fail('no V2 day');
          else {
            const snapshot = raw === null ? emptySnapshot(date) : parseSnapshot(raw, date, { v2 }), corrections = source.corrections?.(raw);
            days.set(date, { status: 'ready', snapshot: corrections ? { ...snapshot, corrections } : snapshot });
            doubted.delete(date);
          }
        } catch (err) {
          fail(diagnostic(err));
        }
        redraw();
      },
      () => {
        if (ac.signal.aborted) return;
        inflight.delete(date);
        if (source.zoneRules && !Object.is(readRules(source), mark)) { sync(); return; }
        fail('source error');
        redraw();
      },
    );
  }

  const shown = () => new Set(needs(state, first(), today).whole);
  /** Reads what the page needs and has not got; what failed again only when `retry`. */
  function loadVisible(retry = true): void {
    if (asleep) return;
    const n = needs(state, first(), today);
    if (n.sums && n.sums[0] <= n.sums[1]) sums?.want(...n.sums, retry); else sums?.rest();
    for (const d of n.whole) if (retry || days.get(d)?.status !== 'error') load(d);
  }

  /** Drops a day's data and cancels its read, so a late answer never lands. */
  function forget(d: string): void {
    inflight.get(d)?.abort();
    inflight.delete(d);
    for (const known of [days, bounds, doubted, stale]) known.delete(d);
  }

  /**
   * The one place where today, the zone rule and the reads meet, in this
   * order: the source's rule and today (one call each); days read under
   * another rule (its marker changed, or for V1 hosts their bounds moved) or
   * now outside the range are dropped, reads in flight with them; the entry
   * and the date to show; finally each date is read at most once. `turn`:
   * another history entry is shown.
   */
  function update(turn: boolean): void {
    const prev = today, was = rules, before = state, cut = !v2 && dayBounds(source, prev) !== edges;
    today = readToday(prev);
    rules = readRules(source);
    if (!v2) edges = dayBounds(source, today);
    const moved = today !== prev, ruled = !Object.is(rules, was);
    for (const d of new Set([...days.keys(), ...inflight.keys()])) {
      const b = bounds.get(d);
      if (ruled || !inRange(d) || (b !== undefined && dayBounds(source, d) !== b)) forget(d);
    }
    if (ruled || cut) sums?.clear(); else if (moved || !turn) sums?.changed([prev, today]);
    // A finished day and a new today kept from before are read once more.
    if (moved) for (const d of [prev, today]) if (days.has(d) || inflight.has(d)) stale.add(d);
    if (turn) enter();
    const date = dated(state.date), range = ranged(state.range);
    if (date !== state.date || range !== state.range || (moved && date === null)) {
      const zoomed = state.within?.zoomed;
      // Whether the range is one looked into is as true on another day.
      state = { ...state, ...FRESH, date, range, part: state.part };
      // Behind another page the present entry is that page's; see enter for what is found on return.
      if (!asleep) {
        replace(state.page, address(state));
        // Another day has no part in what was held or zoomed into of the one before.
        drag.drop();
        if (zoomed && !turn) drop();
      }
    }
    if (asleep) return;

    const now = shown();
    for (const d of [...stale]) { stale.delete(d); if (now.has(d)) load(d, true); else forget(d); }
    if (!turn && !moved && now.has(today) && !inflight.has(today)) load(today, true);
    // A refresh leaves what failed to its button; a new date or entry tries it again.
    loadVisible(turn || state.date !== before.date);
  }
  function sync(): void { update(false); redraw(); }

  // ---------- drawing ----------
  let later = 0;
  /** What was read is shown once nothing is in the user's hand; it changes every few seconds. */
  function redraw(): void {
    clearTimeout(later);
    if (asleep) return;
    if (inHand()) later = window.setTimeout(redraw, 250); else renew();
  }

  /** The keys of the rows a fold of the list has behind it. */
  const holds = (fold: HTMLElement): string[] => JSON.parse(fold.dataset.holds ?? '[]') as string[];
  /**
   * Draws what was read anew. In the list of what the time went to, what the
   * user has open or in focus stays in sight, wherever it has moved to: an app
   * that passes a minute leaves the row of the brief ones, rows that stood by
   * themselves may be gathered, and the list may fold either away.
   */
  function renew(): void {
    const active = document.activeElement as HTMLElement | null, at = active && page.contains(active) && active.closest('.rank ol') ? active : null;
    const had = [...page.querySelectorAll<HTMLElement>('.rank ol [aria-expanded=true]'), ...(at ? [at] : [])];
    const held = new Set(had.flatMap((e) => [e.dataset.fk!, ...holds(e)]));
    // Where the row of the brief ones is gone, the focus goes to the last of them.
    const focus = at ? [at.dataset.fk!, ...holds(at).reverse()] : [];
    const draw = () => { if (focus.length) wanted = [...focus, ...aimed]; render(); };
    /** Draws once more with the closed fold of this key opened by `open`, where it has something of that behind it. */
    const show = (fk: string, open: () => void) => {
      const fold = page.querySelector<HTMLElement>(`.rank [data-fk="${fk}"][aria-expanded=false]`);
      if (fold && holds(fold).some((k) => held.has(k))) { open(); draw(); }
    };
    draw();
    show('all', () => { state = { ...state, all: true }; });
    show(GATHERED, () => memory.opened.set(GATHERED, false));
  }

  /** A day that was read, as the pages have it. */
  const modelOf = (e: DayEntry & { status: 'ready' }): DayModel => sortedDay(buildDay(e.snapshot, Math.floor(clock() / 1000)), now.sort);

  function render(): void {
    // The range that was picked is what 自选 comes back to, not a part of it that was looked into.
    if (state.by === 'range' && !state.part) memory.range = state.range;
    const active = document.activeElement as HTMLElement | null, box = scroller(page), models = new Map<string, DayModel | null>();
    if (!wanted.length && active && page.contains(active) && active.dataset.fk) wanted = [active.dataset.fk, ...aimed];
    const day = (d: string): DayModel | null | undefined => {
      const e = days.get(d);
      if (e?.status !== 'ready') return e?.status === 'error' ? null : undefined;
      if (!models.has(d)) models.set(d, modelOf(e));
      return models.get(d);
    };
    page.className = state.page;
    page.replaceChildren(...dayPage({ state, today, firstDate: first(), connected: source !== null, kinds: now.kinds, day, sum: sumOf, sumsFailed: sums?.failed ?? false, book, sites, edits, opened: memory.opened }));
    hang(page);
    motion.drawn();
    const busy = page.querySelector('[aria-busy=true]') !== null;
    if (place !== null) { box.scrollTop = place; if (!busy) place = null; }
    book?.want([...page.querySelectorAll<HTMLElement>('.tile[data-app]')].map((t) => t.dataset.app!));
    sites?.want([...page.querySelectorAll<HTMLElement>('.tile[data-site]')].map((t) => t.dataset.site!));
    point();
    if (!wanted.length) return;
    const all = [...page.querySelectorAll<HTMLButtonElement>('[data-fk]')].filter((e) => !e.disabled), find = (key: string) => all.find((e) => e.dataset.fk === key);
    const el = wanted.map(find).find(Boolean) ?? (busy || book?.busy ? undefined : find(`by:${state.by}`));
    if (!el) return;
    wanted = [];
    ownFocus = true;
    try { el.focus({ preventScroll: true }); } finally { ownFocus = false; }
  }

  // ---------- where we are ----------
  /** Remembers how the page shown is left. */
  function keep(): void {
    if (asleep) return;
    // Coming home finds the whole day: a zoom lives in its own entry of history.
    if (state.page === 'time') memory.home = state.within?.zoomed ? { ...state, within: null } : state;
    const active = document.activeElement as HTMLElement | null;
    places.set(here, { state, scroll: scroller(page).scrollTop, focus: (active && page.contains(active) && active.dataset.fk) || null, on: today });
  }

  /** The same page with something else on it; `way`: later or earlier in time. */
  function set(patch: Partial<UiState>, focus: string[] = [], way: -1 | 0 | 1 = 0): void {
    const was = state;
    state = { ...state, ...patch };
    if (focus.length) wanted = focus;
    const zoomed = (was.within?.zoomed || state.within?.zoomed) && state.within !== was.within;
    if (zoomed || state.by !== was.by || state.date !== was.date || state.range?.join() !== was.range?.join()) motion.choose(way); else motion.rest();
    replace(state.page, address(state));
    loadVisible();
    render();
    if (was.within?.zoomed && !state.within?.zoomed) drop();
  }

  /** The sites of a browser are shown or put away; `every`: all of them or the first. */
  function unfold(browser: string, every: boolean): void {
    const was = memory.opened.get(browser);
    if (every) memory.opened.set(browser, !was);
    else if (was === undefined) memory.opened.set(browser, false);
    else memory.opened.delete(browser);
    set({});
  }

  // ---------- zooming into a day ----------
  function drop(): void {
    dropping = true;
    stepBack();
  }

  /** Zoom in, out or along; null is the whole day. One entry of history holds it, so that back leaves it. */
  function zoom(within: Within | null, focus: string[] = []): void {
    // Where the clocks were put forward the chart reads times that never were: there is nothing to look at.
    const e = state.date === null ? days.get(today) : days.get(state.date);
    if (within && e?.status === 'ready' && !clockSpans(modelOf(e), within).length) return;
    if (within && !state.within?.zoomed) {
      // What lies under it is the whole day.
      state = { ...state, within: null };
      keep();
      here = push(state.page, address(state));
    }
    set({ within, all: false, more: 0 }, focus);
  }

  /** Another page, from which the way back leads here. */
  function go(next: UiState, ...focus: string[]): void {
    keep();
    asleep = false;
    state = next;
    here = push(state.page, address(state));
    motion.choose(0);
    place = 0;
    wanted = focus;
    update(false);
    loadVisible();
    render();
    told();
  }

  /** A zoom that was left on another day has to be stepped out of, once its page is drawn. */
  let outgrown = false;
  /** The entry shown now: as it was left, or what its address says. */
  function enter(): void {
    const e = entry(), was = e && places.get(e.nav);
    // Names are not in the address: without its place an app's page is gone.
    state = was ? was.state : addressed(location.hash);
    // Today as it was left may be another day by now, with no part in what was looked into.
    if (was && was.state.date === null && was.on !== today && state.within) {
      outgrown = state.within.zoomed;
      state = { ...state, within: null };
    }
    state = { ...state, date: dated(state.date), range: ranged(state.range), cat: there(state.cat) };
    here = replace(state.page, address(state));
    // One come back to stands as it was left.
    if (was) motion.rest(); else motion.choose(0);
    place = was?.scroll ?? 0;
    wanted = was?.focus ? [was.focus] : [];
  }

  const told = () => opts.onPage?.(state.page === 'app' ? state.under : 'time');
  const last = (): UiState => ({ ...memory.home, date: dated(memory.home.date), range: ranged(memory.home.range), cat: there(memory.home.cat) });

  // ---------- a range ----------
  /** Puts the question for its two days away. */
  let unask: (() => void) | null = null;
  const toRange = (range: [string, string], focus: string[], way: -1 | 0 | 1 = 0) => set({ ...FRESH, by: 'range', range }, focus, way);
  /** Asks for a first and a last day, beginning with what is looked at now. */
  function pick(focus: string): void {
    const span = spanAt(state, today);
    unask?.();
    unask = pickRange(root, {
      range: state.by === 'range' && state.range ? state.range : [span.from, span.end], first: first(), today,
      // The day may have changed while it was open.
      done: (range) => toRange(ranged(range)!, [focus]),
    });
  }
  function back(): void {
    if (entry()?.over) { history.back(); return; }
    state = last();
    here = replace('time', address(state));
    update(false);
    render();
    told();
  }

  // ---------- choosing what to look at ----------
  /** Another length of time. A range picked before comes back; asked again, another one is wanted. */
  function choose(by: By, focus: string): void {
    if (by === 'range') {
      const had = ranged(memory.range);
      if (state.by === 'range' || !had) pick(focus); else toRange(had, [focus]);
    } else set({ ...FRESH, by, ...(state.by === 'range' && state.range ? { date: dated(state.range[1]) } : {}) });
  }
  /** The span before or after, if there is one. */
  function turn(n: -1 | 1, focus: string[] = []): void {
    if (state.by === 'range') {
      const to = state.range && shifted(...state.range, n, first(), today);
      if (to) toRange(to, focus, n);
      return;
    }
    const to = turned(state.by, state.date ?? today, n, first(), today);
    if (to !== null) set({ ...FRESH, date: dated(to) }, focus, n);
  }

  /** What the user does; it waits for a step back of ours that is on its way. */
  const act = (run: () => void) => settled(() => { if (!life.signal.aborted) run(); });

  const handle: AppHandle = {
    get state() { return state; },
    show() {
      // Back where the zoom began: this entry shows what is shown already.
      if (dropping) {
        dropping = false;
        here = replace(state.page, address(state));
        if (!asleep) return;
      }
      unask?.(); drag.drop(); keep(); asleep = false; update(true); render(); told();
      if (outgrown) { outgrown = false; drop(); }
    },
    home() {
      if (asleep || state.page === 'app') { go(last()); return; }
      if (address(state) || state.cat !== null || state.within !== null) go(START); else { place = 0; render(); }
    },
    open(name) { go({ ...START, page: 'app', app: `app:${name}`, by: 'week', under: 'apps' }, 'back'); },
    back,
    aim(keys) { aimed = keys; wanted = [...keys]; },
    renamed(from, to) {
      const was = `app:${from}`, is = (s: UiState) => (s.app === was ? { ...s, app: `app:${to}` } : s);
      state = is(state);
      const every = memory.opened.get(was);
      if (every !== undefined && memory.opened.delete(was)) memory.opened.set(`app:${to}`, every);
      for (const [nav, p] of places) places.set(nav, { ...p, state: is(p.state) });
      onChanges('all');
    },
    sleep() { unask?.(); drag.drop(); keep(); asleep = true; sums?.rest(); motion.rest(); tip.classList.remove('show'); },
    destroy() {
      unask?.();
      keep();
      unsubscribe();
      unlisten();
      unheard();
      unlistenSites();
      unworded();
      sums?.clear();
      sums?.rest();
      clearInterval(timer);
      clearTimeout(later);
      for (const ac of inflight.values()) ac.abort();
      life.abort();
      root.replaceChildren();
    },
  };

  // ---------- tooltip ----------
  /** Where the mouse is over the page: a page drawn anew under it still tells of what is there. */
  let mouse: [x: number, y: number] | null = null;
  function point(): void {
    // A square reached by the arrow keys tells its day too, and a piece reached by Tab what it is.
    const el = (mouse ? document.elementFromPoint(...mouse) : page.querySelector('.sq:focus-visible, .piece:focus-visible'))?.closest<HTMLElement>('[data-tip]');
    if (!el || !page.contains(el) || page.querySelector('.dragging')) { tip.classList.remove('show'); return; }
    tip.replaceChildren(...el.dataset.tip!.split('\n').map((l) => h('p', null, l.split('\t').map((x) => h('span', null, x)))));
    const box = (el.querySelector('.fill') ?? el).getBoundingClientRect(), half = tip.offsetWidth / 2 + 8;
    tip.style.left = `${Math.min(Math.max(box.left + box.width / 2, half), innerWidth - half)}px`;
    tip.style.top = `${Math.max(box.top, tip.offsetHeight + 16)}px`;
    tip.classList.add('show');
  }

  // ---------- events ----------
  function onClick(e: Event): void {
    const t = (e.target as Element).closest<HTMLButtonElement>('button');
    if (!t || t.disabled) return;
    const d = t.dataset, fk = d.fk ?? '';
    const other = fk === 'prev' ? 'next' : 'prev';
    if (d.by) choose(d.by as By, fk);
    else if (d.turn) turn(Number(d.turn) as -1 | 1, [fk, other]);
    else if (d.hour) set({ within: pickedHour(state.within) === Number(d.hour) ? null : hourWithin(Number(d.hour)), all: false, more: 0 }, [fk, `bar:${d.hour}`]);
    else if (d.open) {
      const [by, date] = d.open.split(':') as [By, string];
      const where = by === 'range' ? { range: ranged(date.split('_') as [string, string]), part: true } : { date: dated(date) };
      go({ ...state, ...FRESH, by, ...where }, `by:${by}`);
    } else if (d.cat !== undefined) set({ cat: d.cat === state.cat ? null : d.cat || null, all: false, more: 0 });
    else if (d.sites) unfold(d.sites, false);
    else if (d.every) unfold(d.every, true);
    else if (d.app) go({ ...state, ...FRESH, page: 'app', app: d.app, cat: null, under: 'time' }, 'back');
    else switch (d.act) {
      case 'now': {
        // Of a range, the one of the same length that ends today.
        if (state.by === 'range' && state.range) toRange(ranged([addDays(today, 1 - lengthOf({ from: state.range[0], to: state.range[1] })), today])!, ['prev'], 1);
        else set({ ...FRESH, date: null }, ['prev'], 1);
        break;
      }
      case 'whole': zoom(null, ['chart']); break;
      case 'pick': pick(fk); break;
      case 'all': set({ all: !state.all }); break;
      case 'brief': unfold(GATHERED, false); break;
      case 'more': {
        const list = t.closest('section')!, at = `${list.matches('.line') ? '.line' : '.uses'} li:nth-child(${list.querySelectorAll('li').length + 1}) button`;
        set({ more: state.more + 1 });
        page.querySelector<HTMLElement>(at)?.focus({ preventScroll: true });
        break;
      }
      case 'back': back(); break;
      case 'retry': wanted = ['retry']; for (const x of shown()) if (days.get(x)?.status === 'error') load(x, true); loadVisible(); render(); break;
    }
  }

  function onKey(e: KeyboardEvent): void {
    const el = e.target as HTMLElement;
    if (asleep || e.defaultPrevented || el.closest?.('input, select, dialog') || inHand()) return;
    // Down the days of a week and across the weeks, as they are drawn.
    const step = { ArrowUp: -1, ArrowDown: 1, ArrowLeft: -7, ArrowRight: 7 }[e.key];
    if (step && el.matches?.('.cells .sq')) {
      e.preventDefault();
      mouse = null;
      page.querySelector<HTMLElement>(`.cells [data-fk="sq:${addDays(el.dataset.fk!.slice(3), step)}"]`)?.focus();
    } else if (e.key === 'Escape' && !document.querySelector('dialog[open]')) {
      if (state.within) zoom(null, state.within.zoomed ? ['chart'] : [`bar:${pickedHour(state.within)}`]);
      else if (state.page === 'app') back();
      else if (state.cat !== null) set({ cat: null, all: false, more: 0 }, ['cat:']);
    } else {
      const own = chartKey(e), chart = el.closest?.<HTMLElement>('.hours[data-axis]'), first = Number(chart?.dataset.first);
      if (own && 'zoom' in own) {
        e.preventDefault();
        const next = stepped(state.within, own.zoom, first);
        // Out of an hour that is only picked there is nowhere to go.
        if (next || state.within?.zoomed) zoom(next, ['chart']);
        return;
      }
      // While zoomed the arrows move along the day, and do not turn it.
      if (own && state.within?.zoomed) { e.preventDefault(); zoom(along(state.within, own.move, first), ['chart']); return; }
      const key = pageKey(e);
      if (!key) return;
      e.preventDefault();
      if ('turn' in key) turn(key.turn); else choose(key.by, `by:${key.by}`);
    }
  }

  function onFocusIn(e: FocusEvent): void {
    if (!ownFocus) wanted = [];
    // Of the squares only the last one visited is a stop for Tab.
    const sq = (e.target as Element).closest<HTMLElement>('.cells .sq');
    if (sq) {
      for (const x of page.querySelectorAll<HTMLElement>('.cells [tabindex="0"]')) x.tabIndex = -1;
      sq.tabIndex = 0;
    }
    if (!mouse) point();
  }
  /** A key, a click or a turn of the wheel is the user's own move. */
  const onUserAct = (e: Event) => { if (!(e instanceof KeyboardEvent && ['Shift', 'Control', 'Alt', 'Meta'].includes(e.key))) { wanted = []; aimed = []; place = null; } };

  /** Periodic and on return: today is read again when shown, other days only when the source's rule moved them. */
  const refresh = () => { if (document.visibilityState === 'visible' && !asleep) sync(); };

  /**
   * Host data changes: shown days are read again (old content stays until
   * the new day arrives, a read in flight is replaced), cached days that are
   * not shown are dropped. 'all' does so for every day, and nothing read
   * before it counts as good any more. Behind another page all wait.
   */
  function onChanges(dates: readonly string[] | 'all'): void {
    sums?.changed(dates);
    const all = dates === 'all' ? [...new Set([...days.keys(), ...inflight.keys()])] : [...new Set(dates)].filter(isDate), now = shown();
    for (const d of all) {
      if (asleep) { if (days.get(d)?.status === 'ready') stale.add(d); else forget(d); }
      else if (!now.has(d)) forget(d);
      else if (dates !== 'all') load(d, true);
      else if (days.get(d)?.status !== 'ready') forget(d);
      else { inflight.get(d)?.abort(); inflight.delete(d); stale.add(d); }
      if (dates === 'all' && stale.has(d)) doubted.add(d);
    }
    if (dates === 'all') sync(); else redraw();
  }
  const unsubscribe = source?.changes?.(onChanges) ?? (() => {});
  const unlisten = book?.listen((name, src) => {
    if (name && src) { dress(page, name, src); return; }
    now = sorting();
    state = { ...state, cat: there(state.cat) };
    redraw();
  }) ?? (() => {});

  // A refused change has what is shown read once more, so that the next try is made on what holds.
  const unheard = edits?.listen((refused) => { if (refused) for (const d of shown()) load(d, true); redraw(); }) ?? (() => {});
  const unlistenSites = sites?.listen((site, src) => (src ? dress(page, site, src, 'site') : redraw())) ?? (() => {});
  // The categories are called otherwise, and everything on show with them.
  const unworded = onLanguage(() => { now = sorting(); tip.classList.remove('show'); redraw(); });

  const life = new AbortController(), on = { signal: life.signal };
  const drag = dragToZoom(root, page, { signal: life.signal, took: (w) => act(() => zoom(w, ['chart'])), hinted: () => memory.hinted || !(memory.hinted = true) });
  page.addEventListener('click', (e) => act(() => onClick(e)), on);
  page.addEventListener('pointermove', (e) => { mouse = e.pointerType === 'touch' ? null : [e.clientX, e.clientY]; point(); }, on);
  page.addEventListener('pointerleave', () => { mouse = null; point(); }, on);
  page.addEventListener('focusin', onFocusIn, on);
  document.addEventListener('scroll', point, { ...on, capture: true, passive: true });
  document.addEventListener('keydown', (e) => act(() => onKey(e)), on);
  for (const act of ['pointerdown', 'keydown', 'wheel']) document.addEventListener(act, onUserAct, { ...on, capture: true, passive: true });
  document.addEventListener('visibilitychange', refresh, on);
  addEventListener('resize', () => { if (!asleep) hang(page); }, on);
  // The headline font changes what the sun has to keep clear of.
  void document.fonts?.ready.then(() => { if (!life.signal.aborted) hang(page); });
  const every = opts.refreshMs ?? 60000, timer = every > 0 ? window.setInterval(refresh, every) : 0;

  return handle;
}
