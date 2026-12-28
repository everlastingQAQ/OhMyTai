// A list of apps to tick, for the dialogs that take several at once, or to
// choose one from. The arrow keys move within it, and Shift with a click ticks
// all between. A long list is one stop for Tab, so that what follows it is not
// a hundred presses away.

import { catalogKey } from './catalog.ts';
import { safeText } from '../data/text.ts';
import { both, words } from '../i18n/words.ts';
import { append, h, type Child } from '../ui/dom.ts';

const t = words({
  findApp: both('查找应用', 'Find an app'),
  find: both('查找', 'Find'),
  nothing: both('没找到', 'Nothing found'),
});

/** So many rows are passed by Tab one by one. */
const FEW = 8;

export interface Pickable {
  /** What it stands for. */
  id: string;
  name: string;
  tile: HTMLElement;
  /** What else is said of it. */
  note: Child;
  /** What it can be found by, besides its name. */
  also: string[];
}

export interface PickList {
  /** The rows, and the line that says there are none. */
  el: HTMLElement;
  search: HTMLInputElement;
  /** The ids of the ticked ones, in the list's order, also those a search hides. */
  picked(): string[];
  /** Shows other rows; what was ticked and is still there stays so. */
  show(items: readonly Pickable[]): void;
  /** The first row that can be seen; null when there is none. */
  first(): HTMLElement | null;
}

/** `choose`: there is nothing to tick, and a row is chosen by pressing it. */
export function pickList(none: string, changed: (picked: number) => void, choose?: (id: string) => void): PickList {
  const ticked = new Set<string>();
  let items: readonly Pickable[] = [], rows: { item: Pickable; li: HTMLElement; box: HTMLElement }[] = [];
  /** Where a range begins. */
  let from: string | null = null;
  const ol = h('ol'), empty = h('p', { class: 'note', role: 'status' }), el = h('div', { class: 'found' }, ol, empty);
  const search = h('input', { type: 'search', 'aria-label': t.findApp, placeholder: t.find, autocomplete: 'off', spellcheck: 'false', 'data-fk': 'find-put' });

  const visible = () => rows.filter((r) => !r.li.hidden);
  /** Of a long list, the one row that Tab goes to. */
  function stop(at?: HTMLElement): void {
    const some = visible(), now = at ?? some.find((r) => r.box.tabIndex === 0)?.box ?? some[0]?.box;
    for (const r of rows) r.box.tabIndex = rows.length <= FEW || r.box === now ? 0 : -1;
  }
  function filter(): void {
    const q = catalogKey(search.value);
    for (const r of rows) r.li.hidden = !!q && ![r.item.name, ...r.item.also].some((s) => catalogKey(s).includes(q));
    const some = visible().length > 0;
    empty.textContent = items.length ? t.nothing : none;
    empty.hidden = some;
    stop();
  }
  function tick(r: (typeof rows)[number], on: boolean): void {
    (r.box as HTMLInputElement).checked = on;
    if (on) ticked.add(r.item.id); else ticked.delete(r.item.id);
  }

  search.addEventListener('input', filter);
  ol.addEventListener('click', (e) => {
    const r = rows.find((x) => x.box.contains(e.target as Node));
    if (!r) return;
    if (choose) { choose(r.item.id); return; }
    const some = visible(), a = some.findIndex((x) => x.item.id === from), b = some.indexOf(r), on = (r.box as HTMLInputElement).checked;
    if (e.shiftKey && a >= 0) for (const x of some.slice(Math.min(a, b), Math.max(a, b) + 1)) tick(x, on);
    else tick(r, on);
    from = r.item.id;
    stop(r.box);
    changed(ticked.size);
  });
  el.addEventListener('keydown', (e) => {
    const some = visible(), i = some.findIndex((x) => x.box === e.target);
    const to = i < 0 ? null : e.key === 'ArrowDown' ? i + 1 : e.key === 'ArrowUp' ? i - 1 : e.key === 'Home' ? 0 : e.key === 'End' ? some.length - 1 : null;
    if (to === null) return;
    e.preventDefault();
    const next = some[Math.min(some.length - 1, Math.max(0, to))]!;
    stop(next.box);
    next.box.focus();
  });
  search.addEventListener('keydown', (e) => {
    if (e.key === 'ArrowDown') { e.preventDefault(); visible()[0]?.box.focus(); }
    // The first Escape empties the field, as search fields do, and leaves the dialog.
    if (e.key === 'Escape' && search.value && !e.isComposing) { e.preventDefault(); search.value = ''; filter(); }
  });

  return {
    el, search,
    picked: () => rows.filter((r) => ticked.has(r.item.id)).map((r) => r.item.id),
    show(next) {
      items = next;
      const still = new Set(next.map((x) => x.id));
      for (const id of [...ticked]) if (!still.has(id)) ticked.delete(id);
      rows = next.map((item) => {
        const box = choose ? h('button', { class: 'app', type: 'button', 'data-fk': `pick:${item.name}` }) : h('input', { class: 'check', type: 'checkbox', checked: ticked.has(item.id), 'data-fk': `pick:${item.name}` });
        const said = [item.tile, h('b', { class: 'name', title: safeText(item.name) }, safeText(item.name)), item.note];
        if (choose) append(box, said);
        return { item, box, li: h('li', { 'data-name': item.name }, choose ? box : h('label', { class: 'app' }, box, said)) };
      });
      ol.replaceChildren(...rows.map((r) => r.li));
      filter();
      changed(ticked.size);
    },
    first: () => visible()[0]?.box ?? null,
  };
}
