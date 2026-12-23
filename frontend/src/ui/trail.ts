// The browser's history is the way back. Its entries say only which page they
// show, and the address which span; names, and how a page was left, stay in
// memory under the number of the entry.

import { inHand } from './dom.ts';

export type Page = 'time' | 'app' | 'apps' | 'settings';
/** `over`: it was opened from another entry of ours, so going back leads there. */
interface Entry { ohmytai: Page; nav: number; over: boolean }

export function entry(): Entry | null {
  const o = history.state as Partial<Entry> | null;
  return o && typeof o.nav === 'number' && ['time', 'app', 'apps', 'settings'].includes(o.ohmytai as string) ? { ohmytai: o.ohmytai!, nav: o.nav, over: o.over === true } : null;
}

/** Unique across reloads, so an old entry never picks up another's place. */
let last = Date.now();
const url = (hash: string) => location.pathname + location.search + hash;

/** A new entry over the present one. */
export function push(page: Page, hash: string): number {
  const nav = last = Math.max(last, entry()?.nav ?? 0) + 1;
  history.pushState({ ohmytai: page, nav, over: true } satisfies Entry, '', url(hash));
  return nav;
}

/** The present entry shows something else now, or gets its number. */
export function replace(page: Page, hash: string): number {
  const was = entry(), nav = was?.nav ?? ++last;
  history.replaceState({ ohmytai: page, nav, over: was?.over ?? false } satisfies Entry, '', url(hash));
  return nav;
}

/** Another value for one of the words the window was opened with, should the page ever be loaded again. */
export function amend(name: string, value: string): void {
  const q = new URLSearchParams(location.search);
  q.set(name, value);
  history.replaceState(history.state, '', `${location.pathname}?${q}${location.hash}`);
}

/** Alt with an arrow goes back and forward, as in a browser: the window has the browser's own keys switched off. */
export function goByKeys(): void {
  document.addEventListener('keydown', (e) => {
    const way = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
    if (!way || !e.altKey || e.ctrlKey || e.shiftKey || e.metaKey) return;
    e.preventDefault();
    // Never out of our own pages, and not from under a question or a menu.
    if (!e.repeat && (way > 0 || entry()?.over) && !inHand() && !document.querySelector('dialog[open]')) history.go(way);
  });
}
