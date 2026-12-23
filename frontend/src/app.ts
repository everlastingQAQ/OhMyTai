// Controller of 概览 and the pages of single apps: owns what is looked at,
// loads days through the injected source, draws the page and routes events.
// The views stay pure functions of ViewCtx. The bar on top, the messages at
// the foot and any other page belong to whoever mounts it.

import { kinds, NONE, sorter } from './data/categories.ts';
import { diagnostic, parseSnapshot } from './data/contract.ts';
import { buildDay, emptySnapshot, sortedDay, type DayModel } from './data/model.ts';
import { dayBounds, readRules, sourceToday, type DaySource } from './data/source.ts';
import { turned, type By } from './data/stats.ts';
import { createSums, sorted, type DaySum } from './data/sums.ts';
import type { Snapshot } from './data/contract.ts';
import { addDays, clampDate, isDate, localDate, selectable } from './data/time.ts';
import { h, inHand, scroller } from './ui/dom.ts';
import { needs } from './ui/look.ts';
import { dayPage } from './ui/pages.ts';
import { hang } from './ui/scene.ts';
import { START, type AppBook, type UiState } from './ui/state.ts';
import { dress } from './ui/tile.ts';
import { entry, push, replace } from './ui/trail.ts';

export interface MountOptions {
  /** Null shows that nothing is connected. */
  source: DaySource | null;
  /** Icons and rules of the apps shown, from a desktop host. */
  book?: AppBook;
  /** Epoch milliseconds. */
  clock?: () => number;
  /** Re-read today this often while visible; 0 disables. */
  refreshMs?: number;
  /** Hears of every page shown: 概览, or an app's page and where that was opened from. */
  onPage?: (under: 'time' | 'apps') => void;
  /** Handed from one mount to the next, so what was looked at is still there after a new connection. */
  memory?: Memory;
}

/** How each history entry was left, by its number, and 概览 as it was seen last. */
export interface Memory { places: Map<number, { state: UiState; scroll: number; focus: string | null }>; home: UiState }
export const createMemory = (): Memory => ({ places: new Map(), home: START });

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
  /** An app is called something else from now on, and always was. */
  renamed(from: string, to: string): void;
  /** Another page takes its place: nothing is read or drawn until one of ours is shown again. */
  sleep(): void;
  destroy(): void;
}

type DayEntry = { status: 'loading' } | { status: 'ready'; snapshot: Snapshot } | { status: 'error' };

const ADDRESS = /^#\/(app\/)?(day|week|month|year)(?:\/(\d{4}-\d{2}-\d{2}))?$/;
const address = (s: UiState) => (s.page === 'time' && s.by === 'day' && s.date === null ? '' : `#/${s.page === 'app' ? 'app/' : ''}${s.by}${s.date === null ? '' : `/${s.date}`}`);
/** What a look at something else does not keep. */
const FRESH = { hour: null, all: false, more: 0 } as const;

export function mount(root: HTMLElement, opts: MountOptions): AppHandle {
  const { source, book = null, memory = createMemory() } = opts, { places } = memory, clock = opts.clock ?? (() => Date.now());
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
  let animate = true, asleep = true, here = 0;
  /** Controls that are to have the focus, the first that is there; a move of the user's own ends that. So does it for the place on the page. */
  let wanted: string[] = [], place: number | null = null, ownFocus = false;

  const page = h('main', { id: 'app' }), tip = h('div', { class: 'tip', role: 'tooltip' });
  root.replaceChildren(page, tip);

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
            days.set(date, { status: 'ready', snapshot: raw === null ? emptySnapshot(date) : parseSnapshot(raw, date, { v2 }) });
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
    const date = dated(state.date);
    if (date !== state.date || (moved && date === null)) { state = { ...state, ...FRESH, date }; animate = true; replace(state.page, address(state)); }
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
    if (inHand()) later = window.setTimeout(redraw, 250); else render();
  }

  function render(): void {
    const active = document.activeElement as HTMLElement | null, box = scroller(page), models = new Map<string, DayModel | null>();
    if (!wanted.length && active && page.contains(active) && active.dataset.fk) wanted = [active.dataset.fk];
    const day = (d: string): DayModel | null | undefined => {
      const e = days.get(d);
      if (e?.status !== 'ready') return e?.status === 'error' ? null : undefined;
      if (!models.has(d)) models.set(d, sortedDay(buildDay(e.snapshot, Math.floor(clock() / 1000)), now.sort));
      return models.get(d);
    };
    page.className = state.page;
    page.replaceChildren(...dayPage({ state, today, firstDate: first(), connected: source !== null, kinds: now.kinds, day, sum: sumOf, sumsFailed: sums?.failed ?? false, animate, book }));
    hang(page);
    const busy = page.querySelector('[aria-busy=true]') !== null;
    if (!busy) animate = false;
    if (place !== null) { box.scrollTop = place; if (!busy) place = null; }
    book?.want([...page.querySelectorAll<HTMLElement>('.tile[data-app]')].map((t) => t.dataset.app!));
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
    if (state.page === 'time') memory.home = state;
    const active = document.activeElement as HTMLElement | null;
    places.set(here, { state, scroll: scroller(page).scrollTop, focus: (active && page.contains(active) && active.dataset.fk) || null });
  }

  /** The same page with something else on it. */
  function set(patch: Partial<UiState>, ...focus: string[]): void {
    const was = state;
    state = { ...state, ...patch };
    if (focus.length) wanted = focus;
    if (state.by !== was.by || state.date !== was.date) animate = true;
    replace(state.page, address(state));
    loadVisible();
    render();
  }

  /** Another page, from which the way back leads here. */
  function go(next: UiState, ...focus: string[]): void {
    keep();
    asleep = false;
    state = next;
    here = push(state.page, address(state));
    animate = true;
    place = 0;
    wanted = focus;
    update(false);
    loadVisible();
    render();
    told();
  }

  /** The entry shown now: as it was left, or what its address says. */
  function enter(): void {
    const e = entry(), was = e && places.get(e.nav), m = ADDRESS.exec(location.hash);
    // Names are not in the address: without its place an app's page is gone.
    state = was ? was.state : { ...START, by: (m?.[2] as By | undefined) ?? 'day', date: m?.[3] && isDate(m[3]) ? m[3] : null };
    state = { ...state, date: dated(state.date), cat: there(state.cat) };
    here = replace(state.page, address(state));
    animate = !was;
    place = was?.scroll ?? 0;
    wanted = was?.focus ? [was.focus] : [];
  }

  const told = () => opts.onPage?.(state.page === 'app' ? state.under : 'time');
  const last = (): UiState => ({ ...memory.home, date: dated(memory.home.date), cat: there(memory.home.cat) });
  function back(): void {
    if (entry()?.over) { history.back(); return; }
    state = last();
    here = replace('time', address(state));
    update(false);
    render();
    told();
  }

  const handle: AppHandle = {
    get state() { return state; },
    show() { keep(); asleep = false; update(true); render(); told(); },
    home() {
      if (asleep || state.page === 'app') { go(last()); return; }
      if (address(state) || state.cat !== null || state.hour !== null) go(START); else { place = 0; render(); }
    },
    open(name) { go({ ...START, page: 'app', app: `app:${name}`, by: 'week', under: 'apps' }, 'back'); },
    back,
    renamed(from, to) {
      const was = `app:${from}`, is = (s: UiState) => (s.app === was ? { ...s, app: `app:${to}` } : s);
      state = is(state);
      for (const [nav, p] of places) places.set(nav, { ...p, state: is(p.state) });
      onChanges('all');
    },
    sleep() { keep(); asleep = true; sums?.rest(); tip.classList.remove('show'); },
    destroy() {
      keep();
      unsubscribe();
      unlisten();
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
    // A square reached by the arrow keys tells its day too.
    const el = (mouse ? document.elementFromPoint(...mouse) : page.querySelector('.sq:focus-visible'))?.closest<HTMLElement>('[data-tip]');
    if (!el || !page.contains(el)) { tip.classList.remove('show'); return; }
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
    if (d.by) set({ ...FRESH, by: d.by as By });
    else if (d.turn) {
      const to = turned(state.by, state.date ?? today, Number(d.turn) as 1 | -1, first(), today);
      if (to !== null) set({ ...FRESH, date: dated(to) }, fk, fk === 'prev' ? 'next' : 'prev');
    } else if (d.hour) set({ hour: state.hour === Number(d.hour) ? null : Number(d.hour), all: false, more: 0 }, fk, `bar:${d.hour}`);
    else if (d.open) {
      const [by, date] = d.open.split(':') as [By, string];
      go({ ...state, ...FRESH, by, date: dated(date) }, `by:${by}`);
    } else if (d.cat !== undefined) set({ cat: d.cat === state.cat ? null : d.cat || null, all: false, more: 0 });
    else if (d.app) go({ ...state, ...FRESH, page: 'app', app: d.app, cat: null, under: 'time' }, 'back');
    else switch (d.act) {
      case 'now': set({ ...FRESH, date: null }, 'prev'); break;
      case 'all': set({ all: !state.all }); break;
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
      if (state.hour !== null) set({ hour: null, all: false, more: 0 }, `bar:${state.hour}`);
      else if (state.page === 'app') back();
      else if (state.cat !== null) set({ cat: null, all: false, more: 0 }, 'cat:');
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
  const onUserAct = (e: Event) => { if (!(e instanceof KeyboardEvent && ['Shift', 'Control', 'Alt', 'Meta'].includes(e.key))) { wanted = []; place = null; } };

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

  const life = new AbortController(), on = { signal: life.signal };
  page.addEventListener('click', onClick, on);
  page.addEventListener('pointermove', (e) => { mouse = e.pointerType === 'touch' ? null : [e.clientX, e.clientY]; point(); }, on);
  page.addEventListener('pointerleave', () => { mouse = null; point(); }, on);
  page.addEventListener('focusin', onFocusIn, on);
  document.addEventListener('scroll', point, { ...on, capture: true, passive: true });
  document.addEventListener('keydown', onKey, on);
  for (const act of ['pointerdown', 'keydown', 'wheel']) document.addEventListener(act, onUserAct, { ...on, capture: true, passive: true });
  document.addEventListener('visibilitychange', refresh, on);
  addEventListener('resize', () => { if (!asleep) hang(page); }, on);
  // The headline font changes what the sun has to keep clear of.
  void document.fonts?.ready.then(() => { if (!life.signal.aborted) hang(page); });
  const every = opts.refreshMs ?? 60000, timer = every > 0 ? window.setInterval(refresh, every) : 0;

  return handle;
}
