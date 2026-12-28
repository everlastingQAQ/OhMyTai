// 设置 › 网站: the switch for splitting a browser's time by website, and in
// short which browsers are connected. The row is a part of its own: it asks the
// background itself and keeps what it shows, while the page around it is drawn
// anew at times. The rest is said in a dialog (websites-dialog.ts), and what is
// left to do in a browser is the extension guide's to say.

import { onLanguage } from '../i18n/lang.ts';
import { h, type Child } from '../ui/dom.ts';
import { icon } from '../ui/icons.ts';
import { BROWSERS, createGuide, type GuideState } from './extension-guide.ts';
import { HostError } from './host.ts';
import { createSitesDialog } from './websites-dialog.ts';
import { notices, stateOf, t, type WebsitesView } from './websites-words.ts';

export function readWebsites(raw: unknown): WebsitesView | null {
  const v = raw as WebsitesView | null;
  return v && typeof v.rev === 'number' && typeof v.enabled === 'boolean' && typeof v.folder === 'string'
    && Array.isArray(v.browsers) && v.browsers.every((b) => b && typeof b.id === 'string' && typeof b.connected === 'boolean')
    && Array.isArray(v.omit) && v.omit.every((s) => typeof s === 'string') ? v : null;
}

/** A name with characters beyond ASCII is turned into the form the browser
 * knows it by; anything else is sent as typed. */
export function typedSite(typed: string): string {
  const s = typed.trim();
  if (!/[^\x00-\x7f]/.test(s)) return s;
  try { return new URL(s.includes('://') ? s : `http://${s}`).hostname; } catch { return s; }
}

export interface WebsitesDeps {
  call(method: 'websites.get' | 'websites.update', params: object): Promise<unknown>;
  /** Where the guide is put: it stays while the page is drawn anew. */
  root: HTMLElement;
  say(text: string): void;
  /** Whether sites are recorded has become known or changed. */
  changed(): void;
}

export interface WebsitesSection {
  /** A row of 设置's list; hidden while there is nothing to show. */
  readonly el: HTMLElement;
  /** Whether sites are recorded. */
  on(): boolean;
  /** A page that shows it has come up, or the background says it has changed. */
  sync(rev: number | undefined): void;
  /** Whether the settings may be changed now. */
  allow(yes: boolean): void;
  /** Another background answers: what was read of the last one is gone. */
  reset(): void;
  /** The page it is on is put away. */
  leave(): void;
}

/** What the guide for one browser is to know; null when it has nothing to lead to. */
function guided(v: WebsitesView, id: string): GuideState | null {
  const b = v.browsers.find((x) => x.id === id);
  return v.enabled && b ? { folder: v.folder, connected: b.connected, taken: b.taken === true } : null;
}

export function createWebsites(deps: WebsitesDeps): WebsitesSection {
  let view: WebsitesView | null = null, allowed = false, busy = false;
  /** The revision last asked for, and which answer is still wanted. */
  let asked: number | null = null, turn = 0;
  const el = h('li', { class: 'web', hidden: true });

  /** Gives the focus back to the row: to what opens the dialog, or to the switch. */
  const home = () => ['web:open', 'web:switch'].map((k) => el.querySelector<HTMLElement>(`[data-fk="${k}"]:not(:disabled)`)).find(Boolean)?.focus();
  const dialog = createSitesDialog({
    root: deps.root,
    // One dialog at a time: the guide takes the place of this one and hands it back.
    guide(id) {
      const now = view && guided(view, id);
      if (!now) return;
      dialog.close();
      guide.open(id, now);
    },
    keep: (site) => void change({ keep: site }),
    async omit(raw) {
      const site = typedSite(raw);
      return site ? change({ omit: site }) : false;
    },
    retry: () => retry(),
    left: home,
  });
  /** The dialog, over what the row shows now. */
  function show(focus?: string): void {
    if (!view?.enabled) { home(); return; }
    dialog.paint(view, allowed, busy);
    dialog.open(focus);
  }
  const guide = createGuide(deps.root, (id) => show(`web:guide:${id}`));
  /** The dialog or the guide was up when the connection was lost under it: the focus is still owed. */
  let owed = false;

  function take(next: WebsitesView): void {
    const was = view?.enabled;
    view = next;
    paint();
    const id = guide.id;
    if (id !== null) {
      const now = guided(next, id);
      if (now) guide.update(now); else { guide.close(); home(); }
    }
    if (was !== next.enabled) deps.changed();
  }

  function read(): void {
    const mine = ++turn;
    void deps.call('websites.get', {}).then(
      (raw) => { const next = readWebsites(raw); if (mine === turn && next) take(next); },
      // Not there on this system, or not now: the next change asks again.
      () => { if (mine === turn) asked = null; },
    );
  }

  async function change(params: object): Promise<boolean> {
    if (busy) return false;
    busy = true;
    dialog.say('');
    paint();
    const mine = ++turn;
    let done = false, shown = false;
    try {
      const next = readWebsites(await deps.call('websites.update', params));
      done = true;
      // The background's word that it has changed may come first and start a
      // read; the change is made all the same.
      if (mine === turn && next) { busy = false; take(next); shown = true; }
    } catch (e) {
      const text = e instanceof HostError && e.code === 'invalid' ? t.notDomain : t.failed;
      // Behind a dialog a line at the foot of the window would hardly be seen.
      if (dialog.isOpen) dialog.say(text); else deps.say(text);
    }
    busy = false;
    paint();
    if (!shown) read();
    return done;
  }
  const retry = () => { if (view) void change({ enabled: view.enabled }); };

  /** One browser, in as few words as tell it: what is connected needs only its dot. */
  const brief = (b: WebsitesView['browsers'][number]) => h('span', { class: `br${b.connected ? ' ok' : ''}` },
    h('i', { 'aria-hidden': 'true' }), BROWSERS[b.id]!.name, ' ', h('span', { class: b.connected ? 'unseen' : null }, stateOf(b)));

  function row(v: WebsitesView): HTMLElement {
    const name: Child = [h('span', null, t.websites), h('small', { id: 'web-short' }, t.short)];
    const readOnly = v.file === 'newer' || v.file === 'unread';
    return h('div', { class: 'web-row' },
      // Switched off, there is nothing more to see: the words then work the switch, as those of other rows do.
      v.enabled
        ? h('button', { class: 'web-open', type: 'button', 'data-web': 'open', 'data-fk': 'web:open', 'aria-haspopup': 'dialog' },
          h('span', { class: 'web-name' }, name),
          h('span', { class: 'web-state' }, v.browsers.filter((b) => BROWSERS[b.id]).map(brief)),
          h('span', { class: 'go' }, icon('right')))
        : h('label', { class: 'web-name', for: 'web-switch' }, name),
      h('input', { id: 'web-switch', class: 'switch', type: 'checkbox', role: 'switch', 'aria-label': t.websites, 'aria-describedby': 'web-short', 'data-web': 'switch', 'data-fk': 'web:switch', checked: v.enabled, disabled: !allowed || busy || readOnly }));
  }

  function paint(): void {
    const v = view;
    el.hidden = !v;
    // Switched off elsewhere, the dialog has nothing left to show.
    const lost = dialog.isOpen && !v?.enabled;
    if (lost) dialog.close();
    else if (dialog.isOpen) dialog.paint(v!, allowed, busy);
    if (!v) { el.replaceChildren(); return; }
    const held = el.contains(document.activeElement) ? (document.activeElement as HTMLElement).dataset.fk : undefined;
    el.replaceChildren(row(v), ...notices(v, allowed && !busy));
    if (held) el.querySelector<HTMLElement>(`[data-fk="${CSS.escape(held)}"]`)?.focus({ preventScroll: true });
    if (lost) home();
    // Not until the row is back and may be used; and not away from whatever was gone to meanwhile.
    if (owed && allowed && !busy && el.isConnected) {
      if (document.activeElement === null || document.activeElement === document.body) home();
      owed = false;
    }
  }

  el.addEventListener('change', (e) => {
    const box = e.target as HTMLInputElement;
    if (box.dataset.web === 'switch') void change({ enabled: box.checked });
  });
  el.addEventListener('click', (e) => {
    const b = (e.target as Element).closest<HTMLButtonElement>('button[data-web]');
    if (!b || b.disabled || !view) return;
    if (b.dataset.web === 'open') show();
    else if (b.dataset.web === 'retry') retry();
  });

  // The row and the dialog are built once; their words follow the language.
  onLanguage(() => paint());

  return {
    el,
    on: () => view?.enabled === true,
    sync(rev) {
      if (view && rev !== undefined && view.rev === rev) return;
      if (asked !== null && asked === (rev ?? 0)) return;
      asked = rev ?? 0;
      read();
    },
    allow(yes) {
      if (allowed === yes) return;
      allowed = yes;
      paint();
    },
    reset() {
      turn++;
      owed ||= guide.id !== null || dialog.isOpen;
      guide.close();
      dialog.close();
      view = null;
      asked = null;
      busy = false;
      dialog.clear();
      paint();
    },
    leave() {
      guide.close();
      dialog.close();
    },
  };
}
