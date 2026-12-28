// 设置 › 网站: the switch for splitting a browser's time by website, and which
// browsers are connected. The row is a part of its own: it asks the background
// itself and keeps what it shows, while the page around it is drawn anew at
// times. What is left to do in a browser is the extension guide's to say.

import { onLanguage } from '../i18n/lang.ts';
import { both, words } from '../i18n/words.ts';
import { h, type Child } from '../ui/dom.ts';
import { icon } from '../ui/icons.ts';
import { BROWSERS, createGuide, type GuideState } from './extension-guide.ts';
import { HostError } from './host.ts';

const t = words({
  omitted: both('不记的网站', 'Sites not recorded'),
  failed: both('没改成，再试一次', 'Couldn’t change it. Try again'),
  notDomain: both('这不是网站的域名', 'That isn’t a site’s domain'),
  connected: both('已连接', 'Connected'),
  taken: both('被别的程序占用了', 'In use by another program'),
  notConnected: both('没连上', 'Not connected'),
  install: both('装扩展', 'Install extension'),
  installIn: both((name: string) => `在 ${name} 里装扩展`, (name: string) => `Install the extension in ${name}`),
  recordAgain: both((site: string) => `重新记录 ${site}`, (site: string) => `Record ${site} again`),
  add: both('添加', 'Add'),
  websites: both('网站', 'Websites'),
  // What is recorded of a website: both languages say the same.
  only: both('只记域名和网站图标，不记网址和内容', 'Only domains and site icons are recorded, not web addresses or content'),
  newer: both('网站设置来自更新的版本', 'The website settings are from a newer version'),
  unreadable: both('网站设置读不出来', 'Couldn’t read the website settings'),
  reset: both('网站设置读不出来，“不记的网站”已经清空。原来的文件改了名，还留着。', 'Couldn’t read the website settings, so “Sites not recorded” was cleared. The old file was renamed and kept.'),
  notSetUp: both('没装好', 'Setup didn’t finish'),
  notTurnedOff: both('没关干净', 'Turning it off didn’t finish'),
  retry: both('再试一次', 'Try again'),
});

/** What websites.get and websites.update answer. */
export interface WebsitesView {
  rev: number;
  enabled: boolean;
  /** What became of the file of these settings, when it could not be used. */
  file?: string;
  /** The switch is on but the computer could not be set up. */
  failed?: boolean;
  folder: string;
  browsers: { id: string; connected: boolean; taken?: boolean }[];
  omit: string[];
}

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
  const typed = h('input', { type: 'text', 'data-fk': 'web:typed', 'aria-label': t.omitted, placeholder: 'example.com', maxlength: 2000, spellcheck: false, autocomplete: 'off' }) as HTMLInputElement;

  /** Gives the focus back to where the guide came from, or to the switch beside it. */
  const home = (id: string) => [`web:guide:${id}`, 'web:switch'].map((k) => el.querySelector<HTMLElement>(`[data-fk="${k}"]:not(:disabled)`)).find(Boolean)?.focus();
  const guide = createGuide(deps.root, home);
  /** The guide was about this browser when the connection was lost under it: the focus is still owed. */
  let owed: string | null = null;

  function take(next: WebsitesView): void {
    const was = view?.enabled;
    view = next;
    paint();
    const id = guide.id;
    if (id !== null) {
      const now = guided(next, id);
      if (now) guide.update(now); else { guide.close(); home(id); }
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
      deps.say(e instanceof HostError && e.code === 'invalid' ? t.notDomain : t.failed);
    }
    busy = false;
    paint();
    if (!shown) read();
    return done;
  }

  const button = (act: string, label: Child, more: Record<string, string | boolean> = {}) =>
    h('button', { class: 'btn', type: 'button', 'data-web': act, 'data-fk': `web:${act}${more['data-id'] ? `:${String(more['data-id'])}` : ''}`, ...more }, label);

  function browsers(v: WebsitesView): Child {
    return h('ul', { class: 'browsers' }, v.browsers.filter((b) => BROWSERS[b.id]).map((b) => h('li', null,
      h('span', null, BROWSERS[b.id]!.name),
      h('span', { class: `state${b.connected ? ' ok' : ''}` }, b.connected ? [h('i', { 'aria-hidden': 'true' }), t.connected] : b.taken ? t.taken : t.notConnected),
      // With the computer not set up there is nothing to lead to yet.
      !b.connected && !b.taken && !v.failed ? button('guide', t.install, { 'data-id': b.id, 'aria-label': t.installIn(BROWSERS[b.id]!.name), 'aria-haspopup': 'dialog' }) : null)));
  }

  function omitted(v: WebsitesView): Child {
    return h('div', { class: 'omit' },
      h('span', null, t.omitted),
      v.omit.length ? h('ul', null, v.omit.map((site) => h('li', null, h('span', null, site),
        h('button', { type: 'button', 'data-web': 'keep', 'data-id': site, 'data-fk': `web:keep:${site}`, 'aria-label': t.recordAgain(site), disabled: !allowed || busy }, icon('close'))))) : null,
      h('form', null, h('span', { class: 'box' }, typed), button('omit', t.add, { type: 'submit', disabled: !allowed || busy })));
  }

  function paint(): void {
    const v = view;
    el.hidden = !v;
    if (!v) { el.replaceChildren(); return; }
    const held = el.contains(document.activeElement) ? (document.activeElement as HTMLElement).dataset.fk : undefined;
    const readOnly = v.file === 'newer' || v.file === 'unread';
    typed.disabled = !allowed;
    el.replaceChildren(
      h('label', null, h('span', null, t.websites, h('small', null, t.only)),
        h('input', { class: 'switch', type: 'checkbox', role: 'switch', 'data-web': 'switch', 'data-fk': 'web:switch', checked: v.enabled, disabled: !allowed || busy || readOnly })),
      ...[
        readOnly ? h('p', { class: 'notice' }, icon('warn'), h('span', null, v.file === 'newer' ? t.newer : t.unreadable)) : null,
        v.file === 'reset' ? h('p', { class: 'notice' }, icon('warn'), h('span', null, t.reset)) : null,
        v.failed ? h('p', { class: 'notice' }, icon('warn'), h('span', null, v.enabled ? t.notSetUp : t.notTurnedOff), button('retry', t.retry, { disabled: !allowed || busy })) : null,
        v.enabled ? h('div', { class: 'web-more' }, browsers(v), omitted(v)) : null,
      ].filter((x) => x !== null));
    if (held) el.querySelector<HTMLElement>(`[data-fk="${CSS.escape(held)}"]`)?.focus({ preventScroll: true });
    // Not until the row is back and may be used; and not away from whatever was gone to meanwhile.
    if (owed !== null && allowed && !busy && el.isConnected) {
      if (document.activeElement === null || document.activeElement === document.body) home(owed);
      owed = null;
    }
  }

  el.addEventListener('change', (e) => {
    const box = e.target as HTMLInputElement;
    if (box.dataset.web === 'switch') void change({ enabled: box.checked });
  });
  el.addEventListener('submit', (e) => {
    e.preventDefault();
    const site = typedSite(typed.value);
    if (site) void change({ omit: site }).then((done) => { if (done) typed.value = ''; });
  });
  el.addEventListener('click', (e) => {
    const b = (e.target as Element).closest<HTMLButtonElement>('button[data-web]');
    if (!b || b.disabled || !view) return;
    switch (b.dataset.web) {
      case 'guide': { const now = guided(view, b.dataset.id!); if (now) guide.open(b.dataset.id!, now); break; }
      case 'keep': void change({ keep: b.dataset.id! }); break;
      case 'retry': void change({ enabled: view.enabled }); break;
    }
  });

  // The row is built once; its words follow the language.
  onLanguage(() => {
    typed.setAttribute('aria-label', t.omitted);
    paint();
  });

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
      owed = guide.id ?? owed;
      guide.close();
      view = null;
      asked = null;
      busy = false;
      typed.value = '';
      paint();
    },
    leave: () => guide.close(),
  };
}
