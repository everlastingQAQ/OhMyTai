// Menus in the look of the page: an app's category as a word with its colour,
// and the few other things that can be done with an app.

import { NONE, type Category, type Kinds } from '../data/categories.ts';
import { safeText } from '../data/text.ts';
import { css, h, type Props } from './dom.ts';
import { icon } from './icons.ts';
import { hueOf } from './tile.ts';

/** The colour of a category, as a dot before its name. What is in none has an empty one. */
export const key = (c: Category): HTMLElement => css(h('span', { class: `key${c.id === NONE ? ' none' : ''}`, 'aria-hidden': 'true' }), { '--hue': hueOf(c.colour) });

/** What the menu answers when it is to be a category that is not there yet. */
export const NEW = 'new';

/** The category an app has, and the others to choose from. A select, so keys and screen readers know it. */
export function categoryMenu(name: string, now: string, k: Kinds, props: Props): HTMLElement {
  const c = k.of(now);
  return css(h('select', { class: `cat${now === NONE ? ' none' : ''}`, 'data-act': 'set-cat', 'data-name': name, 'data-fk': `cat-of:${name}`, 'aria-label': `${safeText(name)} 的分类`, ...props },
    h('button', null, key(c), h('span', null, c.name), icon('down')),
    // What is not sorted yet comes last: hardly anyone picks that.
    [...k.all, k.of(NONE)].map((x) => h('option', { value: x.id, selected: x.id === now }, key(x), x.name)),
    h('option', { value: NEW, class: 'new' }, icon('plus'), '新分类')), { '--hue': hueOf(c.colour) });
}

/** What was chosen shows at once, before it is saved. */
export function choose(el: HTMLSelectElement, c: Category): void {
  css(el, { '--hue': hueOf(c.colour) }).classList.toggle('none', c.id === NONE);
  el.querySelector('button > .key')!.replaceWith(key(c));
  el.querySelector('button > span:not(.key)')!.textContent = c.name;
}

/** The same word where it cannot be changed. */
export const categoryWord = (c: Category): HTMLElement => css(h('span', { class: `cat${c.id === NONE ? ' none' : ''}` }, key(c), c.name), { '--hue': hueOf(c.colour) });

/** Behind the three dots: another name, and no more recording. The way back from that is a button in plain sight. */
export function appMenu(name: string, off: boolean, props: Props): HTMLElement[] {
  const id = `more:${name}`;
  return [
    h('button', { class: 'ico dots', popovertarget: id, 'data-fk': id, 'aria-label': `${safeText(name)}：更多`, ...props }, icon('dots')),
    h('div', { class: 'menu', id, popover: '' },
      h('button', { 'data-act': 'rename', 'data-name': name }, '改名'),
      off ? null : h('button', { 'data-act': 'exclude', 'data-name': name }, '不再记录'))];
}
