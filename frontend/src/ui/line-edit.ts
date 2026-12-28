// What 时间轴 offers for correcting recorded time: the three dots at the end of
// a row and their menu, the mark of a changed row, and the line under it that
// leads to the day's changes. Views only; desktop/edit-deeds.ts acts on them.

import type { Interval } from '../data/contract.ts';
import { onDay, touched, usesOf, type Correction, type Span } from '../data/edits.ts';
import { dayRange, type DayModel } from '../data/model.ts';
import type { Stretch } from '../data/stretch.ts';
import { plural } from '../i18n/plural.ts';
import { both, words } from '../i18n/words.ts';
import { h } from './dom.ts';
import { safeText } from './format.ts';
import { icon } from './icons.ts';

/** What a host that keeps corrections tells the pages. */
export interface DayEdits {
  /** A change can be made now. */
  readonly can: boolean;
  /** Every correction, the oldest first; empty until read. */
  readonly list: readonly Correction[];
  /** `refused`: a change was turned down as out of date, so what is shown may be an old read. */
  listen(cb: (refused?: boolean) => void): () => void;
}

/** What a row or the line stands for, as it was drawn. */
export interface Target {
  day: DayModel;
  /** The counted time the row shows, in order. Empty for the line. */
  uses: Span[];
  /** The apps that time is of. */
  apps: string[];
  /** Of the corrections, as the day was read; a change is refused when they have moved on. */
  rev: number;
}

const targets = new WeakMap<Element, Target>();
/** For a control in a row, or the line itself. */
export const targetOf = (el: Element): Target | null => targets.get(el.closest('li.editable') ?? el) ?? null;

const t = words({
  to: both('改成别的应用', 'Change app'),
  part: both('只改一部分', 'Edit part'),
  remove: both('删掉', 'Delete'),
  edited: both('改过', 'Edited'),
  correct: both((what: string) => `改记录：${what}`, (what: string) => `Edit record: ${what}`),
  changes: both((n: number) => `改过 ${n} 处`, (n: number) => plural(n, 'change', 'changes')),
});
const ACTS = ['to', 'part', 'remove'] as const;

/** `own`: the counted time of the day the rows are made of. */
export function editing(edits: DayEdits | null, day: DayModel, own: readonly Interval[]) {
  return {
    /** A row with what can be done with it, where that is possible. */
    row(li: HTMLElement, s: Stretch): HTMLElement {
      if (!edits) return li;
      const mine = usesOf(own, s), uses = mine.map((x): Span => [x.start.t, x.end.t]);
      const row = li.querySelector<HTMLElement>('.it')!, apps = [...new Set(mine.map((x) => x.own.app.name))];
      if (touched(day, uses, apps, edits.list)) {
        row.classList.add('changed');
        row.querySelector('.dur')!.before(h('small', { class: 'edited' }, t.edited));
      }
      if (!edits.can) return li;
      const id = `edit:${s.start.t}`;
      li.classList.add('editable');
      li.append(h('button', { class: 'ico dots', popovertarget: id, 'data-fk': id, 'aria-label': t.correct(`${dayRange(day, s.start, s.end)} ${safeText(s.parts[0]!.name)}`) }, icon('dots')),
        h('div', { class: 'menu', id, popover: '' }, ACTS.map((act, i) => h('button', { 'data-edit': act, autofocus: i === 0 }, t[act]))));
      targets.set(li, { day, uses, apps, rev: day.snapshot.corrections?.rev ?? 0 });
      return li;
    },
    /** The quiet line under a day with changes. */
    foot(): HTMLElement | null {
      const n = edits ? onDay(day, edits.list).length : 0;
      if (!n) return null;
      const line = h('button', { class: 'link edits', 'data-edit': 'log', 'data-fk': 'edits' }, t.changes(n), icon('right'));
      targets.set(line, { day, uses: [], apps: [], rev: day.snapshot.corrections?.rev ?? 0 });
      return line;
    },
  };
}
