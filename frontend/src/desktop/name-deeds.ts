// What is done with several names at once: merging them into one app, taking
// that apart again, and sorting those that are in no category. The questions of
// these three; deeds.ts puts them up and tells what became of them.

import { plural } from '../i18n/plural.ts';
import { both, words } from '../i18n/words.ts';
import { h, type Child } from '../ui/dom.ts';
import { dur, safeText } from '../ui/format.ts';
import { icon } from '../ui/icons.ts';
import { key } from '../ui/menu.ts';
import { tile } from '../ui/tile.ts';
import type { Toast } from '../ui/toast.ts';
import type { DesktopBook, Filed } from './book.ts';
import { alike, headOf, listed, type Entry } from './entries.ts';
import { pickList, type Pickable, type PickList } from './pick-list.ts';

export interface Desk {
  book: DesktopBook;
  toast: Toast;
  open(kind: string, title: string, ...inside: Child[]): HTMLDialogElement;
  close(): void;
  /** Tells what became of a change, with the way back where there is one; true when it was made. */
  filed(change: Promise<Filed>, done: () => string, undone: () => string): Promise<boolean>;
  /** True once the list of every app, those of the history too, is there. */
  read(): Promise<boolean>;
  renamed(from: string, to: string): void;
}

const t = words({
  unread: both('没读到应用名单，再试一次', 'Couldn’t load the app list. Try again'),
  cancel: both('取消', 'Cancel'),
  none: both('没有别的应用了', 'No other apps'),
  mergeSome: both((n: number) => `合并（${n}）`, (n: number) => `Merge (${n})`),
  merge: both('合并', 'Merge'),
  becomes: both((name: string) => `合并后叫 ${name}`, (name: string) => `The merged app will be called ${name}`),
  like: both('很像', 'Similar'),
  off: both('不记录', 'Not recorded'),
  merged: both((name: string) => `合并成${name}了`, (name: string) => `Merged into ${name}`),
  undone: both('撤销了', 'Undone'),
  which: both((name: string) => `哪些也是${name}？`, (name: string) => `Which of these are also ${name}?`),
  split: both('拆开', 'Split'),
  splitDone: both((name: string) => `${name}拆开了`, (name: string) => `${name} was split`),
  splitAsk: both((name: string) => `拆开${name}？`, (name: string) => `Split ${name}?`),
  list: both((names: string[]) => names.join('、'), (names: string[]) => names.join(', ')),
  stillOne: both('仍是一个', 'Stays as one'),
  done: both('完成', 'Done'),
  allSorted: both('都分好了', 'All sorted'),
  sortTitle: both((pile: string) => `整理${pile}`, (pile: string) => `Sort ${pile}`),
  moveTo: both('放进', 'Move to'),
  undo: both('撤销', 'Undo'),
  movedMany: both((n: number, category: string) => `${n} 个应用放进${category}了`, (n: number, category: string) => `${plural(n, 'app', 'apps')} moved to ${category}`),
  movedOne: both((name: string, category: string) => `${name}放进${category}了`, (name: string, category: string) => `${name} moved to ${category}`),
});

const short = (name: string) => safeText(name, 24);
/** What is said when apps have been given a category. */
export const moved = (names: readonly string[], category: string): string => (names.length > 1 ? t.movedMany(names.length, category) : t.movedOne(short(names[0] ?? ''), category));
const most = (a: Entry, b: Entry) => b.seconds - a.seconds;

export function createNameDeeds(desk: Desk) {
  const { book, toast } = desk;
  /** A question that waited for the list is not put up over another one. */
  let asked = 0;

  async function ready(): Promise<boolean> {
    const mine = ++asked;
    toast.hide();
    const there = await desk.read();
    if (mine !== asked) return false;
    if (!there) toast.say(t.unread);
    return there;
  }

  const item = (e: Entry, say: Child): Pickable => ({
    id: e.id, name: e.name, tile: tile(e.name, 'app', book.icon(e.name)), also: [book.about(e.name), ...e.parts.map((p) => p.name)],
    note: [say, e.seconds ? h('small', { class: 'spent' }, dur(e.seconds)) : null],
  });

  const searching = (list: PickList) => h('label', { class: 'box find' }, icon('search'), list.search);

  async function merge(of: string): Promise<void> {
    if (!(await ready())) return;
    const first = book.entry(of);
    if (!first?.key) return;
    const like = alike(first);
    const others = book.entries().filter((e) => e.id !== first.id && e.key)
      .map((e) => ({ e, close: like(e) })).sort((a, b) => Number(b.close) - Number(a.close) || most(a.e, b.e));
    const chosen = () => { const ids = new Set(list.picked()); return others.map((x) => x.e).filter((e) => ids.has(e.id)); };
    const go = h('button', { class: 'btn solid', type: 'button', 'data-fk': 'merge' }), cancel = h('button', { class: 'btn', type: 'button', 'data-fk': 'cancel-merge' }, t.cancel);
    const becomes = h('p', { class: 'becomes', role: 'status' });
    const list = pickList(t.none, (n) => {
      go.replaceChildren(n ? t.mergeSome(n) : t.merge);
      go.disabled = !n;
      becomes.textContent = n ? t.becomes(safeText(headOf(first, chosen()).name)) : '';
    });
    list.show(others.map(({ e, close }) => item(e, [close ? h('small', { class: 'like' }, t.like) : null, listed(e) ? null : h('small', null, t.off)])));
    cancel.addEventListener('click', desk.close);
    go.addEventListener('click', () => {
      const some = chosen(), head = headOf(first, some);
      desk.close();
      void desk.filed(book.merge(head, [first, ...some].filter((e) => e !== head)), () => t.merged(short(head.name)), () => t.undone)
        .then((ok) => { if (ok && head.name !== first.name) desk.renamed(first.name, head.name); });
    });
    desk.open('pick many full merge', t.which(short(first.name)), searching(list), list.el, becomes, h('div', { class: 'acts' }, cancel, go));
    list.search.focus();
  }

  function split(of: string): void {
    const e = book.entry(of);
    if (!e?.parts.length) return;
    const go = h('button', { class: 'btn solid', type: 'button', 'data-fk': 'split' }, t.split), cancel = h('button', { class: 'btn', type: 'button', 'data-fk': 'cancel-split' }, t.cancel);
    cancel.addEventListener('click', desk.close);
    go.addEventListener('click', () => { desk.close(); void desk.filed(book.split(e), () => t.splitDone(short(e.name)), () => t.undone); });
    desk.open('ask', t.splitAsk(short(e.name)), h('ul', { class: 'members' }, apart(e).map((names) => h('li', null, safeText(t.list(names)), names.length > 1 ? h('small', null, t.stillOne) : null))), h('div', { class: 'acts' }, cancel, go));
    cancel.focus();
  }

  /** The apps there are once it is taken apart, each by its names: what was merged before stays so. */
  function apart(e: Entry): string[][] {
    const named = new Map([[e.key, e.name], ...e.parts.map((p) => [p.key, p.name] as const)]);
    const together = e.earlier.map((keys) => keys.map((k) => named.get(k) ?? k));
    const taken = new Set(together.flat());
    const alone = [e.name, ...e.parts.map((p) => p.name)].filter((n) => !taken.has(n)).map((n) => [n]);
    return [...alone, ...together].sort((a, b) => Number(b.includes(e.name)) - Number(a.includes(e.name)));
  }

  /**
   * Everything in one pile, the most used first: tick some, say where they go,
   * and on to the next. The piles are what is in none, and 其他, which is what
   * the history of an app nobody sorted is stored with.
   */
  async function sort(pile: string): Promise<void> {
    if (!(await ready())) return;
    const left = () => book.entries().filter((e) => listed(e) && e.category === pile).sort(most).map((e) => item(e, null));
    const to = book.kinds.all.filter((c) => c.id !== pile).map((c) => h('button', { class: 'btn', type: 'button', 'data-to': c.id, 'data-fk': `to:${c.id}` }, key(c), c.name));
    const done = h('button', { class: 'btn', type: 'button', 'data-fk': 'sorted' }, t.done), said = h('p', { class: 'said', role: 'status' });
    let ticked = 0, busy = false;
    const enable = () => { for (const b of to) b.disabled = busy || !ticked; };
    const list = pickList(t.allSorted, (n) => { ticked = n; enable(); });
    const box = desk.open('pick many full sort', t.sortTitle(book.kinds.of(pile).name), searching(list), list.el,
      h('div', { class: 'into', role: 'group', 'aria-label': t.moveTo }, h('span', null, t.moveTo), to), h('div', { class: 'acts' }, said, done));
    const there = () => box.open && box.isConnected;

    /** One change and what is said of it; the list shows what is left. */
    async function make(change: () => Promise<Filed>, say: string, focus: string | null): Promise<void> {
      busy = true;
      enable();
      said.replaceChildren();
      const { why, back } = await change();
      busy = false;
      if (!there() || why === undefined) return;
      list.show(left());
      enable();
      said.replaceChildren(why ?? say, ...(why === null && back ? [h('button', { class: 'link', type: 'button', 'data-fk': 'unsort' }, t.undo)] : []));
      said.querySelector('button')?.addEventListener('click', () => void make(back!, t.undone, null));
      (list.el.querySelector<HTMLElement>(`[data-fk="${CSS.escape(focus ?? '')}"]`) ?? list.first() ?? done).focus();
    }
    for (const b of to) {
      b.addEventListener('click', () => {
        const some = list.picked(), c = book.kinds.of(b.dataset.to!);
        if (some.length) void make(() => book.put(some, c.id), moved(some.length > 1 ? some : [book.entry(some[0]!)?.name ?? ''], c.name), null);
      });
    }
    done.addEventListener('click', desk.close);
    list.show(left());
    list.search.focus();
  }

  return { merge, split, sort, forget: () => { asked++; } };
}
