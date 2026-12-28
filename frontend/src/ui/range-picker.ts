// The question for the first and last day of a range. It changes nothing by
// itself: whoever asks hears the two days, or nothing.

import { lengthOf, rangeOf } from '../data/stats.ts';
import { plural } from '../i18n/plural.ts';
import { both, words } from '../i18n/words.ts';
import { calendar } from './calendar.ts';
import { h } from './dom.ts';
import { spanName } from './format.ts';

const t = words({
  chosen: both((what: string, n: number) => `${what} · ${n}天`, (what: string, n: number) => `${what} · ${plural(n, 'day', 'days')}`),
  dated: both((name: string, date: string) => `${name}（${date}）`, (name: string, date: string) => `${name} (${date})`),
  cancel: both('取消', 'Cancel'), show: both('看这段', 'Show range'), pick: both('选日期', 'Pick dates'),
});

export interface PickOptions {
  range: [from: string, to: string];
  first: string | null;
  today: string;
  done(range: [from: string, to: string]): void;
}

/** Opens it over `root`; the answer puts it away, and so does the function returned. */
export function pickRange(root: HTMLElement, { range: [from, to], first, today, done }: PickOptions): () => void {
  const said = h('p', { class: 'data-range', role: 'status' });
  const tell = ([a, b]: [string, string]) => {
    const { name, more } = spanName(rangeOf(a, b, today), today), n = lengthOf({ from: a, to: b });
    said.textContent = t.chosen(more && n === 1 ? t.dated(name, more) : name, n);
  };
  const cal = calendar({ from, to, first, today, changed: (a, b) => tell([a, b]) });
  const cancel = h('button', { class: 'btn', type: 'button', 'data-fk': 'cancel-range' }, t.cancel), go = h('button', { class: 'btn solid', type: 'button', 'data-fk': 'take-range' }, t.show);
  const box = h('dialog', { class: 'ask range-pick', 'aria-labelledby': 'range-h' }, h('h2', { id: 'range-h' }, t.pick), cal.el, said, h('div', { class: 'acts' }, cancel, go));
  const close = () => { box.close(); box.remove(); };
  cancel.addEventListener('click', close);
  go.addEventListener('click', () => { const chosen = cal.range; close(); done(chosen); });
  // Escape, too, puts it away without a change.
  box.addEventListener('close', () => box.remove());
  tell(cal.range);
  root.append(box);
  box.showModal();
  cal.focus();
  return close;
}
