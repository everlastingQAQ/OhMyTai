// Menus in the look of the page: an app's category as a word with its colour,
// and the few other things that can be done with an app.

import { NONE, type Category, type Kinds } from '../data/categories.ts';
import { safeText } from '../data/text.ts';
import { both, words } from '../i18n/words.ts';
import { css, h, type Props } from './dom.ts';
import { icon } from './icons.ts';
import { hueOf } from './tile.ts';

const t = words({
  categoryOf: both((name: string) => `${name} 的分类`, (name: string) => `Category of ${name}`),
  newCategory: both('新分类', 'New category'),
  moreOf: both((name: string) => `${name}：更多`, (name: string) => `More for ${name}`),
  rename: both('改名', 'Rename'), merge: both('合并…', 'Merge…'), split: both('拆开', 'Split'),
  restore: both('恢复记录', 'Record again'), exclude: both('不再记录', 'Stop recording'), record: both('记录', 'Record'),
});

/** The words the book gives for bringing something back are its marks for what that does; this is what is shown for each. */
export const resumeWord = (word: string | null | undefined): string => (word === '记录' ? t.record : t.restore);

/** The colour of a category, as a dot before its name. What is in none has an empty one. */
export const key = (c: Category): HTMLElement => css(h('span', { class: `key${c.id === NONE ? ' none' : ''}`, 'aria-hidden': 'true' }), { '--hue': hueOf(c.colour) });

/** What the menu answers when it is to be a category that is not there yet. */
export const NEW = 'new';

/** The category an app has, and the others to choose from. A select, so keys and screen readers know it. */
export function categoryMenu(name: string, now: string, k: Kinds, props: Props): HTMLElement {
  const c = k.of(now);
  return tellWhole(css(h('select', { class: `cat${now === NONE ? ' none' : ''}`, 'data-act': 'set-cat', 'data-name': name, 'data-fk': `cat-of:${name}`, 'aria-label': t.categoryOf(safeText(name)), ...props },
    h('button', null, key(c), h('span', null, c.name), icon('down')),
    // What is not sorted yet comes last: hardly anyone picks that.
    [...k.all, k.of(NONE)].map((x) => h('option', { value: x.id, selected: x.id === now }, key(x), x.name)),
    h('option', { value: NEW, class: 'new' }, icon('plus'), t.newCategory)), { '--hue': hueOf(c.colour) }));
}

/** Where a pill has cut the name short, pointing at it tells the whole of it. */
function tellWhole(el: HTMLSelectElement): HTMLSelectElement {
  el.addEventListener('pointerenter', () => {
    const name = el.querySelector<HTMLElement>('button > span:not(.key)')!;
    if (name.scrollWidth > name.clientWidth) el.title = name.textContent!;
    else el.removeAttribute('title');
  });
  return el;
}

/** What was chosen shows at once, before it is saved. */
export function choose(el: HTMLSelectElement, c: Category): void {
  css(el, { '--hue': hueOf(c.colour) }).classList.toggle('none', c.id === NONE);
  el.querySelector('button > .key')!.replaceWith(key(c));
  el.querySelector('button > span:not(.key)')!.textContent = c.name;
}

/** The same word where it cannot be changed. */
export const categoryWord = (c: Category): HTMLElement => css(h('span', { class: `cat${c.id === NONE ? ' none' : ''}` }, key(c), c.name), { '--hue': hueOf(c.colour) });

/** What the menu behind the three dots offers. */
export interface Offers { rename?: boolean; merge?: boolean; split?: boolean; /** The word for it. */ restore?: string | false; exclude?: boolean }
const OFFERS = ['rename', 'merge', 'split', 'restore', 'exclude'] as const;

/**
 * Behind the three dots: another name, what belongs together, and no more
 * recording. The way back from that is a button in plain sight. `of`: the id of
 * the listed app, where there is a list.
 */
export function appMenu(name: string, offers: Offers, props: Props, of?: string): HTMLElement[] {
  const id = `more:${name}`;
  return [
    h('button', { class: 'ico dots', popovertarget: id, 'data-fk': id, 'aria-label': t.moreOf(safeText(name)), ...props }, icon('dots')),
    h('div', { class: 'menu', id, popover: '' }, OFFERS.filter((act) => offers[act]).map((act) => h('button', { 'data-act': act, 'data-name': name, 'data-key': of ?? null }, act === 'restore' ? resumeWord(offers.restore || null) : t[act])))];
}
