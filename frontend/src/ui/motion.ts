// Movement from one choice of what to look at to the next: the bars go from
// where they stand to where they belong, curves rise, the total counts, a
// step in time slides that way, and a stretch of a day opens up. Only what app.ts announces as a choice moves,
// never a drawing that is merely newer, and nothing where less motion is asked
// for. A choice made while something still moves starts from where it is now.

import { reducedMotion } from './dom.ts';
import { big } from './format.ts';

/** How long anything takes, in milliseconds. */
const LASTS = 200, EASE = 'cubic-bezier(.2, .8, .2, 1)';

/** What stood on the page: its chart, the height of each column, the total, and of a day the times at its two ends. */
interface Seen { chart: string; bars: number[]; total: number; times: Times | null }
type Times = [from: number, to: number];

export interface Motion {
  /** What is drawn next is another choice; `way`: later or earlier in time, else 0. */
  choose(way: -1 | 0 | 1): void;
  /** Nothing is to move any more. */
  rest(): void;
  /** The page has been drawn anew. */
  drawn(): void;
}

/** A movement under way: since when, which way in time, and what it goes on from. */
interface Run { at: number; way: -1 | 0 | 1; bars: number[] | null; total: number; times: Times | null }

export function createMotion(page: HTMLElement): Motion {
  let due: { way: -1 | 0 | 1; from: Seen | null } | null = null, run: Run | null = null;

  const fills = () => [...page.querySelectorAll<HTMLElement>('.bars li')].map((li) => li.querySelector<HTMLElement>('.fill'));
  /** The same columns for both: a week after a week, not a month after a week. */
  const kind = () => `${page.className} ${page.querySelector('.hours')?.className.replace(/ margin\b/, '')} ${fills().length}`;
  const total = () => page.querySelector<HTMLElement>('h1 strong[data-s]');
  /** The chart of a day says what the clock reads along it. */
  const times = (): Times | null => {
    const axis = page.querySelector<HTMLElement>('.hours[data-axis]')?.dataset.axis?.split(/[-,]/);
    return axis ? [Number(axis[0]), Number(axis[axis.length - 1])] : null;
  };
  const seen = (): Seen => ({ chart: kind(), bars: fills().map((x) => x?.getBoundingClientRect().height ?? 0), total: Number(total()?.dataset.s ?? 0), times: times() });

  function count(el: HTMLElement, from: number, to: number, begun: number): void {
    // `data-s` is what it says at the moment; `data-counting` stands while that is on its way.
    const show = (sec: number) => { el.dataset.s = String(sec); el.replaceChildren(...big(sec).childNodes); el.toggleAttribute('data-counting', sec !== to); };
    // By the clock, not by the frame's time, which may lie before the last one asked.
    const step = () => {
      if (!el.isConnected) return;
      const x = Math.min((performance.now() - begun) / LASTS, 1), eased = 1 - (1 - x) ** 3;
      show(x < 1 ? Math.round(from + (to - from) * eased) : to);
      if (x < 1) requestAnimationFrame(step);
    };
    step();
  }

  /** Sets everything going on the page as it is drawn now, from as far along as the movement is. */
  function play({ at, way, bars, total: before, times: old }: Run): void {
    const done = performance.now() - at;
    const move = (el: Element, ...frames: Keyframe[]) => el.animate(frames, { duration: LASTS, easing: EASE, delay: -done });
    fills().forEach((el, i) => {
      if (!el) return;
      const high = el.getBoundingClientRect().height, was = bars?.[i] ?? 0;
      if (Math.abs(high - was) > 0.5) move(el, { height: `${was}px` }, { height: `${high}px` });
    });
    // What the pieces stand for lay within the old chart: from there they open up, close or move to here.
    const pieces = page.querySelector('.pieces'), now = times();
    if (pieces && old && now && (old[0] !== now[0] || old[1] !== now[1])) {
      const wide = (now[1] - now[0]) / (old[1] - old[0]), left = (now[0] - old[0]) / (old[1] - old[0]);
      // Much too far apart it would fly past; then it only comes into sight.
      const near = wide > 1 / 8 && wide < 8;
      move(pieces, { transform: near ? `translateX(${left * 100}%) scaleX(${wide})` : 'none', transformOrigin: 'left', opacity: 0.4 }, { transform: 'none', transformOrigin: 'left', opacity: 1 });
    }
    for (const el of page.querySelectorAll('.hills li svg, .usual svg')) move(el, { transform: 'scaleY(0)', transformOrigin: 'bottom' }, { transform: 'none', transformOrigin: 'bottom' });
    if (way) for (const el of page.querySelectorAll('.hours .bars, .below')) move(el, { transform: `translateX(${way * 24}px)`, opacity: 0.4 }, { transform: 'none', opacity: 1 });
    // It counts on from the total that stood there; where there was none it just stands.
    const el = total(), to = Number(el?.dataset.s);
    if (el && before && to !== before) count(el, before, to, at);
  }

  return {
    choose(way) { due = reducedMotion() ? null : { way, from: seen() }; run = null; },
    rest() { due = run = null; },
    drawn() {
      if (due) {
        // What was there before the wait is gone from the eye; it all rises from the ground.
        if (page.querySelector('[aria-busy=true]')) { due.from = null; return; }
        const { way, from } = due;
        run = { at: performance.now(), way, bars: from && from.chart === kind() ? from.bars : null, total: from?.total ?? 0, times: from?.times ?? null };
        due = null;
      }
      // Drawn anew while it moves, it goes on where it was.
      if (run && performance.now() - run.at >= LASTS) run = null;
      if (run) play(run);
    },
  };
}
