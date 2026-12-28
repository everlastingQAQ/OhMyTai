// The keys of the page as a whole: left and right turn what is looked at, 1 to
// 5 choose how long that is. A key that something else has a use for is not
// taken, nor one pressed with another.

import type { By } from '../data/stats.ts';

export const BY_KEYS: readonly By[] = ['day', 'week', 'month', 'year', 'range'];

/** Where the arrows and digits mean something of their own: a field, a dialog, a month to pick from, the squares, an open list. */
const OWN = 'input, textarea, select, [contenteditable], dialog, .cal, .cells, [role=slider], [role=listbox], [role=menu], [popover]';

export type PageKey = { turn: -1 | 1 } | { by: By };

export function pageKey(e: KeyboardEvent): PageKey | null {
  if (e.defaultPrevented || e.isComposing || e.ctrlKey || e.altKey || e.shiftKey || e.metaKey) return null;
  if ((e.target as Element).closest?.(OWN) || document.querySelector('dialog[open], [popover]:popover-open')) return null;
  if (e.key === 'ArrowLeft') return { turn: -1 };
  if (e.key === 'ArrowRight') return { turn: 1 };
  const by = /^[1-5]$/.test(e.key) ? BY_KEYS[Number(e.key) - 1] : undefined;
  return by ? { by } : null;
}

export type ChartKey = { zoom: -1 | 1 } | { move: -1 | 1 };

/** The keys of the chart of a day while it has the focus: + and - zoom, the arrows move what is zoomed into. */
export function chartKey(e: KeyboardEvent): ChartKey | null {
  // With Ctrl, + and - belong to the browser.
  if (e.defaultPrevented || e.isComposing || e.ctrlKey || e.altKey || e.metaKey || !(e.target as Element).closest?.('.hours[data-axis]')) return null;
  if (e.key === '+' || e.key === '=') return { zoom: 1 };
  if (e.key === '-' || e.key === '_') return { zoom: -1 };
  if (e.shiftKey || (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight')) return null;
  return { move: e.key === 'ArrowLeft' ? -1 : 1 };
}
