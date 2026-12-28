// Minimal DOM builder. Text always goes through text nodes; attributes are set
// individually, so data never becomes markup.

export type Child = Node | string | number | null | undefined | false | Child[];
export type Props = Record<string, string | number | boolean | null | undefined> & { style?: never };

export function h<K extends keyof HTMLElementTagNameMap>(tag: K, props?: Props | null, ...children: Child[]): HTMLElementTagNameMap[K];
export function h(tag: string, props?: Props | null, ...children: Child[]): HTMLElement {
  const el = document.createElement(tag);
  if (props) for (const [k, v] of Object.entries(props)) {
    if (v === null || v === undefined || v === false) continue;
    el.setAttribute(k, v === true ? '' : String(v));
  }
  append(el, children);
  return el;
}

export function append(el: Node, children: Child[]): void {
  for (const c of children) {
    if (c === null || c === undefined || c === false) continue;
    if (Array.isArray(c)) append(el, c);
    else el.appendChild(typeof c === 'string' || typeof c === 'number' ? document.createTextNode(String(c)) : c);
  }
}

/** The same for an element of a drawing. */
export function draw(tag: string, props: Props = {}, ...children: Child[]): SVGElement {
  const el = document.createElementNS('http://www.w3.org/2000/svg', tag);
  for (const [k, v] of Object.entries(props)) if (v !== null && v !== undefined && v !== false) el.setAttribute(k, v === true ? '' : String(v));
  append(el, children);
  return el;
}

/** Set CSS properties (CSSOM, allowed under a strict CSP). */
export function css<T extends HTMLElement>(el: T, styles: Record<string, string | number>): T {
  for (const [k, v] of Object.entries(styles)) el.style.setProperty(k, String(v));
  return el;
}

/** What an element scrolls in: the root, which fills the window, or whatever a host put it into. */
export function scroller(el: Element): Element {
  for (let x = el.parentElement; x; x = x.parentElement) if (/auto|scroll/.test(getComputedStyle(x).overflowY)) return x;
  return document.scrollingElement!;
}

/**
 * Everything of `old` anew but one field, which someone may be typing in: an
 * element that is moved, even back to its place, loses the focus and whatever
 * an input method is still composing. `twin` is the same field in the new page.
 */
export function weave(old: Element, field: Element, twin: Element): void {
  for (let a = field, b = twin; a !== old; a = a.parentElement!, b = b.parentElement!) {
    const around = [...b.parentNode!.childNodes], at = around.indexOf(b);
    while (a.previousSibling) a.previousSibling.remove();
    while (a.nextSibling) a.nextSibling.remove();
    a.before(...around.slice(0, at));
    a.after(...around.slice(at + 1));
  }
}

export function reducedMotion(): boolean {
  return matchMedia('(prefers-reduced-motion: reduce)').matches;
}

/**
 * The keys that scroll, while nothing has the focus: the browser asks the
 * document then, and that never scrolls here.
 */
export function scrollByKeys(box: HTMLElement): void {
  document.addEventListener('keydown', (e) => {
    if (e.target !== document.body || e.defaultPrevented || e.ctrlKey || e.altKey || e.metaKey || document.querySelector('dialog[open]')) return;
    const line = 40, page = box.clientHeight * .85, all = box.scrollHeight;
    const by = { ArrowUp: -line, ArrowDown: line, PageUp: -page, PageDown: page, ' ': e.shiftKey ? -page : page, Home: -all, End: all }[e.key];
    if (!by) return;
    e.preventDefault();
    box.scrollBy({ top: by, behavior: e.repeat || reducedMotion() ? 'auto' : 'smooth' });
  });
}

/** A menu hangs open, or a button, a slider or a stretch of a chart is held: a page drawn anew would take it away from under the user's hand. */
export function inHand(): boolean {
  return document.querySelector(':is(button, input):active, [popover]:popover-open, [data-held]') !== null || (CSS.supports('selector(:open)') && document.querySelector('select:open') !== null);
}

/** Percent string for absolute positioning. */
export function pct(v: number): string {
  return `${(Math.min(Math.max(v, 0), 1) * 100).toFixed(3)}%`;
}
