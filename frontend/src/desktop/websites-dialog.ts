// The 网站 dialog: what is recorded of a website, how the browsers stand, and
// the sites that are left out. It only shows and tells; what is read and
// changed is the row's (websites-view.ts).

import { h } from '../ui/dom.ts';
import { icon } from '../ui/icons.ts';
import { BROWSERS } from './extension-guide.ts';
import { notices, stateOf, t, type WebsitesView } from './websites-words.ts';

export interface SitesDialogDeps {
  /** Where it is put: it stays while the page is drawn anew. */
  root: HTMLElement;
  /** 装扩展 was pressed for a browser. */
  guide(id: string): void;
  keep(site: string): void;
  /** Leaves a site out, as it was typed; whether that was done. */
  omit(typed: string): Promise<boolean>;
  retry(): void;
  /** The person has closed it. */
  left(): void;
}

export interface SitesDialog {
  readonly isOpen: boolean;
  /** `focus`: what gets the keyboard, by its data-fk; without it, or when that is gone, the × does. */
  open(focus?: string): void;
  /** What it shows from now on. `allowed`: settings may be changed; `busy`: a change is on its way. */
  paint(view: WebsitesView, allowed: boolean, busy: boolean): void;
  /** Why a change was not made; '' takes it back. */
  say(text: string): void;
  close(): void;
  /** What was typed is forgotten. */
  clear(): void;
}

export function createSitesDialog(deps: SitesDialogDeps): SitesDialog {
  let box: HTMLDialogElement | null = null;
  const title = h('h2', { id: 'web-h' });
  const x = h('button', { type: 'button', class: 'ico', 'data-web': 'close', 'data-fk': 'web:close' }, icon('close'));
  const only = h('p', { class: 'web-only', id: 'web-only' }), trouble = h('div', { class: 'web-trouble' }), browsers = h('ul', { class: 'browsers' });
  const typed = h('input', { type: 'text', 'data-fk': 'web:typed', placeholder: 'example.com', maxlength: 2000, spellcheck: false, autocomplete: 'off' }) as HTMLInputElement;
  const add = h('button', { class: 'btn', type: 'submit', 'data-web': 'omit', 'data-fk': 'web:omit' });
  const omittedTitle = h('h3', { id: 'omit-h' }), form = h('form', null, h('span', { class: 'box' }, typed), add);
  const why = h('p', { class: 'why', role: 'alert' }), list = h('ul', { class: 'omitted', 'aria-labelledby': 'omit-h' });
  const omitted = h('div', { class: 'omit' }, omittedTitle, form, why, list);

  const find = (key: string) => box?.querySelector<HTMLElement>(`[data-fk="${CSS.escape(key)}"]:not(:disabled)`);
  const say = (text: string) => { why.textContent = text; };

  function close(): void {
    const el = box;
    if (!el) return;
    box = null;
    el.close();
    el.remove();
  }
  /** Closed by the person. */
  function quit(): void {
    close();
    deps.left();
  }

  form.addEventListener('submit', (e) => {
    e.preventDefault();
    void deps.omit(typed.value).then((done) => { if (done) typed.value = ''; });
  });
  typed.addEventListener('input', () => say(''));

  return {
    get isOpen() { return box !== null; },
    open(focus) {
      close();
      say('');
      const el = box = h('dialog', { class: 'ask web-dialog', 'aria-labelledby': 'web-h', 'aria-describedby': 'web-only' },
        h('header', null, title, x), only, trouble, browsers, omitted);
      el.addEventListener('click', (e) => {
        const b = (e.target as Element).closest<HTMLButtonElement>('button[data-web]');
        if (!b || b.disabled) return;
        switch (b.dataset.web) {
          case 'close': quit(); break;
          case 'guide': deps.guide(b.dataset.id!); break;
          case 'keep': say(''); deps.keep(b.dataset.id!); break;
          case 'retry': say(''); deps.retry(); break;
        }
      });
      // Escape, too.
      el.addEventListener('close', () => { if (box === el) quit(); });
      deps.root.append(el);
      el.showModal();
      if (focus) (find(focus) ?? x).focus();
    },
    paint(v, allowed, busy) {
      const held = box?.contains(document.activeElement) ? (document.activeElement as HTMLElement).dataset.fk : undefined;
      title.textContent = t.websites;
      x.setAttribute('aria-label', t.close);
      only.textContent = t.only;
      omittedTitle.textContent = t.omitted;
      typed.setAttribute('aria-label', t.omitted);
      typed.disabled = !allowed;
      add.textContent = t.add;
      add.disabled = !allowed || busy;
      trouble.replaceChildren(...notices(v, allowed && !busy));
      browsers.replaceChildren(...v.browsers.filter((b) => BROWSERS[b.id]).map((b) => h('li', null,
        h('span', null, BROWSERS[b.id]!.name),
        h('span', { class: `state${b.connected ? ' ok' : ''}` }, h('i', { 'aria-hidden': 'true' }), stateOf(b)),
        // With the computer not set up there is nothing to lead to yet.
        !b.connected && !b.taken && !v.failed ? h('button', { class: 'btn', type: 'button', 'data-web': 'guide', 'data-id': b.id, 'data-fk': `web:guide:${b.id}`,
          'aria-label': t.installIn(BROWSERS[b.id]!.name), 'aria-haspopup': 'dialog' }, t.install) : null)));
      list.replaceChildren(...v.omit.map((site) => h('li', null, h('span', null, site),
        h('button', { type: 'button', 'data-web': 'keep', 'data-id': site, 'data-fk': `web:keep:${site}`, 'aria-label': t.recordAgain(site), disabled: !allowed || busy }, icon('close')))));
      list.hidden = !v.omit.length;
      // What had the keyboard is gone or cannot be used: the field to type in takes it, or the ×.
      if (held && box && !box.contains(document.activeElement)) (find(held) ?? find('web:typed') ?? x).focus({ preventScroll: true });
    },
    say,
    close,
    clear() { typed.value = ''; },
  };
}
