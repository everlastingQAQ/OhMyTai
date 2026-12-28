// Dragging over the chart of a day picks a stretch of it, shown with its two
// times while the button is held. A hand that hardly moves has clicked. And,
// once, the word that this can be done at all.

import { swept, zoomOn, type Within } from '../data/within.ts';
import { both, words } from '../i18n/words.ts';
import { css, h, pct } from './dom.ts';
import { clock } from './format.ts';

const t = words({
  between: both((a: string, b: string) => `${a} 到 ${b}`, (a: string, b: string) => `${a}–${b}`),
  hint: both('按住拖一段可以放大', 'Drag across the chart to zoom in'),
});

/** Less movement than this, in pixels, is a click. */
const SLACK = 6;
/** How long the word about dragging stays. */
const HINT = 5000;

export interface DragOptions {
  signal: AbortSignal;
  /** A stretch was picked. */
  took(within: Within): void;
  /** Whether the word about dragging was said already; it is from now on. */
  hinted(): boolean;
}

interface Held { chart: HTMLElement; plot: DOMRect; id: number; x: number; to: number; box: HTMLElement | null }

export function dragToZoom(root: HTMLElement, page: HTMLElement, { signal, took, hinted }: DragOptions): { drop(): void } {
  const on = { signal }, hint = h('p', { class: 'hint', role: 'status' });
  root.append(hint);
  let held: Held | null = null, timer = 0;

  const unsay = () => { clearTimeout(timer); hint.classList.remove('show'); };
  /** The two times of what lies between where the button went down and `x`. */
  const stretch = ({ chart, plot, x }: Held, to: number) => swept(chart.dataset.axis!, (x - plot.left) / plot.width, (to - plot.left) / plot.width);
  function drop(): void {
    held?.box?.remove();
    held?.chart.classList.remove('dragging');
    held?.chart.removeAttribute('data-held');
    held = null;
  }

  function show(now: Held): void {
    const { chart, plot, x, to } = now, inside = (v: number) => Math.min(Math.max((v - plot.left) / plot.width, 0), 1);
    const a = inside(Math.min(x, to)), b = inside(Math.max(x, to)), at = plot.left - chart.getBoundingClientRect().left;
    const [from, until] = stretch(now, to), minute = (v: number) => clock(Math.round(v / 60) * 60);
    // Near the right edge its words hang to the left of it.
    now.box!.classList.toggle('left', a > 0.7);
    css(now.box!, { left: `${at + a * plot.width}px`, width: pct((b - a) * plot.width / chart.getBoundingClientRect().width) });
    now.box!.firstElementChild!.textContent = t.between(minute(from), minute(until));
  }

  page.addEventListener('pointerdown', (e) => {
    drop();
    unsay();
    const chart = (e.target as Element).closest<HTMLElement>('.hours[data-axis]');
    if (!chart || e.button !== 0 || !e.isPrimary) return;
    held = { chart, plot: chart.querySelector('[data-plot]')!.getBoundingClientRect(), id: e.pointerId, x: e.clientX, to: e.clientX, box: null };
    // From the press on, the page must not be drawn anew: see inHand.
    chart.setAttribute('data-held', '');
  }, on);

  page.addEventListener('pointermove', (e) => {
    const chart = (e.target as Element).closest<HTMLElement>('.hours[data-axis]:not(.zoomed)');
    if (chart && !held && e.pointerType === 'mouse' && !hinted()) {
      const box = chart.getBoundingClientRect();
      hint.textContent = t.hint;
      css(hint, { left: `${box.left + box.width / 2}px`, top: `${Math.max(box.top - 4, 60)}px` }).classList.add('show');
      timer = window.setTimeout(unsay, HINT);
    }
    if (!held || e.pointerId !== held.id) return;
    // The button was let go where no one could hear it, or the page was drawn anew.
    if (!held.chart.isConnected || (e.pointerType === 'mouse' && !(e.buttons & 1))) { drop(); return; }
    held.to = e.clientX;
    if (!held.box) {
      if (Math.abs(held.to - held.x) < SLACK) return;
      held.box = h('div', { class: 'sel', 'aria-hidden': 'true' }, h('b'));
      held.chart.append(held.box);
      held.chart.classList.add('dragging');
      held.chart.setPointerCapture(held.id);
      unsay();
    }
    show(held);
  }, on);

  page.addEventListener('pointerup', (e) => {
    const was = held;
    if (!was || e.pointerId !== was.id) return;
    drop();
    if (!was.box || !was.chart.isConnected) return;
    // The click that follows belongs to the drag, not to what lies under it.
    const eat = (c: Event) => { c.stopPropagation(); c.preventDefault(); };
    page.addEventListener('click', eat, { capture: true, signal });
    // It comes at once or not at all. A press or a key after it is another's: on
    // a busy page that can be heard before any timer.
    const over = () => page.removeEventListener('click', eat, { capture: true });
    for (const next of ['pointerdown', 'keydown']) document.addEventListener(next, over, { capture: true, once: true, signal });
    setTimeout(over);
    took(zoomOn(...stretch(was, e.clientX), Number(was.chart.dataset.first)));
  }, on);
  page.addEventListener('pointercancel', drop, on);
  // A press that never moved may be let go anywhere, or lose the window.
  document.addEventListener('pointerup', () => drop(), on);
  addEventListener('blur', () => drop(), on);
  // Esc lets go of what is held and does nothing else.
  document.addEventListener('keydown', (e) => { if (e.key === 'Escape' && held?.box) { e.preventDefault(); drop(); } }, { ...on, capture: true });
  document.addEventListener('scroll', unsay, { ...on, capture: true, passive: true });
  return { drop() { drop(); unsay(); } };
}
