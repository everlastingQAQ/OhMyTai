// What can be done with an app wherever it is shown, on its own page or in the
// list of all: another category, another name, and whether it is recorded at
// all. And what can be done with the categories themselves. One at a time;
// what became of it is told at the foot of the window. What concerns several
// names at once is asked in name-deeds.ts.

import { NONE, type Category } from '../data/categories.ts';
import { plural } from '../i18n/plural.ts';
import { both, words } from '../i18n/words.ts';
import { css, h, type Child } from '../ui/dom.ts';
import { safeText } from '../ui/format.ts';
import { icon } from '../ui/icons.ts';
import { choose, key, NEW } from '../ui/menu.ts';
import { HUES, hueOf, tile } from '../ui/tile.ts';
import type { Toast } from '../ui/toast.ts';
import { FEW } from './apps-view.ts';
import type { Answer, DesktopBook, Filed } from './book.ts';
import { categoryError, MOST, newId } from './catalog.ts';
import { createNameDeeds, moved } from './name-deeds.ts';
import { pickList } from './pick-list.ts';

export interface Deeds {
  setOff(of: string, off: boolean): Promise<void>;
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
  /** The listed apps that are not in a category, those in none first, the most used first. */
  others(id: string): string[];
  /** True once the list of every app, those of the history too, is there. */
  read(): Promise<boolean>;
}

const t = words({
  undo: both('撤销', 'Undo'),
  undone: both('撤销了', 'Undone'),
  cancel: both('取消', 'Cancel'),
  records: both((when: string, name: string) => `${when}会记录${name}`, (when: string, name: string) => `${name} will be recorded ${when}`),
  shares: both((name: string) => `${name}和不记录的应用同名，还不能记录`, (name: string) => `${name} can’t be recorded yet: it shares a name with an app that isn’t recorded`),
  stopped: both((name: string) => `不再记录${name}了`, (name: string) => `${name} is no longer recorded`),
  record: both('记录', 'Record'),
  recordAgain: both('恢复记录', 'Record again'),
  recordAsk: both((name: string) => `记录${name}？`, (name: string) => `Record ${name}?`),
  recordAgainAsk: both((name: string) => `恢复记录${name}？`, (name: string) => `Record ${name} again?`),
  rename: both('改名', 'Rename'),
  save: both('保存', 'Save'),
  renamed: both((name: string) => `改叫${name}了`, (name: string) => `Renamed to ${name}`),
  unsorted: both((name: string) => `${name}不分类了`, (name: string) => `${name} is now uncategorized`),
  color: both('颜色', 'Color'),
  remove: both('删除', 'Delete'),
  editCategory: both('改分类', 'Edit category'),
  newCategory: both('新分类', 'New category'),
  add: both('添加', 'Add'),
  saved: both('改好了', 'Saved'),
  added: both((name: string) => `${name}加好了`, (name: string) => `${name} added`),
  back: both((name: string) => `${name}回来了`, (name: string) => `${name} is back`),
  removed: both(
    (name: string, held: number) => `${name}删掉了${held ? `，${held} 个应用没有分类了` : ''}`,
    (name: string, held: number) => `${name} deleted${held ? `; ${plural(held, 'app is', 'apps are')} now uncategorized` : ''}`,
  ),
  nothing: both('没找到', 'Nothing found'),
  noOthers: both('没有别的应用了', 'No other apps'),
  putSome: both((n: number) => `放进去（${n}）`, (n: number) => `Move (${n})`),
  put: both('放进去', 'Move'),
  putInto: both((category: string) => `放进${category}`, (category: string) => `Move to ${category}`),
  most: both((n: number) => `最多 ${n} 个分类`, (n: number) => `Up to ${plural(n, 'category', 'categories')}`),
});

/** New categories get their colours in this order, so that they are easy to tell from those before. */
const NEXT = ['teal', 'indigo', 'rose', 'moss', 'brown', 'lake', 'amber', 'violet', 'coral', 'grey'];

export function createDeeds(root: HTMLElement, book: DesktopBook, toast: Toast, after: After): Deeds {
  let dialog: HTMLDialogElement | null = null, stopped = false;
  /** Counts the times everything was put away, for a question that waited for the list. */
  let away = 0;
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

  /** A change that brings its own way back. */
  async function filed(change: Promise<Filed>, done: () => string, undone: () => string): Promise<boolean> {
    toast.hide();
    const { why, back } = await change;
    if (why === undefined || stopped) return false;
    toast.say(why ?? done(), why === null && back ? { label: t.undo, run: () => void filed(back(), undone, done) } : undefined);
    return why === null;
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
    const cancel = h('button', { class: 'btn', type: 'button', 'data-fk': 'cancel-name' }, t.cancel), form = h('form', { method: 'dialog' }, h('label', { class: 'box' }, before, field), why, more, h('div', { class: 'acts' }, also, cancel, h('button', { class: 'btn solid', 'data-fk': 'save-name' }, say)));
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
  // `of` is the id of the listed app, or its name exactly as it shows.
  const called = (of: string) => book.entry(of)?.name ?? of;
  /** Another rule may still stop it, so say what holds now. */
  const holds = (name: string) => () => (book.rule(name)?.counts ? t.records(after.when(), short(name)) : t.shares(short(name)));

  async function setOff(of: string, off: boolean): Promise<void> {
    const name = called(of);
    // A merged app is recorded again only after it was said of which names.
    const what = off ? null : book.resume(of);
    if (what) { resume(name, what); return; }
    // Asked before the change, which shows at once: how to take exactly that back.
    const undo = off ? book.undoOff(of) : null;
    const back = () => (undo ? void run(undo(), holds(name)) : void setOff(of, false));
    if (await run(book.setOff(of, off), () => (off ? t.stopped(short(name)) : holds(name)()), off ? { label: t.undo, run: back } : undefined) && off) after.off(name);
  }

  function resume(name: string, { word, names, run: again }: NonNullable<ReturnType<DesktopBook['resume']>>): void {
    toast.hide();
    // The word names which of the two this is; it is said in the language in force.
    const first = word === '记录';
    const go = h('button', { class: 'btn solid', type: 'button', 'data-fk': 'resume' }, first ? t.record : t.recordAgain), cancel = h('button', { class: 'btn', type: 'button', 'data-fk': 'cancel-resume' }, t.cancel);
    cancel.addEventListener('click', close);
    go.addEventListener('click', () => { close(); void run(again(), holds(name)); });
    open('ask', (first ? t.recordAsk : t.recordAgainAsk)(short(name)), h('ul', { class: 'members' }, names.map((n) => h('li', null, safeText(n)))), h('div', { class: 'acts' }, cancel, go));
    cancel.focus();
  }

  function rename(of: string): void {
    const name = called(of);
    ask(t.rename, t.save, name, (to) => (to === name ? null : book.nameError(of, to)), (to) => {
      if (to !== name) void run(book.rename(of, to), () => t.renamed(short(to))).then((ok) => { if (ok) after.renamed(name, to); });
    });
  }

  const said = (names: string[], c: Category) => (c.id === NONE ? t.unsorted(short(names[0]!)) : moved(names, c.name));
  function sort(of: string, to: string): void {
    const was = book.shelf(of), name = called(of);
    if (was === null || was === to) return;
    // One with a row goes back as it came; of one without, the list of names gives the way back.
    // Asked before the change, which shows at once.
    const row = !!book.entry(of)?.row, change = book.put([of], to), done = () => said([name], book.kinds.of(to));
    if (row) void run(change.then((c) => c.why), done, { label: t.undo, run: () => sort(of, was) });
    else void filed(change, done, () => t.undone);
  }

  // ---------- a category ----------
  /** Its name and its colour. A new one may begin with an app, by its id or name. */
  function shape(c: Category | null, app: string | null): void {
    const { all } = book.kinds, used = (id: string) => all.filter((x) => x.colour === id).length;
    let colour = c?.colour ?? NEXT.reduce((a, b) => (used(b) < used(a) ? b : a));
    const dot = h('span', { class: 'key', 'aria-hidden': 'true' }), wear = () => css(dot, { '--hue': hueOf(colour) });
    const dots = h('div', { class: 'hues', role: 'radiogroup', 'aria-label': t.color }, HUES.map(([id, say]) => css(h('input', { type: 'radio', name: 'hue', value: id, checked: id === colour, title: say, 'aria-label': say, 'data-fk': `hue:${id}` }), { '--hue': hueOf(id) })));
    dots.addEventListener('change', (e) => { colour = (e.target as HTMLInputElement).value; wear(); });
    const gone = c && h('button', { class: 'btn bare', type: 'button', 'data-act': 'remove-cat', 'data-id': c.id, 'data-fk': 'remove-cat' }, t.remove);
    wear();
    ask(c ? t.editCategory : t.newCategory, c ? t.save : t.add, c?.name ?? '', (name) => categoryError(name.trim(), [...all, ...book.kinds.stored], c?.id ?? null), (name) => {
      const to: Category = { id: c?.id ?? newId(all), name: name.trim(), colour };
      if (c) { if (to.name !== c.name || to.colour !== c.colour) void run(book.edit(to), () => t.saved); return; }
      // What is left over stays at the end.
      const at = all.at(-1)?.id === 'Other' ? all.length - 1 : undefined;
      const first = app === null ? '' : called(app);
      void run(book.add(to, app === null ? [] : [app], at), () => (app === null ? t.added(to.name) : said([first], to))).then((ok) => { if (ok && app === null) after.category(to.id); });
    }, dot, dots, gone);
  }

  function remove(id: string): void {
    const { all } = book.kinds, at = all.findIndex((c) => c.id === id), c = all[at], apps = book.within(id);
    // Those of the history keep what they were given, so it is theirs again when the category comes back.
    const held = book.entries().filter((e) => e.category === id).length;
    close();
    if (!c) return;
    // What is put back is what was kept, not the name shown in this language.
    const kept = book.kinds.stored.find((x) => x.id === id) ?? c;
    const back = () => void run(book.restore(kept, apps, at), () => t.back(c.name)).then((ok) => { if (ok) after.category(id); });
    void run(book.remove(id), () => t.removed(c.name, held), { label: t.undo, run: back });
  }

  /** Several apps at once. */
  async function fill(id: string): Promise<void> {
    // Those known from history only are among them.
    const then = away;
    await after.read();
    if (stopped || dialog || away !== then) return;
    const c = book.kinds.of(id), names = after.others(id);
    const go = h('button', { class: 'btn solid', type: 'button', 'data-fk': 'put' }), cancel = h('button', { class: 'btn', type: 'button', 'data-fk': 'cancel-put' }, t.cancel);
    const list = pickList(names.length ? t.nothing : t.noOthers, (n) => { go.replaceChildren(n ? t.putSome(n) : t.put); go.disabled = !n; });
    list.show(names.map((name) => {
      const now = book.kinds.of(book.shelf(name) ?? NONE), e = book.entry(name);
      return { id: e?.id ?? name, name, tile: tile(name, 'app', book.icon(name)), also: [book.about(name), ...(e?.parts.map((p) => p.name) ?? [])], note: now.id === NONE ? null : h('small', null, key(now), now.name) };
    }));
    cancel.addEventListener('click', close);
    go.addEventListener('click', () => { const some = list.picked(), those = some.map(called); close(); void filed(book.put(some, c.id), () => said(those, c), () => t.undone); });
    open(`pick many${names.length > FEW ? ' full' : ''}`, t.putInto(c.name), names.length > FEW ? h('label', { class: 'box find' }, icon('search'), list.search) : null, list.el, h('div', { class: 'acts' }, cancel, go));
    (names.length > FEW ? list.search : list.first() ?? cancel).focus();
  }

  const several = createNameDeeds({ book, toast, open, close, filed, read: () => after.read(), renamed: (from, to) => after.renamed(from, to) });

  // ---------- events ----------
  const life = new AbortController(), on = { signal: life.signal };
  root.addEventListener('click', (e) => {
    const el = (e.target as Element).closest<HTMLButtonElement>('button[data-act]');
    if (!el || el.disabled) return;
    const { act, name, id, key: of = name } = el.dataset;
    el.closest<HTMLElement>('[popover]')?.hidePopover();
    if (act === 'new-cat') shape(null, null);
    if (id !== undefined) {
      if (act === 'edit-cat') shape(book.kinds.of(id), null);
      if (act === 'remove-cat') remove(id);
      if (act === 'fill-cat') void fill(id);
      if (act === 'sort') void several.sort(id);
    }
    if (of === undefined) return;
    if (act === 'rename') rename(of);
    if (act === 'exclude') void setOff(of, true);
    if (act === 'restore') void setOff(of, false);
    if (act === 'merge') void several.merge(of);
    if (act === 'split') several.split(of);
  }, on);
  root.addEventListener('change', (e) => {
    const el = e.target as HTMLSelectElement, { act, name, key: of = name } = el.dataset;
    if (act !== 'set-cat' || of === undefined) return;
    const now = book.shelf(of);
    if (el.value === NEW) {
      if (now !== null) el.value = now;
      if (book.kinds.all.length < MOST) shape(null, of); else toast.say(t.most(MOST));
      return;
    }
    choose(el, book.kinds.of(el.value));
    sort(of, el.value);
  }, on);

  const putAway = () => { away++; several.forget(); close(); };
  return { setOff, close: putAway, destroy() { stopped = true; putAway(); life.abort(); } };
}
