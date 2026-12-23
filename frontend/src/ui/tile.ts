// An app's picture: the icon Windows gives us when there is one, else its
// first letter on a colour that always belongs to that name. And the colours
// a category can have.

import type { TargetKind } from '../data/contract.ts';
import { css, h } from './dom.ts';
import { monogram } from './format.ts';

const COLOURS = ['#4e7682', '#c9644a', '#43886b', '#5377bd', '#648f52', '#bd5a6c', '#a87a2c', '#7c69b0', '#46578c', '#a0527a', '#94693f', '#3d6a63'];

function colour(name: string): string {
  let n = 7;
  for (const ch of name.toLowerCase()) n = (Math.imul(n, 31) + ch.codePointAt(0)!) | 0;
  return COLOURS[(n >>> 0) % COLOURS.length]!;
}

/** The words settings know them by, and what they are called; styles.css has the colours themselves. */
export const HUES: readonly (readonly [id: string, name: string])[] = [['lake', '湖蓝'], ['indigo', '靛蓝'], ['violet', '紫'], ['rose', '粉'], ['coral', '珊瑚红'], ['brown', '棕'], ['amber', '琥珀黄'], ['moss', '苔绿'], ['teal', '青绿'], ['grey', '灰']];
/** A word from a later version is grey here. */
export const hueOf = (colour: string): string => `var(--c-${HUES.some(([id]) => id === colour) ? colour : 'grey'})`;

const picture = (src: string) => h('img', { src, alt: '', draggable: 'false' });

export function tile(name: string, kind: TargetKind = 'app', src: string | null = null): HTMLElement {
  if (src) return h('span', { class: 'tile real', 'aria-hidden': 'true' }, picture(src));
  const letters = monogram(name, kind);
  return css(h('span', { class: `tile${kind === 'site' ? ' site' : ''}${letters.length > 1 ? ' two' : ''}`, 'data-app': kind === 'app' ? name : null, 'aria-hidden': 'true' }, letters),
    { 'background-color': colour(name) });
}

/** A picture arrived later: put it on the tiles already shown for that name. */
export function dress(root: ParentNode, name: string, src: string): void {
  for (const el of root.querySelectorAll<HTMLElement>('.tile[data-app]')) {
    if (el.dataset.app !== name) continue;
    el.className = 'tile real';
    el.style.removeProperty('background-color');
    delete el.dataset.app;
    el.replaceChildren(picture(src));
  }
}
