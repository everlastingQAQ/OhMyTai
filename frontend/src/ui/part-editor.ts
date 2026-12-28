// A part of a row, picked by its two ends, and what to do with it. It stands
// under the row, and while it does the page is not drawn anew (`data-held`),
// so it keeps what it stands for.

import { clip, moved, placed, secondsIn, LONG, type Span } from '../data/edits.ts';
import type { DayModel } from '../data/model.ts';
import { clockLabel, offsetLabel, pad } from '../data/time.ts';
import { both, words } from '../i18n/words.ts';
import { css, h } from './dom.ts';
import { fmtDur } from './format.ts';

const t = words({
  start: both('开始', 'Start'), end: both('结束', 'End'),
  to: both('改成别的应用', 'Change app'), remove: both('删掉', 'Delete'), cancel: both('取消', 'Cancel'),
  part: both('只改一部分', 'Edit part'),
  between: both((a: string, b: string) => `${a} 到 ${b}`, (a: string, b: string) => `${a}–${b}`),
  nothing: both('没有记录', 'Nothing recorded'),
});

export type PartAct = 'to' | 'remove';
type End = 'from' | 'to';

const STEPS: Record<string, number> = { ArrowLeft: -1, ArrowDown: -1, ArrowRight: 1, ArrowUp: 1, PageDown: -10, PageUp: 10 };

/** `uses`: the counted time of the row, in order. `done` gets what of it lies between the ends. */
export function partEditor(day: DayModel, uses: readonly Span[], done: (act: PartAct, part: Span[]) => void, cancel: () => void): { el: HTMLElement; focus(): void } {
  const first = uses[0]![0], last = uses[uses.length - 1]![1], length = last - first;
  const at: Record<End, number> = { from: first, to: last };
  /** A short row is told to the second. */
  const clock = (t: number) => {
    const i = day.at(t);
    return `${clockLabel(i, day.date)}${length < LONG ? `:${pad(i.wall % 60)}` : ''}${day.repeated?.(i) ? ` ${offsetLabel(i.offset)}` : ''}`;
  };
  const between = h('span'), long = h('b');
  const end = (which: End, name: string) => h('div', { class: 'end', role: 'slider', tabindex: '0', 'aria-label': name, 'aria-valuemin': '0', 'aria-valuemax': length, 'data-end': which, 'data-fk': `end:${which}` });
  const ends: Record<End, HTMLElement> = { from: end('from', t.start), to: end('to', t.end) };
  const rail = h('div', { class: 'rail' }, h('i', { class: 'chosen', 'aria-hidden': 'true' }), ends.from, ends.to);
  const change = h('button', { class: 'btn', type: 'button', 'data-fk': 'part:to' }, t.to);
  const remove = h('button', { class: 'btn', type: 'button', 'data-fk': 'part:remove' }, t.remove);
  const back = h('button', { class: 'btn bare', type: 'button', 'data-fk': 'part:cancel' }, t.cancel);
  const el = h('div', { class: 'part-edit', role: 'group', 'aria-label': t.part, 'data-held': true },
    h('p', null, between, long), rail, h('div', { class: 'acts' }, change, remove, back));
  const chosen = () => clip(uses, at.from, at.to);

  function show(): void {
    for (const which of ['from', 'to'] as const) {
      ends[which].setAttribute('aria-valuenow', String(at[which] - first));
      ends[which].setAttribute('aria-valuetext', clock(at[which]));
    }
    css(rail, { '--from': (at.from - first) / length, '--to': (at.to - first) / length });
    between.textContent = t.between(clock(at.from), clock(at.to));
    const seconds = secondsIn(chosen());
    long.textContent = seconds ? fmtDur(seconds) : t.nothing;
    change.disabled = remove.disabled = !seconds;
  }
  /** The ends stay a second apart and inside the row. */
  function set(which: End, t: number): void {
    at[which] = which === 'from' ? Math.min(t, at.to - 1) : Math.max(t, at.from + 1);
    show();
  }

  rail.addEventListener('keydown', (e) => {
    const which = (e.target as HTMLElement).dataset.end as End | undefined;
    if (!which || e.altKey || e.ctrlKey || e.metaKey) return;
    const by = STEPS[e.key];
    const to = by !== undefined ? moved(first, last, at[which], by) : e.key === 'Home' ? first : e.key === 'End' ? last : null;
    if (to === null) return;
    e.preventDefault();
    set(which, to);
  });

  /** The end held by the pointer, and how far from its place it was taken. */
  let held: { which: End; off: number } | null = null;
  const share = (x: number) => { const box = rail.getBoundingClientRect(); return (x - box.left) / box.width; };
  rail.addEventListener('pointerdown', (e) => {
    if (e.button !== 0) return;
    e.preventDefault();
    const grabbed = (e.target as HTMLElement).dataset.end as End | undefined, t = placed(first, last, share(e.clientX));
    // Beside the ends, the nearer one comes to the pointer.
    const which = grabbed ?? (Math.abs(t - at.from) <= Math.abs(t - at.to) ? 'from' : 'to');
    held = { which, off: grabbed ? (at[which] - first) / length - share(e.clientX) : 0 };
    rail.setPointerCapture(e.pointerId);
    ends[which].focus({ preventScroll: true });
    if (!grabbed) set(which, t);
  });
  rail.addEventListener('pointermove', (e) => { if (held) set(held.which, placed(first, last, share(e.clientX) + held.off)); });
  for (const over of ['pointerup', 'pointercancel', 'lostpointercapture']) rail.addEventListener(over, () => { held = null; });

  el.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape') return;
    e.preventDefault();
    e.stopPropagation();
    cancel();
  });
  change.addEventListener('click', () => done('to', chosen()));
  remove.addEventListener('click', () => done('remove', chosen()));
  back.addEventListener('click', cancel);
  show();
  return { el, focus: () => ends.from.focus({ preventScroll: true }) };
}
