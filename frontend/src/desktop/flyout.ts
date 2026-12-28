// The tray panel: today at a glance, the pause, and the way to the window. Its
// figures are the window's own: the same calls, the same sums, the same curve.
// What has not changed is not drawn again.

import { createRecorder, type Recorder } from '../capture.ts';
import { parseSnapshot, type Usage } from '../data/contract.ts';
import { hoursOfDay } from '../data/habit.ts';
import { buildDay, emptySnapshot } from '../data/model.ts';
import type { PauseFor } from '../data/source.ts';
import { dayName } from '../i18n/date.ts';
import { onLanguage } from '../i18n/lang.ts';
import { both, words } from '../i18n/words.ts';
import { daySum } from '../data/sums.ts';
import { safeText } from '../data/text.ts';
import { localDate } from '../data/time.ts';
import { runs, valueAt } from '../ui/curve.ts';
import { css, draw, h, pct } from '../ui/dom.ts';
import { big, dur } from '../ui/format.ts';
import { fade, GROUND, height, HIGH, hill } from '../ui/hills.ts';
import { hourScale } from '../ui/hours.ts';
import { icon } from '../ui/icons.ts';
import type { Sky } from '../ui/light.ts';
import { pausedText, pauseMenu } from '../ui/pause.ts';
import { tile } from '../ui/tile.ts';
import { createToast } from '../ui/toast.ts';
import { createBook } from './book.ts';
import { BETWEEN, dateIn, Desktop, type ConnInfo, type Status, type Transport } from './host.ts';
import { createNames } from './names.ts';
import { MOUNTED, phaseTitle } from './panel.ts';
import { Registry } from './registry.ts';

const texts = words({
  mostUsed: both('用得最多的应用', 'Most used apps'),
  notYet: both('还没连上后台', 'Not connected yet'),
  failed: both('没读出来', 'Couldn’t load'),
  reading: both('正在读取', 'Loading…'),
  notStarted: both('还没开始记录', 'Recording hasn’t started'),
  retrying: both('正在重试', 'Retrying'),
  recording: both('正在记录', 'Recording'),
  nothing: both('今天还没有记录', 'Nothing recorded yet today'),
  resume: both('继续记录', 'Resume'),
  pause: both('暂停', 'Pause'),
  open: both('打开 OhMyTai', 'Open OhMyTai'),
  today: both('今天几点在用', 'Today by time of day'),
});

export interface FlyoutOptions {
  clock?: () => number;
  sky?: Sky;
}

/** The apps shown. */
const MOST = 4;
/** By then the panel shows itself, with its figures or without. */
const PATIENCE = 1200;
/** How often an open panel looks at the clock: for the next day, and for the mark of the present. */
const TICK = 30000;

interface Today { date: string; total: number; hours: number[]; apps: Usage[]; now: number }

export async function startFlyout(root: HTMLElement, t: Transport, opts: FlyoutOptions = {}): Promise<{ destroy(): void }> {
  const clock = opts.clock ?? (() => Date.now()), win = t.panel;
  const d = new Desktop(t, { clock, onSyncError: () => { syncError = true; render(); } });
  const reg = new Registry(d), names = createNames(d, reg), book = createBook(d, reg, names);
  const toast = createToast();

  const said = h('span'), date = h('span'), state = h('div', { class: 'st' }, h('b', { role: 'status' }, h('i', { class: 'dot', 'aria-hidden': 'true' }), said), date);
  const word = h('p', { class: 'word', role: 'status' }), sum = h('div', { class: 'sum' }), chart = h('div', { class: 'chart' });
  const list = h('ul', { class: 'apps', 'aria-label': texts.mostUsed });
  const foot = h('div', { class: 'foot' }), menu = pauseMenu('pause-for');
  const main = h('main', { class: 'fly' }, h('div', { class: 'in' }, state, word, sum, chart, list), foot, menu);
  root.replaceChildren(draw('svg', { class: 'fades', 'aria-hidden': 'true' }, draw('defs', {}, fade('hill-day'))), main, toast.el);

  let conn: ConnInfo | null = null, today: Today | 'failed' | null = null, rec: Recorder | null = null;
  let syncError = false, destroyed = false, open = false, keys = false, drawable = false, readied = false, tall = 0;
  let reading = false, again = false, lastCapture = '';

  /** What `key` stands for is drawn once. */
  let drawn = new WeakMap<HTMLElement, string>();
  function part(el: HTMLElement, key: string, build: () => (Node | string)[]): void {
    if (drawn.get(el) === key) return;
    drawn.set(el, key);
    el.replaceChildren(...build());
  }

  /** What stands in place of the figures; null while there are figures to show. */
  function instead(s: Status | null): string | null {
    if (conn && conn.state !== 'connected') return texts.notYet;
    if (syncError) return texts.failed;
    if (!conn || !s || !d.ready) return texts.reading;
    if (s.phase === 'consent_needed') return texts.notStarted;
    if (!MOUNTED.has(s.phase)) return s.phase === 'starting' || BETWEEN.has(s.phase) ? texts.reading : phaseTitle(s.phase);
    if (today === null) return texts.reading;
    if (today === 'failed') return texts.failed;
    return null;
  }

  function render(): void {
    if (destroyed) return;
    const s = d.status, other = instead(s);
    const live = !!conn && conn.state === 'connected' && d.ready && !!s && MOUNTED.has(s.phase);
    const view = live ? rec?.view ?? 'loading' : 'off';
    state.hidden = !live;
    if (live) {
      const paused = view === 'paused';
      main.dataset.state = view;
      const text = paused ? pausedText(rec?.resumes ?? '') : s!.phase === 'source_retry' ? texts.retrying : texts.recording;
      if (said.textContent !== text) said.textContent = text;
      const told = today && today !== 'failed' ? dayName(today.date, today.date) : '';
      if (date.textContent !== told) date.textContent = told;
    }
    const figures = other === null ? today as Today : null, some = !!figures && figures.total > 0;
    const line = other ?? (some ? '' : texts.nothing);
    word.hidden = line === '';
    if (word.textContent !== line) word.textContent = line;
    sum.hidden = chart.hidden = list.hidden = !some;
    if (some) figuresOf(figures!);

    // The pause, and the way to the window.
    const pause = view === 'recording' ? 'pause' : view === 'paused' ? 'resume' : '';
    const busy = rec?.busy === true;
    part(foot, `${pause}/${busy}`, () => {
      const held = foot.contains(document.activeElement) ? (document.activeElement as HTMLElement).dataset.fk : undefined;
      queueMicrotask(() => { if (held) foot.querySelector<HTMLElement>(`[data-fk="${held}"]`)?.focus({ preventScroll: true }); });
      return [
        ...(pause ? [h('button', {
          class: `btn${pause === 'resume' ? ' solid' : ''}`, type: 'button', 'data-act': pause, 'data-fk': 'pause', popovertarget: pause === 'pause' && !busy ? 'pause-for' : null,
          'aria-busy': busy ? 'true' : null, 'aria-disabled': busy ? 'true' : null,
        }, icon(pause === 'resume' ? 'play' : 'pause'), pause === 'resume' ? texts.resume : texts.pause)] : []),
        h('button', { class: 'btn', type: 'button', 'data-act': 'open', 'data-fk': 'open' }, texts.open),
      ];
    });
    report();
  }

  function figuresOf(now: Today): void {
    part(sum, String(now.total), () => [big(now.total)]);
    part(chart, `${now.date}/${now.hours.join()}/${now.now.toFixed(1)}`, () => {
      const svg = hill(now.hours, 'hill-day');
      // Nothing is drawn of hours that have not come.
      svg.append(draw('clipPath', { id: 'till' }, draw('rect', { x: 0, y: -4, width: now.now, height: HIGH + 8 })));
      for (const p of svg.querySelectorAll('path')) p.setAttribute('clip-path', 'url(#till)');
      const at = runs(now.hours).map((r) => valueAt(r.map(([hour, sec]) => [hour, GROUND - height(sec)] as const), now.now)).find((y) => y !== null) ?? GROUND;
      return [h('div', { class: 'plot', role: 'img', 'aria-label': texts.today }, svg,
        css(h('i', { class: 'here', 'aria-hidden': 'true' }), { left: pct(now.now / 24), bottom: pct((HIGH - at) / HIGH) })), hourScale()];
    });
    rows(now.apps);
    book.want(now.apps.map((a) => a.name));
  }

  /** A row for each app, by its name: rows that stay are moved, never made anew. */
  function rows(apps: Usage[]): void {
    const had = new Map([...list.children].map((li) => [(li as HTMLElement).dataset.name!, li as HTMLElement]));
    const most = apps[0]?.seconds ?? 0;
    apps.forEach((a, i) => {
      const row = had.get(a.name) ?? h('li', { 'data-name': a.name }, h('span'), h('span', { title: safeText(a.name) }, safeText(a.name)), h('em'), h('div', { class: 't' }, h('i')));
      if (list.children[i] !== row) list.insertBefore(row, list.children[i] ?? null);
      // The picture may arrive, or go, after the row.
      const src = book.icon(a.name), picture = src ?? '';
      if (drawn.get(row) !== picture) {
        drawn.set(row, picture);
        row.firstElementChild!.replaceWith(tile(a.name, 'app', src));
      }
      part(row.querySelector('em')!, String(a.seconds), () => [dur(a.seconds)]);
      css(row.querySelector<HTMLElement>('.t > i')!, { width: pct(most ? a.seconds / most : 0) });
    });
    while (list.children.length > apps.length) list.lastElementChild!.remove();
  }

  /** The window is as high as the page. Said once there is something to see. */
  function report(): void {
    if (!drawable) return;
    const next = Math.ceil(main.getBoundingClientRect().height);
    if (next === tall || !next) return;
    tall = next;
    win?.drawn(next);
    if (!readied && d.ready) {
      readied = true;
      void d.call('ui.ready').catch(() => {});
    }
  }
  function show(): void {
    if (instead(d.status) !== texts.reading) drawable = true;
    render();
  }

  async function read(): Promise<void> {
    if (!d.ready || !d.status || !MOUNTED.has(d.status.phase)) return;
    if (reading) { again = true; return; }
    reading = true;
    const life = d.signal;
    do {
      again = false;
      try {
        const day = d.source().today!(clock()), raw = await d.readDay(day, life);
        const model = buildDay(raw === null ? emptySnapshot(day) : parseSnapshot(raw, day, { v2: true }), Math.floor(clock() / 1000));
        const all = daySum(model);
        today = { date: day, total: all.total, hours: hoursOfDay(all, null), apps: model.snapshot.appsRanking.slice(0, MOST), now: model.now ? model.now.wall / 3600 : 24 };
      } catch {
        // Figures of the same day that were read stay; a change brings the next try.
        if (today === null || today === 'failed' || today.date !== dayNow()) today = life === d.signal && !life?.aborted ? 'failed' : null;
      }
    } while (again && life === d.signal);
    reading = false;
    show();
  }
  const dayNow = (): string => { try { return dateIn(d.table, clock()); } catch { return localDate(clock()); } };

  function follow(): void {
    const s = d.status;
    reg.follow();
    // Not while the first reads are under way: a read begun then is dropped, and
    // the settings, by which the pictures are asked for, never come.
    if (d.ready && s && MOUNTED.has(s.phase)) reg.ensure();
    // A pause from the tray or the window: the state is read again.
    const capture = `${s?.phase}/${s?.paused}/${s?.captureRev}/${s?.resumes ?? ''}`;
    if (rec && s && MOUNTED.has(s.phase) && capture !== lastCapture) {
      lastCapture = capture;
      void rec.read();
    }
  }

  async function connection(c: ConnInfo): Promise<void> {
    if (destroyed || conn?.state === 'exiting') return;
    if (conn && c.generation > 0 && (c.generation < conn.generation || (c.generation === conn.generation && c.state === conn.state))) return;
    conn = c;
    rec?.stop();
    rec = null;
    lastCapture = '';
    if (c.state !== 'connected') {
      d.disconnect();
      reg.reset();
      drawable = true;
      render();
      return;
    }
    reg.reset();
    syncError = false;
    today = null;
    const pending = d.resync(c.generation ? c : undefined), life = d.signal;
    render();
    try { await pending; } catch {
      if (life === d.signal) { syncError = true; show(); }
      return;
    }
    if (life !== d.signal || destroyed) return;
    rec = createRecorder(d.source().capture, 'loading', render, (text) => toast.say(text), () => {});
    follow();
    void read();
    show();
  }

  function onView(v: { open: boolean; keyboard: boolean }): void {
    open = v.open;
    if (menu.matches(':popover-open')) menu.hidePopover();
    if (!open) { toast.hide(); return; }
    keys = v.keyboard;
    // The colours may have been changed in the window since.
    void t.savedLook?.().then((kept) => { if (kept && !destroyed) opts.sky?.wear(kept); }).catch(() => {});
    main.classList.remove('opening');
    void main.offsetWidth;
    main.classList.add('opening');
    void rec?.read();
    void read();
    if (keys) foot.querySelector<HTMLElement>('button')?.focus();
    else (document.activeElement as HTMLElement | null)?.blur?.();
  }

  function onClick(e: Event): void {
    const b = (e.target as Element).closest<HTMLButtonElement>('button[data-act]');
    if (!b || b.getAttribute('aria-disabled') === 'true') return;
    switch (b.dataset.act) {
      case 'open': win?.main(); break;
      case 'resume': void rec?.toggle(); break;
      case 'pause-for': menu.hidePopover(); void rec?.toggle((b.dataset.for || undefined) as PauseFor | undefined); break;
      // 暂停 itself only opens the choices.
    }
  }
  function onKey(e: KeyboardEvent): void {
    if (e.key === 'Escape') {
      // The choices close first, by themselves.
      if (!menu.matches(':popover-open')) { e.preventDefault(); win?.close(); }
    } else if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && menu.matches(':popover-open')) {
      e.preventDefault();
      const all = [...menu.querySelectorAll<HTMLButtonElement>('button')], at = all.indexOf(document.activeElement as HTMLButtonElement);
      all[(at + (e.key === 'ArrowDown' ? 1 : all.length - 1)) % all.length]?.focus();
    }
  }

  const life = new AbortController(), on = { signal: life.signal };
  root.addEventListener('click', onClick, on);
  document.addEventListener('keydown', onKey, on);
  // All of it is drawn anew in the other language; the status that brought it draws.
  const unworded = onLanguage(() => {
    drawn = new WeakMap();
    menu.replaceChildren(...pauseMenu('pause-for').childNodes);
    toast.hide();
    names.reset();
    list.setAttribute('aria-label', texts.mostUsed);
  });
  const offStatus = d.onStatus(() => {
    const was = today === null;
    follow();
    if (was) void read();
    show();
  });
  const offDays = d.source().changes!((dates) => { if (dates === 'all' || dates.includes(dayNow())) void read(); });
  const offBook = book.listen(() => render());
  const offConn = t.onConn((c) => { void connection(c); });
  const offView = win?.onView(onView);
  // The height also changes without anything being drawn: a font that arrives.
  const sized = new ResizeObserver(() => report());
  sized.observe(main);
  const patience = window.setTimeout(() => { drawable = true; render(); }, PATIENCE);
  const tick = window.setInterval(() => { if (open) void read(); }, TICK);
  show();
  try { await connection(await t.connection()); } catch { syncError = true; show(); }

  return {
    destroy() {
      destroyed = true;
      life.abort();
      sized.disconnect();
      clearTimeout(patience);
      clearInterval(tick);
      offStatus();
      unworded();
      offDays();
      offBook();
      offConn?.();
      offView?.();
      rec?.stop();
      book.stop();
      toast.hide();
      d.destroy();
      root.replaceChildren();
    },
  };
}
