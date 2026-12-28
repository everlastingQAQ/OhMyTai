// Suggested categories on 应用: one quiet line in the head of 全部 and of
// 未分类, and the list it opens, where the ticked apps are given theirs and
// the others are not asked about again. It shows and asks; suggestions.ts
// knows when to fetch, and names.update makes the change.

import { NONE } from '../data/categories.ts';
import { safeText } from '../data/text.ts';
import { language } from '../i18n/lang.ts';
import { plural } from '../i18n/plural.ts';
import { both, words } from '../i18n/words.ts';
import { h, type Child } from '../ui/dom.ts';
import { fmtDur } from '../ui/format.ts';
import { key as dot } from '../ui/menu.ts';
import { dress, tile } from '../ui/tile.ts';
import type { Toast } from '../ui/toast.ts';
import type { DesktopBook } from './book.ts';
import { listed, type Entry } from './entries.ts';
import type { Desktop } from './host.ts';
import type { Names, NamesPatch } from './names.ts';
import { createSuggestions, type Suggested } from './suggestions.ts';

const t = words({
  // The line, in pieces: those in `i` are left out where there is no room (desktop.css).
  counter: both(' 个', ''),
  apps: both((n: number) => (n ? '应用' : ''), (n: number) => (n === 1 ? ' app has a category' : ' apps have category')),
  offered: both((n: number) => (n ? '有建议' : ''), (n: number) => (n === 1 ? ' suggestion' : ' suggestions')),
  sorts: both('的分类', ''),
  see: both('看看', 'Review'),
  later: both('以后再说', 'Later'),
  never: both('不用建议', 'Don’t suggest'),
  title: both('建议的分类', 'Suggested categories'),
  takeSome: both((n: number) => `分好这 ${n} 个`, (n: number) => `Sort ${plural(n, 'app', 'apps')}`),
  take: both('分好', 'Sort'),
  undo: both('撤销', 'Undo'),
  undone: both('撤销了', 'Undone'),
  taken: both((n: number) => `${n} 个应用分好了`, (n: number) => `${plural(n, 'app', 'apps')} sorted`),
  notTaken: both('刚刚有变化，这次没分好', 'Something just changed, so nothing was sorted'),
  declined: both('这些应用不再建议', 'No more suggestions for these apps'),
  notMade: both('刚刚有变化，这次没改成', 'Something just changed, so the change wasn’t made'),
});

const line = (n: number): Child[] => [h('b', null, n), t.counter, h('i', null, t.apps(n)), t.offered(n), h('i', null, t.sorts)];

/** Which list of 应用 is up. */
export interface Shown { tab: string; query: string }

export interface Suggest {
  /** `page` is the 应用 page, drawn or about to be; the line is put into it, or taken out. */
  into(page: HTMLElement | null, shown: Shown): void;
  /** 应用 was left. */
  leave(): void;
  /** Another connection. */
  reset(): void;
  destroy(): void;
}

export interface SuggestDesk {
  d: Desktop;
  names: Names;
  book: DesktopBook;
  toast: Toast;
  /** Where the question is put. */
  root: HTMLElement;
  /** The page that is up. */
  page(): HTMLElement | null;
}

/** An app that is offered, with what the page knows of it. */
interface Row { app: Suggested; entry: Entry }

export function createSuggest({ d, names, book, toast, root, page: up }: SuggestDesk): Suggest {
  const offers = createSuggestions(d, names);
  /** The list that is up while 应用 is shown. */
  let at: Shown | null = null;
  let box: { el: HTMLDialogElement; draw(): void } | null = null;
  let busy = false, epoch = 0;
  /** What a line on the page was made to say: the number and the language. */
  const saying = new WeakMap<HTMLElement, string>();

  /** Those still in no category as the page has it: an answer may be behind the last change. */
  function rows(): Row[] {
    if (!offers.apps.length) return [];
    const by = new Map(book.entries().filter((e) => e.key && e.category === NONE && listed(e)).map((e) => [e.key, e]));
    return offers.apps.flatMap((app) => { const entry = by.get(app.key); return entry ? [{ app, entry }] : []; });
  }

  function place(page: HTMLElement | null = up()): void {
    if (!at) return;
    const head = page?.querySelector('#list header'), old = head?.querySelector<HTMLElement>('.offer');
    const n = head && !at.query && (at.tab === 'all' || at.tab === NONE) ? rows().length : 0;
    if (!n) { old?.remove(); return; }
    const now = `${n} ${language()}`;
    if (old) {
      if (saying.get(old) === now) return;
      saying.set(old, now);
      old.querySelector('span')!.replaceChildren(...line(n).map((x) => (x instanceof Node ? x : String(x))));
      old.querySelector('button')!.textContent = t.see;
      return;
    }
    const see = h('button', { class: 'btn', type: 'button', 'data-fk': 'offer', 'aria-haspopup': 'dialog' }, t.see);
    see.addEventListener('click', ask);
    // Beside the name of the list, in a row that is there anyway: coming late, it moves nothing.
    const offer = h('p', { class: 'offer' }, h('span', null, line(n)), see);
    saying.set(offer, now);
    head!.querySelector('h2')!.after(offer);
  }

  // ---------- the list ----------
  function close(): void {
    const was = box?.el;
    box = null;
    was?.close();
    was?.remove();
  }
  /** The line may have gone with what was done; the focus does not go with it. */
  const home = () => { if (document.activeElement === document.body) up()?.querySelector<HTMLElement>('[data-fk=offer], .shelves [aria-pressed=true]')?.focus({ preventScroll: true }); };

  function ask(): void {
    const first = rows();
    if (box || !first.length) return;
    toast.hide();
    /** Not ticked; all are at first. */
    const off = new Set<string>();
    let shown = first;
    const list = h('ul'), said = h('p', { class: 'said', role: 'status' });
    const take = h('button', { class: 'btn solid', type: 'button', 'data-fk': 'take' });
    const later = h('button', { class: 'btn', type: 'button', 'data-fk': 'later' }, t.later);
    const never = h('button', { class: 'btn bare', type: 'button', 'data-fk': 'never' }, t.never);
    const el = h('dialog', { class: 'suggest', 'aria-labelledby': 'suggest-h' }, h('h2', { id: 'suggest-h' }, t.title), list, said, h('div', { class: 'acts' }, take, later, never));
    const picked = () => shown.filter((r) => !off.has(r.app.key));
    const count = () => {
      const n = picked().length;
      take.textContent = n ? t.takeSome(n) : t.take;
      take.disabled = busy || !n;
      never.disabled = busy || !shown.length;
    };
    const item = ({ app, entry }: Row) => {
      const kind = book.kinds.of(app.category), check = h('input', { class: 'check', type: 'checkbox', checked: !off.has(app.key), 'data-fk': `give:${app.key}` });
      check.addEventListener('change', () => { if (check.checked) off.delete(app.key); else off.add(app.key); count(); });
      const time = entry.seconds || app.seconds;
      return h('li', null, h('label', null, check, tile(entry.name, 'app', book.icon(entry.name)), h('b', { class: 'name', title: safeText(entry.name) }, safeText(entry.name)),
        time ? h('small', null, fmtDur(time)) : null, h('span', { class: 'kind' }, dot(kind), kind.name)));
    };
    const draw = () => {
      list.replaceChildren(...shown.map(item));
      count();
      book.want(shown.map((r) => r.entry.name));
    };

    /** One change for what was asked; `done` is what is said of it. */
    async function make(patch: NamesPatch, done: string, failed: string): Promise<void> {
      if (busy) return;
      busy = true;
      said.textContent = '';
      count();
      const then = epoch, before = shown.map((r) => r.app.key).join('\n');
      const got = await names.update(patch);
      if (then !== epoch || got.why === undefined) { busy = false; return; }
      if (got.why === null) {
        busy = false;
        close();
        toast.say(done, got.undo ? { label: t.undo, run: () => void undo(got.undo) } : undefined);
        // What the line says is asked anew; what was just settled is not in it meanwhile.
        place();
        home();
        void offers.read();
        return;
      }
      // Not made: what holds now is read, and the ticks stay where their apps do.
      await offers.read();
      busy = false;
      if (then !== epoch) return;
      shown = rows();
      const why = shown.map((r) => r.app.key).join('\n') === before ? got.why : failed;
      if (box?.el !== el) { toast.say(why); return; }
      if (!shown.length) { close(); toast.say(why); home(); return; }
      draw();
      said.textContent = why;
      (take.disabled ? later : take).focus();
    }

    take.addEventListener('click', () => {
      const keys = picked().map((r) => r.app.key), rest = shown.filter((r) => off.has(r.app.key)).map((r) => r.app.key);
      void make({ suggest: { keys }, ...(rest.length ? { decline: { keys: rest } } : {}) }, t.taken(keys.length), t.notTaken);
    });
    never.addEventListener('click', () => void make({ decline: { keys: shown.map((r) => r.app.key) } }, t.declined, t.notMade));
    later.addEventListener('click', () => { close(); home(); });
    // Escape, too, is "not now".
    el.addEventListener('close', () => { el.remove(); if (box?.el === el) { box = null; home(); } });
    box = { el, draw };
    draw();
    root.append(el);
    el.showModal();
    take.focus();
  }

  async function undo(token: number): Promise<void> {
    toast.hide();
    const then = epoch, { why } = await names.update({ undo: token });
    if (then !== epoch || why === undefined) return;
    toast.say(why ?? t.undone);
    await offers.read();
  }

  const offOffers = offers.listen(() => place());
  const offNames = names.listen(() => { if (at) { offers.sync(); place(); } });
  const offStatus = d.onStatus(() => { if (at) { offers.sync(); place(); } });
  const offBook = book.listen((name, src) => { if (name && src && box) dress(box.el, name, src); });

  return {
    into(page, shown) {
      at = shown;
      place(page);
      offers.sync();
    },
    leave() {
      at = null;
      close();
      offers.leave();
    },
    reset() {
      epoch++;
      busy = false;
      at = null;
      close();
      offers.reset();
    },
    destroy() {
      epoch++;
      at = null;
      close();
      offOffers();
      offNames();
      offStatus();
      offBook();
    },
  };
}
