// What can be done with an app wherever it is shown, on its own page or in the
// list of all: another category, another name, and whether it is recorded at
// all. And what can be done with the categories themselves. One at a time;
// what became of it is told at the foot of the window.

import { NONE, type Category } from '../data/categories.ts';
import { css, h, type Child } from '../ui/dom.ts';
import { safeText } from '../ui/format.ts';
import { icon } from '../ui/icons.ts';
import { choose, key, NEW } from '../ui/menu.ts';
import { HUES, hueOf, tile } from '../ui/tile.ts';
import type { Toast } from '../ui/toast.ts';
import { FEW } from './apps-view.ts';
import type { Answer, DesktopBook } from './book.ts';
import { categoryError, catalogKey, MOST, newId } from './catalog.ts';

export interface Deeds {
  setOff(name: string, off: boolean): Promise<void>;
  /** Puts an open question away. */
  close(): void;
  destroy(): void;
}

export interface After {
  /** It is called something else now. */
  renamed(from: string, to: string): void;
  /** It is not recorded any more. */
  off(name: string): void;
  /** From when on a new rule counts, in words. */
  when(): string;
  /** There is a category to be looked at. */
  category(id: string): void;
  /** The recorded apps that are not in a category, those in none first, the most used first. */
  others(id: string): string[];
}

/** New categories get their colours in this order, so that they are easy to tell from those before. */
const NEXT = ['teal', 'indigo', 'rose', 'moss', 'brown', 'lake', 'amber', 'violet', 'coral', 'grey'];

export function createDeeds(root: HTMLElement, book: DesktopBook, toast: Toast, after: After): Deeds {
  let dialog: HTMLDialogElement | null = null, stopped = false;
  const short = (name: string) => safeText(name, 24);

  /** Undefined: something newer took over, and tells for itself. */
  async function run(change: Answer, done: () => string, undo?: { label: string; run(): void }): Promise<boolean> {
    // What was said of the last one must not seem to be about this one.
    toast.hide();
    const failed = await change;
    if (failed === undefined || stopped) return false;
    toast.say(failed ?? done(), failed === null ? undo : undefined);
    return failed === null;
  }

  // ---------- dialogs ----------
  function close(): void {
    const box = dialog;
    dialog = null;
    box?.close();
  }
  function open(kind: string, title: string, ...inside: Child[]): HTMLDialogElement {
    close();
    const box = dialog = h('dialog', { class: kind, 'aria-labelledby': 'ask-h' }, h('h2', { id: 'ask-h' }, title), inside);
    // Escape, too, puts it away without a change.
    box.addEventListener('close', () => { box.remove(); if (dialog === box) dialog = null; });
    root.append(box);
    box.showModal();
    return box;
  }
  /** One word to be typed, and whatever else belongs to it. `check` tells what is wrong with it. */
  function ask(title: string, say: string, word: string, check: (to: string) => string | null, done: (to: string) => void, before: Child = null, more: Child = null, also: Child = null): void {
    const field = h('input', { type: 'text', value: word, autocomplete: 'off', spellcheck: 'false', 'aria-labelledby': 'ask-h', 'aria-describedby': 'ask-why', 'data-fk': 'name' }), why = h('p', { class: 'why', id: 'ask-why', role: 'alert' });
    const cancel = h('button', { class: 'btn', type: 'button', 'data-fk': 'cancel-name' }, '取消'), form = h('form', { method: 'dialog' }, h('label', { class: 'box' }, before, field), why, more, h('div', { class: 'acts' }, also, cancel, h('button', { class: 'btn solid', 'data-fk': 'save-name' }, say)));
    cancel.addEventListener('click', close);
    field.addEventListener('input', () => { why.textContent = ''; field.setAttribute('aria-invalid', 'false'); });
    form.addEventListener('submit', (e) => {
      e.preventDefault();
      const bad = check(field.value);
      why.textContent = bad ?? '';
      field.setAttribute('aria-invalid', String(bad !== null));
      if (bad !== null) { field.select(); return; }
      close();
      done(field.value);
    });
    open('ask', title, form);
    field.select();
  }

  // ---------- an app ----------
  async function setOff(name: string, off: boolean): Promise<void> {
    // Another rule may still stop it, so say what holds now.
    const now = () => (book.rule(name)?.counts ? `${after.when()}会记录${short(name)}` : `${short(name)}和不记录的应用同名，还不能记录`);
    if (await run(book.setOff(name, off), () => (off ? `不再记录${short(name)}了` : now()), off ? { label: '撤销', run: () => void setOff(name, false) } : undefined) && off) after.off(name);
  }

  function rename(name: string): void {
    ask('改名', '保存', name, (to) => (to === name ? null : book.nameError(name, to)), (to) => {
      if (to !== name) void run(book.rename(name, to), () => `改叫${short(to)}了`).then((ok) => { if (ok) after.renamed(name, to); });
    });
  }

  const said = (names: string[], c: Category) => (c.id === NONE ? `${short(names[0]!)}不分类了` : `${names.length > 1 ? `${names.length} 个应用` : short(names[0]!)}放进${c.name}了`);
  function sort(name: string, to: string): void {
    const was = book.category(name);
    if (was === null || was === to) return;
    void run(book.put([name], to), () => said([name], book.kinds.of(to)), { label: '撤销', run: () => sort(name, was) });
  }

  // ---------- a category ----------
  /** Its name and its colour. A new one may begin with an app. */
  function shape(c: Category | null, app: string | null): void {
    const { all } = book.kinds, used = (id: string) => all.filter((x) => x.colour === id).length;
    let colour = c?.colour ?? NEXT.reduce((a, b) => (used(b) < used(a) ? b : a));
    const dot = h('span', { class: 'key', 'aria-hidden': 'true' }), wear = () => css(dot, { '--hue': hueOf(colour) });
    const dots = h('div', { class: 'hues', role: 'radiogroup', 'aria-label': '颜色' }, HUES.map(([id, say]) => css(h('input', { type: 'radio', name: 'hue', value: id, checked: id === colour, title: say, 'aria-label': say, 'data-fk': `hue:${id}` }), { '--hue': hueOf(id) })));
    dots.addEventListener('change', (e) => { colour = (e.target as HTMLInputElement).value; wear(); });
    const gone = c && h('button', { class: 'btn bare', type: 'button', 'data-act': 'remove-cat', 'data-id': c.id, 'data-fk': 'remove-cat' }, '删除');
    wear();
    ask(c ? '改分类' : '新分类', c ? '保存' : '添加', c?.name ?? '', (name) => categoryError(name.trim(), all, c?.id ?? null), (name) => {
      const to: Category = { id: c?.id ?? newId(all), name: name.trim(), colour };
      if (c) { if (to.name !== c.name || to.colour !== c.colour) void run(book.edit(to), () => '改好了'); return; }
      // What is left over stays at the end.
      const at = all.at(-1)?.id === 'Other' ? all.length - 1 : undefined;
      void run(book.add(to, app === null ? [] : [app], at), () => (app === null ? `${to.name}加好了` : said([app], to))).then((ok) => { if (ok && app === null) after.category(to.id); });
    }, dot, dots, gone);
  }

  function remove(id: string): void {
    const { all } = book.kinds, at = all.findIndex((c) => c.id === id), c = all[at], apps = book.within(id);
    close();
    if (!c) return;
    const back = () => void run(book.add(c, apps, at), () => `${c.name}回来了`).then((ok) => { if (ok) after.category(id); });
    void run(book.remove(id), () => `${c.name}删掉了${apps.length ? `，${apps.length} 个应用没有分类了` : ''}`, { label: '撤销', run: back });
  }

  /** Several apps at once. */
  function fill(id: string): void {
    const c = book.kinds.of(id), names = after.others(id), chosen = new Set<string>();
    const rows = names.map((name) => {
      const now = book.kinds.of(book.category(name) ?? NONE), box = h('input', { class: 'check', type: 'checkbox', 'data-fk': `pick:${name}` });
      box.addEventListener('change', () => { if (box.checked) chosen.add(name); else chosen.delete(name); count(); });
      return h('li', { 'data-name': name }, h('label', { class: 'app' }, box, tile(name, 'app', book.icon(name)), h('b', { class: 'name', title: safeText(name) }, safeText(name)), now.id === NONE ? null : h('small', null, key(now), now.name)));
    });
    const go = h('button', { class: 'btn solid', type: 'button', 'data-fk': 'put' }), cancel = h('button', { class: 'btn', type: 'button', 'data-fk': 'cancel-put' }, '取消'), none = h('p', { class: 'note', role: 'status', hidden: names.length > 0 }, names.length ? '没找到' : '没有别的应用了');
    const count = () => { go.replaceChildren(chosen.size ? `放进去（${chosen.size}）` : '放进去'); go.disabled = !chosen.size; };
    const find = h('input', { type: 'search', 'aria-label': '查找应用', placeholder: '查找', autocomplete: 'off', spellcheck: 'false', 'data-fk': 'find-put' });
    find.addEventListener('input', () => {
      const q = catalogKey(find.value);
      for (const li of rows) li.hidden = !!q && ![li.dataset.name!, book.about(li.dataset.name!)].some((s) => catalogKey(s).includes(q));
      none.hidden = rows.some((li) => !li.hidden);
    });
    cancel.addEventListener('click', close);
    go.addEventListener('click', () => { const some = names.filter((n) => chosen.has(n)); close(); void run(book.put(some, id), () => said(some, c)); });
    count();
    const box = open(`pick many${names.length > FEW ? ' full' : ''}`, `放进${c.name}`, names.length > FEW ? h('label', { class: 'box find' }, icon('search'), find) : null, h('div', { class: 'found' }, h('ol', null, rows), none), h('div', { class: 'acts' }, cancel, go));
    (names.length > FEW ? find : box.querySelector<HTMLElement>('.check') ?? cancel).focus();
  }

  // ---------- events ----------
  const life = new AbortController(), on = { signal: life.signal };
  root.addEventListener('click', (e) => {
    const el = (e.target as Element).closest<HTMLButtonElement>('button[data-act]');
    if (!el || el.disabled) return;
    const { act, name, id } = el.dataset;
    el.closest<HTMLElement>('[popover]')?.hidePopover();
    if (act === 'new-cat') shape(null, null);
    if (id !== undefined) {
      if (act === 'edit-cat') shape(book.kinds.of(id), null);
      if (act === 'remove-cat') remove(id);
      if (act === 'fill-cat') fill(id);
    }
    if (name === undefined) return;
    if (act === 'rename') rename(name);
    if (act === 'exclude') void setOff(name, true);
    if (act === 'restore') void setOff(name, false);
  }, on);
  root.addEventListener('change', (e) => {
    const el = e.target as HTMLSelectElement, { act, name } = el.dataset;
    if (act !== 'set-cat' || name === undefined) return;
    const now = book.category(name);
    if (el.value === NEW) {
      if (now !== null) el.value = now;
      if (book.kinds.all.length < MOST) shape(null, name); else toast.say(`最多 ${MOST} 个分类`);
      return;
    }
    choose(el, book.kinds.of(el.value));
    sort(name, el.value);
  }, on);

  return { setOff, close, destroy() { stopped = true; close(); life.abort(); } };
}
