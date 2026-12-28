// What the user does to correct recorded time: from the menu of a row of 时间轴,
// from a part of it, and from the list of a day's changes. It asks the
// questions, sends the change and says what became of it.

import { onDay, pieces, secondsIn, takenBy, type Correction, type Group, type Span } from '../data/edits.ts';
import { dayRange, type DayModel } from '../data/model.ts';
import { plural } from '../i18n/plural.ts';
import { both, words } from '../i18n/words.ts';
import { h, type Child } from '../ui/dom.ts';
import { dayName, fmtDur, safeText } from '../ui/format.ts';
import { icon } from '../ui/icons.ts';
import { targetOf, type Target } from '../ui/line-edit.ts';
import { partEditor } from '../ui/part-editor.ts';
import { dress, tile } from '../ui/tile.ts';
import type { Toast } from '../ui/toast.ts';
import { FEW } from './apps-view.ts';
import type { DesktopBook } from './book.ts';
import { MOST_TOGETHER, type Edits } from './edits.ts';
import type { Names } from './names.ts';
import { pickList } from './pick-list.ts';

const t = words({
  undone: both('撤销了', 'Undone'),
  tooMany: both('这一行太碎了，选“全部”再改', 'This row has too many pieces. Select “All” and try again'),
  changed: both((much: string, name: string) => `${much}改成了 ${name}`, (much: string, name: string) => `Changed ${much} to ${name}`),
  deleted: both((what: string) => `删掉了 ${what}`, (what: string) => `Deleted ${what}`),
  gone: both('删掉了', 'Deleted'),
  became: both((name: string) => `改成 ${name}`, (name: string) => `Changed to ${name}`),
  undo: both('撤销', 'Undo'),
  undoOf: both((what: string) => `撤销：${what}`, (what: string) => `Undo: ${what}`),
  noList: both('没读到应用名单，再试一次', 'Couldn’t read the app list. Try again'),
  cancel: both('取消', 'Cancel'),
  notFound: both('没找到', 'Nothing found'),
  noOther: both('没有别的应用', 'No other apps'),
  which: both('改成哪个应用？', 'Change to which app?'),
  parts: both((n: number) => `${n} 段`, (n: number) => plural(n, 'part', 'parts')),
  unread: both('没读出来，再试一次', 'Couldn’t load. Try again'),
  done: both('完成', 'Done'),
  already: both('改过的已经撤销了', 'Those changes were already undone'),
  title: both((day: string) => `${day}改过的`, (day: string) => `Changes on ${day}`),
});

export interface EditDeeds {
  /** Puts an open question or editor away. */
  close(): void;
  destroy(): void;
}

export interface EditDesk {
  edits: Edits;
  book: DesktopBook;
  names: Names;
  toast: Toast;
  /** Where the focus is to go once what it is on is gone. */
  aim(keys: string[]): void;
}

/** The app that time is given to; null takes it out. */
type Taker = { key: string; name: string } | null;

const short = (name: string) => safeText(name, 24);

/** The apps the day counts in these stretches. */
const appsIn = (day: DayModel, uses: readonly Span[]) => [...new Set(day.snapshot.timeline.filter((x) => uses.some(([a, b]) => x.start.t < b && x.end.t > a)).map((x) => x.own.app.name))];

export function createEditDeeds(root: HTMLElement, { edits, book, names, toast, aim }: EditDesk): EditDeeds {
  let dialog: HTMLDialogElement | null = null, editor: { el: HTMLElement; row: HTMLElement } | null = null;
  /** One change at a time; and the times everything was put away, for what waited. */
  let busy = false, away = 0, stopped = false;

  // ---------- what is open ----------
  function closeDialog(): void {
    const box = dialog;
    dialog = null;
    box?.close();
    box?.remove();
  }
  function open(kind: string, title: string, ...inside: Child[]): HTMLDialogElement {
    closeDialog();
    const box = dialog = h('dialog', { class: kind, 'aria-labelledby': 'edit-h' }, h('h2', { id: 'edit-h' }, title), inside);
    // Escape, too, puts it away without a change.
    box.addEventListener('close', () => { box.remove(); if (dialog === box) dialog = null; });
    root.append(box);
    box.showModal();
    return box;
  }
  function closeEditor(): void {
    if (!editor) return;
    const { el, row } = editor;
    editor = null;
    const had = el.contains(document.activeElement);
    el.remove();
    if (had) row.querySelector<HTMLElement>('.dots')?.focus({ preventScroll: true });
  }
  function close(): void {
    away++;
    closeDialog();
    closeEditor();
  }

  // ---------- the changes ----------
  async function undo(made: readonly Correction[]): Promise<void> {
    toast.hide();
    const why = await edits.undo(made);
    if (!stopped) toast.say(why ?? t.undone);
  }

  async function change(target: Target, uses: Span[], to: Taker): Promise<void> {
    const stretches = pieces(target.day, uses), seconds = secondsIn(uses);
    closeEditor();
    if (!stretches.length || busy) return;
    if (stretches.length > MOST_TOGETHER) { toast.say(t.tooMany); return; }
    busy = true;
    toast.hide();
    const at = target.uses[0]![0];
    // The row may be gone or be another one then; the line under them is there.
    aim([`edit:${at}`, `it:${at}`, 'edits']);
    const done = await edits.add(target.rev, stretches, to?.key ?? '');
    busy = false;
    if (stopped) return;
    if ('why' in done) { toast.say(done.why); return; }
    toast.say(to ? t.changed(fmtDur(seconds), short(to.name)) : t.deleted(fmtDur(seconds)),
      done.made.length ? { label: t.undo, run: () => void undo(done.made) } : undefined);
  }

  /** Another app for these uses, the longest used first. */
  async function pick(target: Target, uses: Span[]): Promise<void> {
    const then = ++away;
    toast.hide();
    await names.want(Infinity);
    if (stopped || dialog || away !== then) return;
    if (!names.counted) { toast.say(t.noList); return; }
    const mine = appsIn(target.day, uses);
    // The one app all of it is already would change nothing.
    const others = book.entries().filter((e) => e.key && !(mine.length === 1 && mine[0] === e.name)).sort((a, b) => b.seconds - a.seconds);
    const cancel = h('button', { class: 'btn', type: 'button', 'data-fk': 'cancel-take' }, t.cancel);
    const list = pickList(others.length ? t.notFound : t.noOther, () => {}, (id) => {
      const to = others.find((e) => e.id === id);
      closeDialog();
      if (to?.key) void change(target, uses, { key: to.key, name: to.name });
    });
    list.show(others.map((e) => ({ id: e.id, name: e.name, tile: tile(e.name, 'app', book.icon(e.name)), also: [book.about(e.name), ...e.parts.map((p) => p.name)],
      note: e.seconds ? h('small', { class: 'spent' }, fmtDur(e.seconds)) : null })));
    cancel.addEventListener('click', closeDialog);
    const many = others.length > FEW;
    const box = open(`pick many take${many ? ' full' : ''}`, t.which, many ? h('label', { class: 'box find' }, icon('search'), list.search) : null, list.el, h('div', { class: 'acts' }, cancel));
    const off = book.listen((name, src) => { if (name && src) dress(box, name, src); });
    box.addEventListener('close', off);
    book.want(others.map((e) => e.name));
    (many ? list.search : list.first() ?? cancel).focus();
  }

  function part(row: HTMLElement, target: Target): void {
    away++;
    closeEditor();
    // An old message would lie over the editor's buttons on a small window.
    toast.hide();
    const made = partEditor(target.day, target.uses, (act, uses) => {
      if (act === 'remove') void change(target, uses, null); else void pick(target, uses);
    }, closeEditor);
    row.append(made.el);
    editor = { el: made.el, row };
    made.focus();
    made.el.scrollIntoView({ block: 'nearest' });
  }

  // ---------- the day's changes ----------
  async function log(target: Target): Promise<void> {
    const then = ++away, { day } = target;
    toast.hide();
    closeEditor();
    const read = await edits.read();
    if (stopped || dialog || away !== then) return;
    if (!read) { toast.say(t.unread); return; }

    const list = h('ul', { class: 'changes' }), said = h('p', { class: 'said', role: 'status' });
    const done = h('button', { class: 'btn', type: 'button', 'data-fk': 'log-done' }, t.done);
    const windows = day.snapshot.zone ?? [], from = windows[0]?.start ?? 0, to = windows[windows.length - 1]?.end ?? Infinity;
    const when = (g: Group) => dayRange(day, day.at(Math.max(g.start, from)), day.at(Math.min(g.end, to)));

    function row(g: Group): HTMLElement {
      const was = g.app ? '' : takenBy(g, day.snapshot.corrections?.taken ?? []);
      const what = g.app ? t.became(short(g.name)) : was ? t.deleted(short(was)) : t.gone, time = when(g);
      const back = h('button', { class: 'btn', type: 'button', 'data-fk': `undo:${g.entries[0]!.id}`, 'aria-label': t.undoOf(`${time} ${what}`), disabled: !edits.can || busy }, t.undo);
      back.addEventListener('click', () => void take(g));
      return h('li', null, h('span', { class: 'when' }, time, g.entries.length > 1 ? h('small', null, t.parts(g.entries.length)) : null), h('span', { class: 'what' }, what), back);
    }
    const draw = () => list.replaceChildren(...onDay(day, edits.list).map(row));
    async function take(g: Group): Promise<void> {
      if (busy) return;
      busy = true;
      said.textContent = '';
      const at = [...list.querySelectorAll('button')].findIndex((b) => b.dataset.fk === `undo:${g.entries[0]!.id}`);
      for (const b of list.querySelectorAll('button')) b.disabled = true;
      const why = await edits.undo(g.entries);
      busy = false;
      if (stopped) return;
      if (!box.isConnected) { toast.say(why ?? t.undone); return; }
      draw();
      const left = [...list.querySelectorAll('button')];
      if (!left.length) { closeDialog(); toast.say(why ?? t.undone); return; }
      said.textContent = why ?? t.undone;
      (left[Math.min(at, left.length - 1)] ?? done).focus();
    }

    draw();
    if (!list.childElementCount) { toast.say(t.already); return; }
    done.addEventListener('click', closeDialog);
    const box = open('ask changed', t.title(dayName(day.date, day.date)), list, said, h('div', { class: 'acts' }, done));
    (list.querySelector<HTMLElement>('button:enabled') ?? done).focus();
  }

  // ---------- events ----------
  const life = new AbortController();
  root.addEventListener('click', (e) => {
    const el = (e.target as Element).closest<HTMLButtonElement>('button[data-edit]');
    if (!el || el.disabled) return;
    el.closest<HTMLElement>('[popover]')?.hidePopover();
    const target = targetOf(el), act = el.dataset.edit;
    if (!target) return;
    if (act === 'log') void log(target);
    else if (busy) return;
    else if (act === 'part') part(el.closest('li')!, target);
    else if (act === 'to') void pick(target, target.uses);
    else if (act === 'remove') void change(target, target.uses, null);
  }, { signal: life.signal });

  return { close, destroy() { stopped = true; close(); life.abort(); } };
}
