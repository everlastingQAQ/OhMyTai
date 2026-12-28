// Desktop shell: one bar for every page, lines about the background under it,
// and below them the page its phase allows: 概览 and the pages of single apps
// (app.ts), 应用 and 设置 (pages.ts), or a message. Transport is injected so
// the browser tests drive it with a fake; main.ts passes the Wails binding.

import { createMemory, mount, type AppHandle } from '../app.ts';
import { createRecorder, type Recorder } from '../capture.ts';
import type { PauseFor } from '../data/source.ts';
import { language, onLanguage } from '../i18n/lang.ts';
import { both, words } from '../i18n/words.ts';
import { localDate } from '../data/time.ts';
import { h } from '../ui/dom.ts';
import type { Sky } from '../ui/light.ts';
import { createToast } from '../ui/toast.ts';
import { drawBar, type Tab } from '../ui/topbar.ts';
import { amend, entry, push, settled } from '../ui/trail.ts';
import type { Tab as AppsTab } from './apps-view.ts';
import { createBook } from './book.ts';
import { createSiteIcons } from './site-icons.ts';
import { createDeeds } from './deeds.ts';
import { createEditDeeds } from './edit-deeds.ts';
import { createEdits } from './edits.ts';
import { BETWEEN, dateIn, Desktop, type ConnInfo, type Status, type Transport } from './host.ts';
import { createLooks, keeper } from './looks.ts';
import { createNames } from './names.ts';
import { createPages } from './pages.ts';
import { bannerRows, banners, message, MOUNTED, SETTINGS, statusPage, type Banner } from './panel.ts';
import { Registry } from './registry.ts';

export interface DesktopOptions {
  clock?: () => number;
  refreshMs?: number;
  /** The light the window lies in, which 设置 can change. */
  sky?: Sky;
}

export interface DesktopHandle {
  readonly desktop: Desktop;
  /** What is shown: 'page', 'apps', 'settings', 'consent' or the phase of the status page. */
  shown(): string;
  destroy(): void;
}

const said = words({
  notSaved: both('没存住，再试一次', 'Couldn’t save that. Try again'),
  restored: both('恢复好了', 'Backup restored'),
  // These three end a sentence of deeds.ts.
  onStart: both('开始以后', 'once you start'),
  onResume: both('继续以后', 'once you resume'),
  fromNow: both('现在起', 'from now on'),
  noSync: both('没能和后台对上', 'Couldn’t sync with OhMyTai'),
  retry: both('重试', 'Try again'),
  connecting: both('正在连接…', 'Connecting…'),
  stillThere: both('没关掉，再点一次试试', 'That didn’t close. Click again'),
  lost: both('连接断开了', 'Connection lost'),
  notYet: both('还没连上后台', 'Not connected yet'),
});

/** New settings that take longer than this to apply get a word about it. */
const BLINK = 700;
/** Rules that could not be read are asked for again after this long. */
const AGAIN = 3000;

/** Which kind of page the present history entry is for. */
const place = (): 'day' | 'apps' | 'settings' => { const p = entry()?.ohmytai; return p === 'apps' || p === 'settings' ? p : 'day'; };

export async function startDesktop(root: HTMLElement, t: Transport, opts: DesktopOptions = {}): Promise<DesktopHandle> {
  const clock = opts.clock ?? (() => Date.now());
  const bar = h('header', { class: 'top' }), notes = h('div', { class: 'notes', role: 'status', 'aria-live': 'polite' });
  // One of the two boxes is in `content`, or a message.
  const content = h('div', { class: 'host' }), dayBox = h('div', { class: 'host' }), ownBox = h('div', { class: 'host' });
  const toast = createToast();
  root.replaceChildren(bar, notes, content, toast.el);

  const d = new Desktop(t, { clock, onSyncError: () => { syncError = true; render(); } });
  // Before anything that words itself again on this: what is on show was worded
  // in the other language, and the list of names holds some the background made.
  const unworded = onLanguage(() => {
    toast.hide();
    lastLines = '';
    bar.dataset.is = '';
    names.reset();
    amend('lang', language());
  });
  const reg = new Registry(d), names = createNames(d, reg), book = createBook(d, reg, names), memory = createMemory(), sites = createSiteIcons(d);
  const today = () => { try { return dateIn(d.table, clock()); } catch { return localDate(clock()); } };
  const looks = opts.sky ? createLooks(opts.sky, keeper(t, () => toast.say(said.notSaved))) : null;
  const restored = () => {
    void t.savedLook?.().then((kept) => { if (kept && !destroyed) looks?.wear(kept); }).catch(() => {});
    // 设置 says so itself; elsewhere the page has changed under the question.
    if (view !== 'settings') toast.say(said.restored);
  };
  const pages = createPages(ownBox, d, t, reg, book, names, today, toast, { app: openApp, apps: (tab) => openOwn('apps', tab), restored }, looks?.el ?? null, root);
  const deeds = createDeeds(content, book, toast, {
    renamed: (from, to) => app?.renamed(from, to),
    // Its page has nothing more to do; where it was opened from the time it had is still there.
    off: (name) => { if (view === 'day' && app?.state.app === `app:${name}`) app.back(); },
    when: () => (d.status?.phase === 'consent_needed' ? said.onStart : d.status?.paused ? said.onResume : said.fromNow),
    category: (id) => pages.turn(id),
    others: (id) => pages.others(id),
    read: async () => { await names.want(Infinity); return names.counted; },
  });
  const edits = createEdits(d);
  const editDeeds = createEditDeeds(content, { edits, book, names, toast, aim: (keys) => app?.aim(keys) });

  let conn: ConnInfo | null = null;
  let app: AppHandle | null = null;
  let view = place();
  /** Where the page of an app was opened from, for the bar. */
  let under: Tab = 'time';
  let shown = '';
  let destroyed = false;
  let syncError = false;
  let lastCapture = '';
  let lastLines = '';
  let shownLines: Banner[] = [];
  const dismissing = new Set<string>();
  /** Runs while settings are being applied; negative once that takes long. */
  let blink = 0;
  let rec: Recorder | null = null;
  /** The day pages have no button for reading the rules again. */
  let again = 0;
  const offReg = reg.listen(() => {
    clearTimeout(again);
    if (reg.step === 'error' && app && view === 'day') again = window.setTimeout(() => { if (app && live()) void reg.load(); }, AGAIN);
  });
  const live = (life = d.signal) => !destroyed && !!life && !life.aborted && life === d.signal;
  const canEdit = () => live() && d.ready;
  /** 应用 and 设置 can be seen now. */
  const canOpen = () => canEdit() && SETTINGS.has(d.status?.phase ?? '');
  const canDay = () => d.ready && !!d.table && MOUNTED.has(d.status?.phase ?? '');

  // ---------- the bar ----------
  /** `tab`: none where there is nothing to go to. */
  function top(tab: Tab | null = view === 'day' ? under : view): void {
    const phase = d.status?.phase ?? '', on = conn?.state === 'connected' && !syncError;
    // What the button shows is right again before anyone could read another word there.
    if (!(rec && on && blink > 0)) {
      if (!on || !d.ready || !MOUNTED.has(phase)) dropRec();
      else if (!rec) { rec = createRecorder(d.source().capture, 'loading', top, toast.say); void rec.read(); }
    }
    drawBar(bar, tab, canOpen(), rec ?? { view: !on ? 'error' : !d.ready || phase === 'starting' || BETWEEN.has(phase) ? 'loading' : 'off', busy: false });
  }
  function dropRec(): void { rec?.stop(); rec = null; }

  // ---------- pages ----------
  function put(box: HTMLElement): void { if (content.firstChild !== box) content.replaceChildren(box); }

  /** The day pages, made when they are first needed. */
  function day(): AppHandle {
    return app ??= mount(dayBox, {
      source: d.source(), book, sites, edits, memory, onPage: (from) => { under = from; top(); },
      ...(opts.clock ? { clock: opts.clock } : {}), ...(opts.refreshMs !== undefined ? { refreshMs: opts.refreshMs } : {}),
    });
  }
  /** Shows one of the day pages; `open` says which. */
  function toDay(open: (a: AppHandle) => void): void {
    deeds.close();
    editDeeds.close();
    pages.hide();
    view = 'day';
    put(dayBox);
    reg.ensure();
    open(day());
    shown = 'page';
  }
  function toOwn(next: 'apps' | 'settings', first?: AppsTab): void {
    if (view !== next) deeds.close();
    editDeeds.close();
    app?.sleep();
    view = next;
    put(ownBox);
    top();
    pages.show(next, conn!, entry()?.nav, first);
  }

  function openOwn(next: 'apps' | 'settings', first?: AppsTab): void {
    if (!canOpen()) return;
    if (view === next) { pages.top(); return; }
    app?.sleep();
    push(next, `#/${next}`);
    toOwn(next, first);
    render();
  }
  function openApp(name: string): void { if (canDay()) { toDay((a) => a.open(name)); render(); } }
  function openTime(): void {
    if (canDay()) { if (view === 'day' && app) app.home(); else toDay((a) => a.home()); }
    else if (view !== 'day') { push('time', ''); view = 'day'; }
    render();
  }

  function unmount(): void {
    deeds.close();
    editDeeds.close();
    app?.destroy();
    app = null;
  }

  async function retry(): Promise<void> {
    const s = d.status;
    if (!s || !canEdit()) return;
    const life = d.signal;
    try { await d.call('phase.retry', { statusRev: s.statusRev }); } catch {
      if (live(life)) await d.refreshStatus().catch(() => null);
    }
  }

  /** The page stays as it is while the background applies new settings. */
  function applying(): boolean {
    const on = conn?.state === 'connected' && !syncError && BETWEEN.has(d.status?.phase ?? '') && !!(app || pages.shown);
    if (!on) { clearTimeout(blink); blink = 0; } else if (!blink) blink = window.setTimeout(() => { blink = -1; lastCapture = ''; render(); }, BLINK);
    return on;
  }

  function render(): void {
    if (destroyed) return;
    const s = d.status, still = applying();
    if (still && blink > 0) return;
    // 设置 itself says what does not match there.
    const lines = banners(conn, s, d.unsavedPause, still).filter((b) => view !== 'settings' || b.action?.[0] !== 'settings');
    shownLines = lines;
    // Only rebuild when the lines change so clicks and keyboard focus survive frequent statuses.
    const linesKey = JSON.stringify(lines);
    if (linesKey !== lastLines) {
      const fk = notes.contains(document.activeElement) ? (document.activeElement as HTMLElement).dataset.fk : undefined;
      lastLines = linesKey;
      notes.replaceChildren(...bannerRows(lines));
      if (fk) notes.querySelector<HTMLButtonElement>(`[data-fk="${fk}"]`)?.focus({ preventScroll: true });
    }
    if (conn && conn.state !== 'connected') return;
    if (syncError || !s || (!d.ready && (MOUNTED.has(s.phase) || s.phase === 'consent_needed'))) {
      pages.hide();
      unmount();
      top(null);
      content.replaceChildren(syncError
        ? message(said.noSync, '', {}, h('div', { class: 'acts' }, h('button', { class: 'btn solid', 'data-dact': 'resync', 'data-fk': 'resync' }, said.retry)))
        : message(said.connecting, ''));
      shown = 'connecting';
      return;
    }
    if (s.phase === 'consent_needed' && conn) {
      unmount();
      put(ownBox);
      top(null);
      pages.show('consent', conn);
      return;
    }
    if (still && view === 'day') { top(); return; }
    if (view !== 'day' && SETTINGS.has(s.phase) && conn) { toOwn(view); return; }
    if (canDay()) {
      if (view === 'day' && app && content.firstChild === dayBox) top(); else toDay((a) => a.show());
      return;
    }
    view = 'day';
    under = 'time';
    pages.hide();
    unmount();
    top();
    const rescue = conn ? pages.rescue(!!s.restorable, conn) : null;
    // The page is drawn anew with each status: the keyboard stays where it was.
    const held = content.contains(document.activeElement) ? (document.activeElement as HTMLElement).dataset.fk : undefined;
    content.replaceChildren(statusPage(s, rescue));
    if (held) content.querySelector<HTMLElement>(`[data-fk="${held}"]`)?.focus({ preventScroll: true });
    shown = s.phase;
  }

  // ---------- lines from the background ----------
  function focusAfterDismiss(prevIds: string[], idx: number): void {
    const left = [...notes.querySelectorAll<HTMLButtonElement>('button[data-dismiss]:enabled')];
    const next = prevIds.slice(idx + 1).map((id) => left.find((btn) => btn.dataset.dismiss === id)).find(Boolean) ?? left[0]
      ?? bar.querySelector<HTMLElement>('nav [aria-current]') ?? bar.querySelector<HTMLElement>('button:enabled') ?? content.querySelector<HTMLElement>('button:enabled, input:enabled, select:enabled');
    next?.focus({ preventScroll: true });
  }

  async function dismiss(el: HTMLButtonElement): Promise<void> {
    const id = el.dataset.dismiss;
    const b = id ? shownLines.find((x) => x.id === id) : undefined;
    if (!id || !b?.dismiss || dismissing.has(id)) return;
    const prevIds = [...notes.querySelectorAll<HTMLButtonElement>('button[data-dismiss]')].map((x) => x.dataset.dismiss!);
    if (!canEdit()) { toast.say(said.stillThere); return; }
    const life = d.signal;
    const ac = new AbortController();
    const timer = window.setTimeout(() => ac.abort(), 2500);
    dismissing.add(id);
    try {
      await d.call('notice.dismiss', b.dismiss, ac.signal);
      if (!live(life)) return;
      await d.refreshStatus().catch(() => null);
      if (!live(life)) return;
      render();
      if (!shownLines.some((x) => x.id === id)) focusAfterDismiss(prevIds, prevIds.indexOf(id));
    } catch {
      if (live(life)) toast.say(said.stillThere);
    } finally {
      clearTimeout(timer);
      dismissing.delete(id);
    }
  }

  async function onClick(e: Event): Promise<void> {
    const el = (e.target as Element).closest<HTMLButtonElement>('button');
    if (!el || el.disabled) return;
    if (el.dataset.dismiss) { await dismiss(el); return; }
    const page = el.dataset.page as Tab | undefined;
    if (page) { if (page === 'time') openTime(); else openOwn(page); return; }
    // With `popovertarget` the button only opens the choices.
    if (el.dataset.act === 'pause') { if (!el.hasAttribute('popovertarget')) void rec?.toggle(); return; }
    if (el.dataset.act === 'pause-for') {
      el.closest<HTMLElement>('[popover]')?.hidePopover();
      void rec?.toggle((el.dataset.for || undefined) as PauseFor | undefined);
      return;
    }
    switch (el.dataset.dact) {
      case 'resync': await connect(); return;
      case 'reconnect': await t.reconnect(); return;
      case 'start': if (conn?.canStart) await t.startBackground({ generation: conn.generation, epoch: conn.epoch }); return;
      case 'retry': await retry(); return;
      case 'settings': openOwn('settings'); return;
    }
  }

  const life = new AbortController(), on = { signal: life.signal };
  root.addEventListener('click', (e) => settled(() => { if (!destroyed) void onClick(e); }), on);
  addEventListener('popstate', () => {
    if (conn?.state !== 'connected') { view = place(); return; }
    const next = place();
    if (next !== 'day' && canOpen()) toOwn(next); else if (canDay()) toDay((a) => a.show()); else view = 'day';
    render();
  }, on);

  // ---------- the background ----------
  const offStatus = d.onStatus((s: Status) => {
    render();
    edits.follow();
    reg.follow();
    // A pause from the tray or another window: the state is read again.
    const cap = `${s.phase}/${s.paused}/${s.captureRev}/${s.resumes ?? ''}`;
    if (cap !== lastCapture && !BETWEEN.has(s.phase)) { lastCapture = cap; void rec?.read(); }
  });
  async function connect(): Promise<void> {
    if (destroyed) return;
    let c: ConnInfo;
    const previous = conn;
    try { c = await t.connection(); } catch {
      if (!destroyed && conn === previous) { syncError = true; render(); }
      return;
    }
    if (conn === previous) await changeConnection(c, true);
  }

  async function changeConnection(c: ConnInfo, again = false): Promise<void> {
    if (destroyed) return;
    const prev = conn;
    if (prev?.state === 'exiting') return;
    if (prev && c.generation > 0) {
      if (c.generation < prev.generation) return;
      if (c.generation === prev.generation) {
        if (c.epoch !== prev.epoch) return;
        if (c.state === 'connected' && (!again || prev.state !== 'connected')) return;
        if (c.state === 'disconnected' && prev.state === 'mismatch') return;
      }
    }
    conn = c;
    if (c.state !== 'connected') {
      // Keep a visibly stale day, without handlers, retries or live controls.
      if (prev?.state === 'connected') {
        d.disconnect();
        const old = view === 'day' && app ? dayBox.querySelector('main')!.cloneNode(true) : null, own = pages.shown;
        pages.reset();
        unmount();
        reg.reset();
        if (old) content.replaceChildren(old);
        else if (own) { content.replaceChildren(message(said.lost, '')); shown = 'connecting'; }
      }
      if (!content.firstChild) content.replaceChildren(message(said.notYet, ''));
      top();
      content.setAttribute('inert', '');
      content.classList.add('stale');
      for (const el of root.querySelectorAll('.top button, .host :is(input, button, select)')) el.setAttribute('disabled', '');
      bar.dataset.is = '';
      render();
      return;
    }

    content.removeAttribute('inert');
    content.classList.remove('stale');
    pages.reset();
    unmount();
    reg.reset();
    edits.reset();
    dropRec();
    lastCapture = '';
    syncError = false;
    const pending = d.resync(c.generation ? c : undefined);
    const session = d.signal;
    render();
    try { await pending; } catch {
      if (live(session)) { syncError = true; render(); }
      return;
    }
    if (!live(session)) return;
    render();
    // The first status may have come before the session could be asked.
    edits.follow();
    requestAnimationFrame(() => {
      if (live(session)) void d.call('ui.ready').catch(() => {});
    });
  }
  const offConn = t.onConn((c) => { void changeConnection(c); });
  const renew = () => {
    const tb = d.table, now = clock();
    if (d.ready && tb && (now / 1000 < tb.validFrom || now / 1000 >= tb.validUntil - 12 * 3600)) {
      void d.refreshZone(now).catch(() => {});
    }
  };
  const zoneTimer = window.setInterval(renew, 60000);
  document.addEventListener('visibilitychange', renew, on);
  const offDays = d.source().changes!((dates) => pages.changed(dates));
  await connect();

  return {
    desktop: d,
    shown: () => pages.shown || shown,
    destroy() {
      destroyed = true;
      clearInterval(zoneTimer);
      clearTimeout(blink);
      clearTimeout(again);
      life.abort();
      offStatus();
      offConn?.();
      offDays();
      offReg();
      unworded();
      dropRec();
      unmount();
      deeds.destroy();
      editDeeds.destroy();
      pages.destroy();
      book.stop();
      sites.stop();
      toast.hide();
      d.destroy();
      root.replaceChildren();
    },
  };
}
