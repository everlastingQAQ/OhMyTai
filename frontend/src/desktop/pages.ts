// The desktop's own pages: 应用, 设置 and the first run. All state here is
// about the page; the settings themselves live in the registry. While those
// are read or saved the page stays to be seen, but out of reach.

import { NONE } from '../data/categories.ts';
import { dates } from '../data/stats.ts';
import { parseSums } from '../data/sums.ts';
import { addDays } from '../data/time.ts';
import { inHand, scroller, weave } from '../ui/dom.ts';
import { dur, safeText } from '../ui/format.ts';
import { dress } from '../ui/tile.ts';
import type { Toast } from '../ui/toast.ts';
import { appsPage, askWiden, found, list, PAGE, pickerDialog, tabOf, tabs, unread, waiting, type AppsState, type Picker, type Source, type Tab } from './apps-view.ts';
import type { DesktopBook } from './book.ts';
import { canStart, catalogKey, choices, matchKey, type Choice, type Patch, type PolicyAction, type Scope } from './catalog.ts';
import { BETWEEN, ConsentTextVersion, type AboutInfo, type Desktop, type Ref, type Transport } from './host.ts';
import type { Registry } from './registry.ts';
import { consentPage, settingsPage, versionCopyText, type AboutView } from './settings-view.ts';

export type OwnPage = 'apps' | 'settings' | 'consent';
const EDITABLE = new Set(['consent_needed', 'recording', 'paused', 'config_error']);
/** Phases that show the pages of single apps. */
const OPEN = new Set(['recording', 'paused', 'source_retry']);
/** Rows wait this long for the times of the week, so they do not jump once shown. */
const PATIENCE = 800;
/** Those times are read again no sooner than this. */
const AGAIN = 30000;

/** How 应用 was left, by the number of its history entry. */
interface Place { tab: Tab; query: string; limit: number; order: Map<string, number> | null; scroll: number; focus: string | null }
const FRESH: Place = { tab: 'all', query: '', limit: PAGE, order: null, scroll: 0, focus: null };

/** To the page of an app, and to the list of all. */
export interface Ways { app(name: string): void; apps(tab: Tab): void }

export function createPages(root: HTMLElement, d: Desktop, t: Transport, reg: Registry, book: DesktopBook, today: () => string, toast: Toast, go: Ways, looks: HTMLElement | null) {
  let page: OwnPage | null = null, ref: Ref | null = null, visit = 0, at = 0;
  let agreed = false, notice: string | null = null, focusNext: string | null = null;
  let week: AppsState['week'] = null, read = 0, patient = false, order: Place['order'] = null;
  let tab: Tab = 'all', query = '', limit = PAGE, later = 0;
  let picker: Picker | null = null, dialog: HTMLDialogElement | null = null;
  let aboutInfo: AboutInfo | null = null, aboutLoaded = false;
  const hasAbout = typeof t.about === 'function', canOpenDataDir = typeof t.openDataDir === 'function', canOpenLink = typeof t.openLink === 'function';
  const currentAbout = (): AboutView | null => {
    const canCopy = typeof navigator !== 'undefined' && typeof navigator.clipboard?.writeText === 'function';
    const openDir = canOpenDataDir && aboutInfo?.hasDataDir !== false;
    if (!aboutInfo && !openDir && !canOpenLink) return null;
    return { info: aboutInfo, canCopy, canOpenDataDir: openDir, canOpenLink };
  };
  function ensureAbout(): void {
    if (!hasAbout || aboutLoaded) return;
    aboutLoaded = true;
    void t.about!().then(
      (info) => { aboutInfo = info && typeof info.build === 'string' ? info : { build: 'dev' }; if (page === 'settings') refresh(); },
      () => { aboutInfo = { build: 'dev' }; if (page === 'settings') refresh(); },
    );
  }
  /** What the shown page was drawn from, besides the settings. */
  let drawn = '';
  /** Where the page is to be scrolled to once it is there. */
  let scroll: number | null = null;
  const places = new Map<number, Place>();

  const phase = () => d.status?.phase ?? '', basis = () => `${phase()}/${d.status?.autostartState}`;
  const locked = () => !EDITABLE.has(phase());
  const ready = () => page !== null && reg.step === 'ready' && !locked();
  const state = (): AppsState => ({ prefs: reg.prefs!, scope: reg.scope!, locked: locked(), open: OPEN.has(phase()), week, order: order ?? new Map(), tab, query, limit, book });
  const main = () => root.querySelector<HTMLElement>('main');
  const focused = () => { const el = document.activeElement as HTMLElement | null; return (el && root.contains(el) && !dialog?.contains(el) && el.dataset.fk) || null; };

  // ---------- showing ----------
  function draw(next: HTMLElement): void {
    const old = main(), active = document.activeElement, box = old?.querySelector('.find'), twin = next.querySelector('.find');
    if (old && twin && box?.contains(active)) {
      // Someone may be typing there.
      weave(old, box, twin);
      return;
    }
    // Whoever went on to something outside the page meanwhile stays there.
    const elsewhere = active !== null && active !== document.body && !root.contains(active);
    const key = focusNext ?? focused(), keys = [...old?.querySelectorAll<HTMLElement>('[data-fk]') ?? []].map((e) => e.dataset.fk!), from = scroll ?? (old && scroller(old).scrollTop);
    if (old) old.replaceWith(next); else root.replaceChildren(next, ...(dialog ? [dialog] : []));
    if (from !== null) scroller(next).scrollTop = from;
    if (!next.dataset.wait) scroll = null;
    if (elsewhere) { focusNext = null; return; }
    const free = [...next.querySelectorAll<HTMLButtonElement>('[data-fk]')].filter((e) => !e.disabled), find = (k: string) => free.find((e) => e.dataset.fk === k);
    // A row that left the list hands the focus to the next one, or to the one before; the last of all to the name of the list.
    const i = key ? keys.indexOf(key) : -1, kind = key?.slice(0, key.indexOf(':') + 1);
    const target = key && (find(key) ?? (kind && i >= 0 ? [...keys.slice(i + 1), ...keys.slice(0, i).reverse()].filter((k) => k.startsWith(kind)).map(find).find(Boolean) : undefined) ?? (i >= 0 ? free.find((e) => e.matches('.shelves [aria-pressed=true]')) : undefined));
    if (target) target.focus({ preventScroll: true });
    // While settings are away the control is too; it gets the focus back.
    focusNext = !target && next.dataset.wait ? key : null;
  }

  function render(): void {
    clearTimeout(later);
    if (!page) return;
    drawn = basis();
    if (reg.step === 'error') { closeDialog(); draw(unread(page)); return; }
    if (reg.step !== 'ready' || !reg.prefs || BETWEEN.has(phase()) || (page === 'apps' && !order && !week && !patient)) {
      const old = main(), step = reg.step === 'grant' ? 'grant' : 'read';
      if (!old || old.dataset.wait || step === 'grant') { if (old?.dataset.wait !== step) draw(waiting(page, step)); return; }
      // Only the rules are out of reach; someone may go on typing in the search field beside them.
      for (const part of page === 'apps' ? old.querySelectorAll<HTMLElement>('.shelves, .shelf') : [old]) {
        if (part.contains(document.activeElement)) focusNext ??= focused();
        part.inert = true;
      }
      return;
    }
    if (page === 'apps') order ??= new Map(reg.prefs.apps.map((a) => [matchKey(a), week?.get(catalogKey(a.name)) ?? 0]));
    const v = state();
    draw(page === 'apps' ? appsPage(v, notice) : page === 'settings' ? settingsPage(reg.prefs, tabs(v)[0]!.rows.length, tabs(v).at(-1)!.rows.length, locked(), d.status?.autostartState === 'mismatch', looks, notice, currentAbout()) : consentPage(v, agreed, notice));
    wantIcons();
  }
  /** What changed by itself waits for whatever is in the user's hand; a change being saved is what that was for. */
  function refresh(): void {
    clearTimeout(later);
    if (inHand() && !reg.saving) later = window.setTimeout(refresh, 250); else render();
  }
  const wantIcons = () => { if (page === 'apps') book.want([...root.querySelectorAll<HTMLElement>('.tile[data-app]')].map((e) => e.dataset.app!)); };

  function refreshList(): void {
    if (page !== 'apps' || !ready()) return;
    const v = state(), now = query ? null : tabOf(v).id;
    root.querySelector('#list')?.replaceWith(list(v));
    // What is found may be in any of them.
    for (const b of root.querySelectorAll<HTMLElement>('[data-dact=tab]')) b.setAttribute('aria-pressed', String(b.dataset.tab === now));
    wantIcons();
  }

  /** Another list is wanted; `focus` is what comes next there. */
  function turn(to: Tab, focus: string | null = null): void {
    tab = to;
    query = '';
    limit = PAGE;
    scroll = 0;
    focusNext = focus;
    render();
  }

  /** Seconds of the last seven days per shown name. Without them the rows simply say nothing about time. */
  async function readWeek(): Promise<void> {
    const id = visit, to = today(), from = addDays(to, -6), sum = new Map<string, number>();
    read = Date.now();
    try {
      for (let last = to; last >= from;) {
        const part = parseSums(await d.readSums(from, last), from, last);
        for (const u of part.days.flatMap((x) => x.uses)) if (u.target.kind === 'app') { const k = catalogKey(u.target.name); sum.set(k, (sum.get(k) ?? 0) + u.seconds); }
        last = addDays(part.from, -1);
      }
      if (id !== visit) return;
      week = sum;
    } catch {
      if (id !== visit) return;
      patient = true;
    }
    if (!order) { refresh(); return; }
    // The rows stay where they are, and any menu open on one of them stays open.
    for (const el of root.querySelectorAll<HTMLElement>('.open[data-app]')) {
      const time = week?.get(catalogKey(el.dataset.app!));
      if (time) el.querySelector('.used')!.replaceChildren(dur(time));
    }
  }

  // ---------- changing ----------
  async function save(patch: Patch, done: () => string, next?: () => { label: string; run(): void } | undefined): Promise<void> {
    notice = null;
    if (picker) picker.notice = null;
    toast.hide();
    const id = visit, failed = await reg.save(patch);
    if (failed === undefined || id !== visit) return;
    // In the picker the row itself says what happened.
    if (picker) { picker.notice = failed; refreshFound(); return; }
    if (failed !== null) { notice = failed; render(); return; }
    // The first run shows its choices right where they are made.
    if (page !== 'consent') toast.say(done(), next?.());
  }

  function setMode(mode: Scope): void {
    if (reg.prefs!.mode === mode) return;
    if (mode === 'automatic' && reg.prefs!.granted) { openDialog(askWiden(reg.prefs!.paused)); return; }
    agreed = false;
    for (const b of root.querySelectorAll<HTMLElement>('button[data-mode]')) b.setAttribute('aria-pressed', String(b.dataset.mode === mode));
    const chosen = () => (reg.prefs ? tabs(state())[0]!.rows.length : 0);
    void save({ scope: { mode } }, () => (mode === 'automatic' ? '用到的都会记录' : chosen() ? `只记录选中的 ${chosen()} 个应用` : '还没选应用，现在什么都不记录'),
      () => (mode === 'automatic' || chosen() ? undefined : { label: '去选', run: () => go.apps('all') }));
  }

  // ---------- dialogs ----------
  function openDialog(el: HTMLDialogElement): void {
    dialog?.remove();
    dialog = el;
    // Escape, too, puts the question away without an answer.
    el.addEventListener('close', () => { if (dialog === el) closeDialog(); });
    root.append(el);
    el.showModal();
  }
  function closeDialog(): void {
    const el = dialog;
    dialog = null;
    if (picker) focusNext = picker.action === 'exclude' ? 'except' : 'add'; else if (el) focusNext = `mode:${reg.prefs?.mode}`;
    picker = null;
    el?.remove();
    if (el && page && reg.step === 'ready') render();
  }
  /** Focuses the first of `keys` that is there. */
  function redrawPicker(...keys: string[]): void {
    if (!picker || !dialog) return;
    const next = pickerDialog(picker, reg.scope);
    dialog.className = next.className;
    dialog.replaceChildren(...next.childNodes);
    const free = [...dialog.querySelectorAll<HTMLButtonElement>('[data-fk]:enabled')];
    for (const key of keys) { const el = free.find((e) => e.dataset.fk === key); if (el) { el.focus(); return; } }
  }
  /** Only the rows: someone may be typing in the search field. */
  function refreshFound(): void {
    const old = dialog?.querySelector('.found');
    if (!picker || !old) return;
    const fk = (old.contains(document.activeElement) && (document.activeElement as HTMLElement).dataset.fk) || null, next = found(picker, reg.scope);
    old.replaceWith(next);
    if (!fk) return;
    const free = [...next.querySelectorAll<HTMLButtonElement>('button:enabled')];
    (free.find((b) => b.dataset.fk === fk) ?? free.find((b) => Number(b.dataset.i) > Number(fk.slice(7))) ?? dialog!.querySelector<HTMLElement>('[data-fk=close-picker]'))?.focus();
  }
  function pick(action: Picker['action']): void {
    if (action === 'select' && reg.prefs!.mode !== 'selected') return;
    agreed = false;
    picker = { action, source: null, results: [], query: '', pending: false, error: null, notice: null };
    openDialog(pickerDialog(picker, reg.scope));
  }
  /** Local lists are read when their source is asked for, never before. */
  async function look(source: Source): Promise<void> {
    const p = picker, id = visit;
    if (!p || !ref || p.pending) return;
    Object.assign(p, { source, results: [], query: '', error: null, notice: null, pending: true });
    redrawPicker('close-picker');
    try {
      const raw = source === 'file' ? await t.pickApp(ref) : await t.listApps(source, ref);
      if (source === 'file' && !raw) p.error = '没有选中能认出来的 .exe。';
      else p.results = choices(source === 'file' ? [raw] : raw);
    } catch { p.error = '没读到应用名单，再试一次。'; }
    if (id !== visit || picker !== p) return;
    p.pending = false;
    redrawPicker('search', source);
  }
  function choose(i: number): void {
    const p = picker, a = p?.results[i];
    if (!p || !a || p.pending || !reg.scope || reg.scope.option(a, p.action).disabled) return;
    const known: Choice | undefined = reg.scope.saved(a), action: PolicyAction = p.action;
    void save({ change: known ? { action, id: known.id, exe: known.exe } : { action, id: a.id, exe: a.exe, name: a.name } }, () => `${safeText(a.name, 24)}加好了`);
  }

  // ---------- events ----------
  function onClick(e: Event): void {
    const el = (e.target as Element).closest<HTMLButtonElement>('button');
    if (!el || el.disabled || !page) return;
    if (el.dataset.app !== undefined && el.matches('.open')) { go.app(el.dataset.app); return; }
    const cmd = el.dataset.dact;
    if (cmd === 'reload-settings') { notice = null; void reg.load(); return; }
    if (cmd === 'close-picker' || cmd === 'cancel-expand') { closeDialog(); return; }
    if (cmd === 'source') { void look(el.dataset.source as Source); return; }
    if (cmd === 'see') { go.apps(el.dataset.tab as Tab); return; }
    if (cmd === 'tab') { turn(el.dataset.tab!); return; }
    if (cmd === 'more') {
      const n = root.querySelectorAll('#list li').length;
      limit += PAGE;
      refreshList();
      root.querySelector<HTMLElement>(`#list li:nth-child(${n + 1}) button`)?.focus({ preventScroll: true });
      return;
    }
    if (cmd === 'copy-version') {
      const clip = typeof navigator !== 'undefined' ? navigator.clipboard : undefined;
      if (clip && typeof clip.writeText === 'function') {
        void clip.writeText(versionCopyText(aboutInfo)).then(
          () => toast.say('已复制版本信息'),
          () => toast.say('没复制上，再试一次'),
        );
      }
      return;
    }
    if (cmd === 'open-data-dir') {
      if (canOpenDataDir) {
        void t.openDataDir!().then(
          (ok) => { if (!ok) toast.say('没打开数据目录'); },
          () => toast.say('没打开数据目录'),
        );
      }
      return;
    }
    if (cmd === 'open-link') {
      const key = el.dataset.link;
      if (canOpenLink && (key === 'repo' || key === 'releases')) {
        void t.openLink!(key).then(
          (ok) => { if (!ok) toast.say('没打开链接'); },
          () => toast.say('没打开链接'),
        );
      }
      return;
    }
    if (!ready()) return;
    switch (cmd) {
      case 'mode': setMode(el.dataset.mode as Scope); break;
      case 'except': pick('exclude'); break;
      case 'add': pick('select'); break;
      case 'choose': choose(Number(el.dataset.i)); break;
      case 'accept': {
        const paused = reg.prefs!.paused;
        closeDialog();
        void save({ scope: { mode: 'automatic', accept: ConsentTextVersion } }, () => (paused ? '改好了，现在还暂停着' : '用到的都会记录'));
        break;
      }
      case 'apply-autostart': { const on = reg.prefs!.autostart; void save({ autostart: on }, () => (on ? '启动项打开了' : '启动项关掉了')); break; }
      case 'grant': if (agreed && canStart(reg.prefs!)) { agreed = false; notice = null; const id = visit; void reg.grant().then((why) => { if (why !== undefined && id === visit && page === 'consent') { notice = why ?? '核对一下现在是不是在记录。'; render(); } }); } break;
    }
  }

  function onChange(e: Event): void {
    const el = e.target as HTMLInputElement, cmd = el.dataset.dact;
    if (!page || !ready()) return;
    if (cmd === 'mode') setMode(el.value as Scope);
    if (cmd === 'agree') { agreed = el.checked; render(); }
    if (cmd === 'autostart') { const on = el.checked; void save({ autostart: on }, () => (on ? '登录 Windows 后会自动启动' : '不会自动启动了')); }
  }

  function onInput(e: Event): void {
    const el = e.target as HTMLInputElement;
    if (el.dataset.dact !== 'search') return;
    // The field itself stays: an input method may still be composing in it.
    if (picker && dialog?.contains(el)) { picker.query = el.value; refreshFound(); return; }
    query = el.value;
    limit = PAGE;
    refreshList();
  }

  function onKey(e: KeyboardEvent): void {
    // Escape empties the field first, as search fields do.
    const el = e.target as HTMLInputElement;
    if (e.key === 'Escape' && !e.isComposing && el.dataset.dact === 'search' && el.value && !dialog) { e.preventDefault(); el.value = query = ''; limit = PAGE; refreshList(); }
  }

  const life = new AbortController(), on = { signal: life.signal };
  root.addEventListener('click', onClick, on);
  root.addEventListener('change', onChange, on);
  root.addEventListener('input', onInput, on);
  root.addEventListener('keydown', onKey, on);
  const offReg = reg.listen(() => {
    if (!page) return;
    // A picker stays open over its own changes; what its rows may do follows the copy.
    if (reg.step !== 'error') refreshFound();
    refresh();
  });
  const offBook = book.listen((name, src) => { if (name && src && page === 'apps') dress(root, name, src); });

  /** Remembers how 应用 is left, and puts the page away. */
  function hide(): void {
    if (!page) return;
    const el = main();
    if (page === 'apps' && el && !el.dataset.wait) places.set(at, { tab, query, limit, order, scroll: scroller(el).scrollTop, focus: focused() });
    clearTimeout(later);
    visit++;
    page = ref = null;
    agreed = patient = false;
    notice = focusNext = null;
    const open = dialog;
    dialog = picker = null;
    open?.remove();
    root.replaceChildren();
  }

  return {
    /** `nav`: the history entry it is shown for; one seen before is shown as it was left. */
    show(next: OwnPage, conn: Ref, nav = 0, first: Tab = 'all'): void {
      if (next === page && nav === at) { if (drawn !== basis()) refresh(); return; }
      hide();
      page = next;
      at = nav;
      ref = { generation: conn.generation, epoch: conn.epoch };
      ({ tab, query, limit, order, focus: focusNext, scroll } = places.get(nav) ?? { ...FRESH, tab: first });
      reg.ensure();
      if (next === 'settings') ensureAbout();
      render();
      if (next !== 'apps') return;
      const id = visit;
      void readWeek();
      window.setTimeout(() => { if (id === visit && !order) { patient = true; refresh(); } }, PATIENCE);
    },
    /** It was asked for again: the whole of it, from the top. */
    top(): void {
      if (page === 'apps') { ({ tab, query, limit, order } = FRESH); }
      scroll = 0;
      render();
    },
    /** There is a category to be looked at, where there is a list of them. */
    turn(id: string): void { if (page === 'apps') turn(id, 'fill'); },
    /** The recorded apps that are not in a category, those in none first, the most used first. */
    others(id: string): string[] {
      if (!reg.prefs || !reg.scope) return [];
      const rows = tabs(state())[0]!.rows.map((x) => x.a).filter((a) => a.category !== id);
      return [...rows.filter((a) => a.category === NONE), ...rows.filter((a) => a.category !== NONE)].map((a) => a.name);
    },
    /** Some of the days changed; all of them when an app got another name. */
    changed(days: readonly string[] | 'all'): void {
      if (page === 'apps' && order && (days === 'all' || (Date.now() - read > AGAIN && dates(addDays(today(), -6), today()).some((x) => days.includes(x))))) void readWeek();
    },
    /** Another background answers: what was read of the last one is gone. */
    reset(): void { hide(); week = null; },
    get shown(): string { return page ? (reg.step === 'error' ? 'settings-error' : reg.step === 'ready' ? page : 'settings-loading') : ''; },
    hide,
    destroy(): void { hide(); life.abort(); offReg(); offBook(); },
  };
}
