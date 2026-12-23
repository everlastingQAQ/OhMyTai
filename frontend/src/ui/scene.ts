// The top of every page. Where its chart is a day, left to right are the hours
// and the sun or moon hangs over the present. What the sky looks like is up to
// light.ts.

import type { Instant } from '../data/time.ts';
import { css, h, type Child } from './dom.ts';
import { moonAge } from './light.ts';

/** `start` is the hour at the left edge of a chart that is a day; null for any other page. */
export function scene(start: 0 | 6 | null, ...children: Child[]): HTMLElement {
  return h('section', { class: `scene${start === null ? '' : start ? ' hourly' : ' hourly early'}` }, h('div', { class: 'sky', 'aria-hidden': 'true' }), children);
}

/** The moon as it stands on that day, seen from the north: the dim disc and on it the part in the sun. */
function moon(t: number): Element {
  const R = 19, age = moonAge(t), k = Math.cos(2 * Math.PI * age), rx = (Math.abs(k) * R).toFixed(2), grows = age < 0.5;
  const lit = `M0 ${-R}A${R} ${R} 0 0 ${grows ? 1 : 0} 0 ${R}A${rx} ${R} 0 0 ${k > 0 === grows ? 0 : 1} 0 ${-R}Z`;
  const t0 = document.createElement('template');
  t0.innerHTML = `<svg class="moon" viewBox="-22 -22 44 44" aria-hidden="true" focusable="false">
<defs><radialGradient id="moonlight" cx=".4" cy=".36" r=".74"><stop offset="0" stop-color="#fffefa"/><stop offset=".72" stop-color="#fbf6e8"/><stop offset="1" stop-color="#eae3d0"/></radialGradient><clipPath id="lit"><path d="${lit}"/></clipPath></defs>
<circle r="${R}" fill="#8496c4" opacity=".4"/>
<g clip-path="url(#lit)"><circle r="${R}" fill="url(#moonlight)"/><g fill="#e3dbc4"><circle cx="-6" cy="-5.2" r="4.6"/><circle cx="5.4" cy="4.4" r="5.6"/><circle cx="6.6" cy="-9" r="2.5"/><circle cx="-7.4" cy="7.8" r="2.7"/><circle cx="-13.6" cy="1.6" r="1.4"/><circle cx="-.6" cy="13.6" r="1.5"/></g></g></svg>`;
  return t0.content.firstElementChild!;
}

/** Hangs over the column of the present. `above`: how high the bar under it is, 0..1; `icon`: over that bar stands an icon. Which of the two shows is up to the light. */
export function orb(now: Instant, left: string, above: number, icon: boolean): HTMLElement {
  return css(h('div', { class: 'now', 'aria-hidden': 'true' }, h('span', { class: 'orb' }, h('i', { class: 'sun' }), moon(now.t))), { left, '--above': above.toFixed(4), '--icon': icon ? '22px' : '0px' });
}

/** After layout: it hangs high unless it would cover the words on top, and then sits just above the chart. */
export function hang(root: ParentNode): void {
  const now = root.querySelector('.now');
  if (!now) return;
  now.classList.remove('low');
  const at = now.querySelector('.orb')!.getBoundingClientRect(), gap = 14;
  now.classList.toggle('low', [...root.querySelectorAll('.scene h1 > *, .scene .date > *, .scene .self > *')].some((el) => {
    const w = el.getBoundingClientRect();
    return at.left < w.right + gap && w.left < at.right + gap && at.top < w.bottom && w.top < at.bottom;
  }));
}
