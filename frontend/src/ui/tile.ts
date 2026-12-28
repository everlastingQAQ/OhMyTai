// The picture of an app or a site: its own icon when there is one (Windows
// gives an app's, the browser a site's), else its first letter on a colour that
// always belongs to that name. And the colours a category can have.

import type { TargetKind } from '../data/contract.ts';
import { both, words } from '../i18n/words.ts';
import { css, h } from './dom.ts';
import { monogram } from './format.ts';
import { onDark } from './ground.ts';

const COLOURS = ['#4e7682', '#c9644a', '#43886b', '#5377bd', '#648f52', '#bd5a6c', '#a87a2c', '#7c69b0', '#46578c', '#a0527a', '#94693f', '#3d6a63'];

function colour(name: string): string {
  let n = 7;
  for (const ch of name.toLowerCase()) n = (Math.imul(n, 31) + ch.codePointAt(0)!) | 0;
  return COLOURS[(n >>> 0) % COLOURS.length]!;
}

/** The words settings know them by, and what they are called; styles.css has the colours themselves. */
const hue = words({
  lake: both('湖蓝', 'Lake blue'), indigo: both('靛蓝', 'Indigo'), violet: both('紫', 'Purple'), rose: both('粉', 'Pink'), coral: both('珊瑚红', 'Coral'),
  brown: both('棕', 'Brown'), amber: both('琥珀黄', 'Amber'), moss: both('苔绿', 'Moss'), teal: both('青绿', 'Teal'), grey: both('灰', 'Gray'),
});
/** Each name is in the language of the moment it is read. */
export const HUES: readonly (readonly [id: string, name: string])[] = (['lake', 'indigo', 'violet', 'rose', 'coral', 'brown', 'amber', 'moss', 'teal', 'grey'] as const)
  .map((id) => Object.defineProperty([id, ''] as [string, string], 1, { enumerable: true, get: () => hue[id] }));
/** A word from a later version is grey here. */
export const hueOf = (colour: string): string => `var(--c-${HUES.some(([id]) => id === colour) ? colour : 'grey'})`;

/** A picture that does not load gives way to the letter. */
function picture(name: string, kind: TargetKind, src: string): HTMLImageElement {
  const img = h('img', { src, alt: '', draggable: 'false' });
  // None when another picture has taken its place meanwhile.
  img.addEventListener('error', () => { if (img.parentElement) letter(img.parentElement, name, kind); });
  return img;
}

/** A site's icon is made for a browser's tabs, so it lies on a ground of its own (ground.ts). */
const real = (kind: TargetKind, src: string) => (kind !== 'site' ? 'tile real' : onDark(src) ? 'tile real web pale' : 'tile real web');

/** A tile with the name's letter, which a picture may yet replace. */
function letter(el: HTMLElement, name: string, kind: TargetKind): HTMLElement {
  const letters = monogram(name, kind);
  el.className = `tile${kind === 'site' ? ' site' : ''}${letters.length > 1 ? ' two' : ''}`;
  el.setAttribute(`data-${kind}`, name);
  el.replaceChildren(letters);
  return css(el, { 'background-color': colour(name) });
}

export function tile(name: string, kind: TargetKind = 'app', src: string | null = null): HTMLElement {
  const el = h('span', { 'aria-hidden': 'true' });
  if (!src) return letter(el, name, kind);
  el.className = real(kind, src);
  el.append(picture(name, kind, src));
  return el;
}

/** A picture arrived later: put it on the tiles already shown for that name. */
export function dress(root: ParentNode, name: string, src: string, kind: 'app' | 'site' = 'app'): void {
  for (const el of root.querySelectorAll<HTMLElement>(`.tile[data-${kind}]`)) {
    if (el.dataset[kind] !== name) continue;
    el.className = real(kind, src);
    el.style.removeProperty('background-color');
    delete el.dataset[kind];
    el.replaceChildren(picture(name, kind, src));
  }
}
