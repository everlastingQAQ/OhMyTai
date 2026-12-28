// 应用: the categories on the left, and beside them the apps in the chosen one;
// every app that was ever used is in one of these lists, or in that of those
// which are not recorded, also one known from history only; names that are one
// app are one row. And the dialog that adds one. Builders only; pages.ts owns
// the state.

import { NONE } from '../data/categories.ts';
import { safeText } from '../data/text.ts';
import { plural } from '../i18n/plural.ts';
import { both, words } from '../i18n/words.ts';
import { h, type Child } from '../ui/dom.ts';
import { dur } from '../ui/format.ts';
import { icon } from '../ui/icons.ts';
import { appMenu, categoryMenu, key as dot } from '../ui/menu.ts';
import { scene } from '../ui/scene.ts';
import { tile } from '../ui/tile.ts';
import type { DesktopBook } from './book.ts';
import { catalogKey, MOST, weak, type AppRow, type CatalogScope, type Choice, type Preferences } from './catalog.ts';
import { listed, partly, type Entry } from './entries.ts';

type Rule = CatalogScope['rules'][number];
export type Source = 'running' | 'system' | 'file';
/** All of them, those that are not recorded, or a category by its ID. */
export type Tab = 'all' | 'off' | (string & {});

export interface AppsState {
  prefs: Preferences;
  scope: CatalogScope;
  /** Nothing can be changed right now. */
  locked: boolean;
  /** There are pages of single apps to go to. */
  open: boolean;
  /** Every app there is to list. */
  entries: Entry[];
  /** Their seconds when the page was opened, by entry: rows keep their place while it stays open. */
  order: Map<string, number>;
  /** Names can be merged here. */
  merging: boolean;
  tab: Tab;
  query: string;
  limit: number;
  book: DesktopBook;
}

export interface Picker {
  action: 'exclude' | 'select';
  source: Source | null;
  results: Choice[];
  query: string;
  pending: boolean;
  error: string | null;
  /** Why the last choice did not go through. */
  notice: string | null;
}

/** Rows shown before the rest folds, and more each time it is asked. */
export const PAGE = 40;
/** That many are found faster by looking than by typing. */
export const FEW = 8;

const t = words({
  byFile: both('按文件名识别', 'Identified by file name'),
  storeApp: both((id: string) => `商店应用 ${id}`, (id: string) => `Store app ${id}`),
  appId: both((id: string) => `应用标识 ${id}`, (id: string) => `App ID ${id}`),

  dont: both('不记录', 'Don’t record'),
  dontAll: both('同名的都不记录', 'Don’t record any with this name'),
  notRecorded: both('已经不记录', 'Not recorded'),
  record: both('记录', 'Record'),
  recordAll: both('同名的都记录', 'Record all with this name'),
  recordRest: both('其余的都记录', 'Record the rest'),
  recorded: both('已经在记录', 'Already recorded'),
  sameName: both('同名的不记录', 'Not recorded (same name)'),
  unsure: both('分不清，先不记', 'Unclear, not recorded'),

  allOut: both((exe: string) => `叫 ${exe} 的程序都不记录`, (exe: string) => `No program named ${exe} is recorded`),
  someOut: both((exe: string) => `叫 ${exe} 的程序里有不记录的，其余照常`, (exe: string) => `Some programs named ${exe} aren’t recorded; the rest are`),
  limited: both((exe: string) => `用 ${exe} 这个名字运行时不记录，换了名字可能照常`, (exe: string) => `Not recorded when running as ${exe}; may be recorded under another name`),
  allOutToo: both((exe: string) => `叫 ${exe} 的程序都不记录，它也一样`, (exe: string) => `No program named ${exe} is recorded, this one included`),
  shares: both('和不记录的应用同名，分不清，先不记录', 'Shares a name with an app that isn’t recorded, so it isn’t recorded either'),

  all: both('全部', 'All'),
  offTab: both('不记录', 'Not recorded'),
  history: both('历史记录', 'From past records'),
  includes: both((names: string[]) => `包含 ${names.join('、')}`, (names: string[]) => `Includes ${names.join(', ')}`),
  names: both((n: number) => `${n} 个名字`, (n: number) => plural(n, 'name', 'names')),
  partly: both('部分不记录', 'Partly recorded'),
  total: both('一共', 'Total'),
  recordOne: both((name: string) => `记录 ${name}`, (name: string) => `Record ${name}`),
  recordAgainOne: both((name: string) => `恢复记录 ${name}`, (name: string) => `Record ${name} again`),
  again: both('恢复', 'Record again'),

  found: both((n: number) => `找到 ${n} 个`, (n: number) => `${n} found`),
  nothing: both('没找到', 'Nothing found'),
  edit: both('修改', 'Edit'),
  sort: both('整理', 'Sort'),
  add: both('添加', 'Add'),
  none: both('没有', 'None'),
  noPicked: both('还没选应用', 'No apps picked yet'),
  noApps: both('还没有应用', 'No apps yet'),
  moreRows: both((n: number) => `另外 ${n} 个`, (n: number) => `${n} more`),
  findApp: both('查找应用', 'Find an app'),
  find: both('查找', 'Find'),
  apps: both('应用', 'Apps'),
  categories: both('分类', 'Categories'),
  newCategory: both('新分类', 'New category'),

  starting: both('正在开始记录', 'Starting recording'),
  reading: both('正在读取', 'Loading'),
  unread: both('没读到现在的设置', 'Couldn’t load the current settings'),
  reload: both('重新读取', 'Reload'),

  running: both('正在运行的', 'Running'),
  startMenu: both('开始菜单里的', 'Start menu'),
  file: both('选一个 .exe…', 'Choose an .exe…'),
  loading: both('正在读取…', 'Loading…'),
  asFile: both((exe: string) => `用 ${exe} 这个名字运行时不记录`, (exe: string) => `Not recorded when running as ${exe}`),
  saving: both('正在保存…', 'Saving…'),
  moreFound: both((n: number) => `还有 ${n} 个`, (n: number) => `${n} more`),
  askOut: both('不记录哪个应用？', 'Which app shouldn’t be recorded?'),
  askIn: both('记录哪个应用？', 'Which app should be recorded?'),
  close: both('关闭', 'Close'),
  where: both('从哪里找', 'Where to look'),

  widen: both('以后用到的应用都记录？', 'Record every app you use from now on?'),
  widenSay: both('新装的应用和浏览器的无痕窗口也算在内，不记录的除外。数据只存在这台电脑上。', 'Newly installed apps and private browser windows are included, except apps not recorded. The data is kept only on this computer.'),
  widenPaused: both('现在还暂停着，要自己点“继续”。', ' Recording is still paused; you have to select Resume yourself.'),
  notNow: both('先不改', 'Not now'),
  agree: both('同意，都记录', 'Agree and record all'),
});

const exeOf = (a: Choice) => safeText(a.exe, 255);
const identity = (a: Choice) => (weak(a) ? t.byFile : (a.id[0] === 'p' ? t.storeApp : t.appId)(a.id.slice(1, 7)));
const facts = (a: Choice, about: string) => [about || a.hint, a.exe && exeOf(a), identity(a)].filter(Boolean).join(' · ');

/** What the rule's own words mean to someone who never read a manual. */
const PLAIN: Record<string, () => string> = {
  排除此项: () => t.dont, 排除整组: () => t.dontAll, 已排除: () => t.notRecorded, 整组已排除: () => t.notRecorded,
  指定此项: () => t.record, 指定整组: () => t.recordAll, 指定其余: () => t.recordRest, 已指定: () => t.recorded, 部分排除: () => t.recorded, 随组停记: () => t.sameName, 存疑停记: () => t.unsure,
};

/** What a rule leaves open when it does not simply mean all of the app or none of it. */
export function reach(a: AppRow, r: Rule): string {
  if (r.excluded) return weak(a) ? t.allOut(exeOf(a)) : '';
  if (r.partial) return t.someOut(exeOf(a));
  if (r.limited) return t.limited(exeOf(a));
  if (r.included || (r.inactive && !r.note)) return '';
  return r.state === '随组停记' ? t.allOutToo(exeOf(a)) : t.shares;
}

function finder(query: string, about: (name: string) => string, kind: (id: string) => string): (a: Choice) => boolean {
  const q = catalogKey(query);
  return (a) => !q || [a.name, a.exe, a.hint ?? '', about(a.name), kind(a.category), identity(a)].some((s) => catalogKey(s).includes(q));
}

/** By its own words and by every name merged into it. */
function sought(query: string, v: Pick<AppsState, 'book'>): (e: Entry) => boolean {
  const q = catalogKey(query), own = finder(query, v.book.about, () => '');
  return (e) => !q || [e.name, v.book.kinds.of(e.category).name, v.book.about(e.name), ...e.parts.map((p) => p.name)].some((s) => catalogKey(s).includes(q)) || e.rows.some((x) => own(x.a));
}

/** Every list with its apps, the most used first. That of the apps in no category is there while it has any. */
export function tabs(v: Pick<AppsState, 'entries' | 'order' | 'book'>): { id: Tab; name: string; rows: Entry[] }[] {
  const used = (e: Entry) => v.order.get(e.id) ?? 0, { kinds } = v.book;
  const all = v.entries.slice().sort((x, y) => used(y) - used(x)), on = all.filter(listed);
  return [{ id: 'all', name: t.all, rows: on }, ...[...kinds.all, kinds.of(NONE)].map((c) => ({ id: c.id, name: c.name, rows: on.filter((e) => e.category === c.id) })).filter((tab) => tab.rows.length || tab.id !== NONE),
    { id: 'off', name: t.offTab, rows: all.filter((e) => !listed(e)) }];
}

/** The list shown; one that is not there any more gives way to all. */
export const tabOf = (v: AppsState) => { const all = tabs(v); return all.find((tab) => tab.id === v.tab) ?? all[0]!; };

export function row(v: AppsState, e: Entry): HTMLElement {
  const own = e.row, name = safeText(e.name), note = own ? reach(own.a, own.r) : '', some = partly(e) && listed(e);
  /** The word for recording a merged app again. */
  const resume = e.parts.length ? v.book.gaps(e.id)?.resume ?? null : null;
  const title = [own ? facts(own.a, v.book.about(e.name)) : t.history, e.parts.length ? t.includes(e.parts.map((p) => safeText(p.name))) : '', note].filter(Boolean).join('\n');
  const also = e.parts.length ? [t.names(e.parts.length + 1), some ? t.partly : ''].filter(Boolean).join(' · ') : '';
  const inside = [tile(e.name, 'app', v.book.icon(e.name)), h('span', { class: 'who' }, h('span', { class: 'name', title }, name), also ? h('small', { title }, also) : null),
    h('span', { class: 'used', title: t.total }, e.seconds ? dur(e.seconds) : null)];
  // Of what only shares a name with those left out there is nothing to switch.
  const out = !listed(e), back = out && e.rows.every((x) => x.r.excluded || x.r.inactive), excluded = e.rows.some((x) => x.r.excluded), fk = e.id;
  const offers = { rename: !!own, merge: v.merging, split: v.merging && e.parts.length > 0, restore: some && (resume ?? false), exclude: !!own && !back };
  return h('li', { class: out ? 'out' : null, 'data-exe': own?.a.exe ?? null, 'data-rule': own?.r.state ?? null },
    v.open ? h('button', { class: 'open', 'data-app': e.name, 'data-fk': `app:${fk}` }, inside) : h('div', { class: 'open' }, inside),
    offers.rename || offers.merge ? appMenu(e.name, offers, { disabled: v.locked, 'data-fk': `more:${fk}` }, e.id) : null,
    !out ? categoryMenu(e.name, e.category, v.book.kinds, { disabled: v.locked, 'data-fk': `cat-of:${fk}`, 'data-key': e.id })
      : back ? h('button', { class: 'btn', 'data-act': 'restore', 'data-name': e.name, 'data-key': e.id, 'data-fk': `rule:${fk}`, 'aria-label': (resume === '记录' ? t.recordOne : t.recordAgainOne)(name), disabled: v.locked }, icon(excluded && resume !== '记录' ? 'undo' : 'plus'), excluded && resume !== '记录' ? t.again : t.record)
        : h('span', { class: 'note', title: note }, t.sameName));
}

/** The rows of the chosen list, or whatever was found in any of them. */
export function inList(v: AppsState): Entry[] {
  if (!v.query) return tabOf(v).rows;
  const all = tabs(v);
  return [...all[0]!.rows, ...all.at(-1)!.rows].filter(sought(v.query, v));
}

/** It is drawn alone while someone types, so the search field is never lost. */
export function list(v: AppsState): HTMLElement {
  const all = tabs(v), now = tabOf(v), { id } = now, manual = v.prefs.mode === 'selected', c = v.book.kinds.all.find((x) => x.id === id);
  const found = inList(v);
  const shown = found.length < v.limit + 2 ? found : found.slice(0, v.limit), rest = found.length - shown.length;
  // What is used comes by itself; only what shall be left out before that has to be picked.
  const add = c ? { 'data-act': 'fill-cat', 'data-id': id, 'data-fk': 'fill' } : id === 'off' ? { 'data-dact': 'except', 'data-fk': 'except' } : manual && id === 'all' ? { 'data-dact': 'add', 'data-fk': 'add' } : null;
  const head = v.query ? h('h2', { role: 'status' }, found.length ? t.found(found.length) : t.nothing)
    : [h('h2', null, c ? dot(c) : null, now.name), c ? h('button', { class: 'btn bare', 'data-act': 'edit-cat', 'data-id': id, 'data-fk': 'edit-cat', disabled: v.locked }, t.edit) : null,
      // Many at once, in the two piles of what nobody has sorted yet.
      (id === NONE || id === 'Other') && v.merging && now.rows.length ? h('button', { class: 'btn', 'data-act': 'sort', 'data-id': id, 'data-fk': 'sort', disabled: v.locked }, t.sort) : null,
      add ? h('button', { class: `btn${!shown.length && id !== 'off' ? ' solid' : ''}`, ...add, disabled: v.locked }, icon('plus'), t.add) : null];
  return h('section', { id: 'list' }, h('header', null, head), shown.length ? h('ol', { class: 'grid' }, shown.map((x) => row(v, x)))
    : v.query ? null : h('p', { class: 'note', role: 'status' }, id === 'off' ? t.none : manual && id === 'all' ? t.noPicked : t.noApps),
  rest ? h('button', { class: 'link rest', 'data-dact': 'more', 'data-fk': 'more' }, t.moreRows(rest), icon('down')) : null);
}

export function searchBox(value: string, disabled = false): HTMLElement {
  return h('label', { class: 'box find' }, icon('search'), h('input', { type: 'search', 'aria-label': t.findApp, placeholder: t.find, value, autocomplete: 'off', spellcheck: 'false', 'data-dact': 'search', 'data-fk': 'search', disabled }));
}

export const notice = (text: string | null): HTMLElement | null => (text ? h('p', { class: 'notice', role: 'alert' }, icon('warn'), text) : null);

export function appsPage(v: AppsState, why: string | null): HTMLElement {
  const all = tabs(v), now = v.query ? null : tabOf(v).id, { kinds } = v.book;
  const to = ({ id, name, rows }: (typeof all)[number]) => h('button', { class: id === 'off' ? 'apart' : null, 'data-dact': 'tab', 'data-tab': id, 'data-fk': `tab:${id}`, 'aria-pressed': String(now === id) },
    id === 'all' || id === 'off' ? null : dot(kinds.of(id)), h('span', { title: name }, name), rows.length ? h('i', null, rows.length) : null);
  return h('main', { class: 'apps', id: 'app' }, scene(null, h('h1', { class: 'unseen' }, t.apps)),
    h('div', { class: 'below' }, h('div', { class: 'side' }, v.entries.length > FEW || v.query ? searchBox(v.query) : null,
      h('div', { class: 'shelves', role: 'group', 'aria-label': t.categories }, all.slice(0, -1).map(to),
        h('button', { class: 'new', 'data-act': 'new-cat', 'data-fk': 'new-cat', disabled: v.locked || kinds.all.length >= MOST }, icon('plus'), h('span', null, t.newCategory)), to(all.at(-1)!))),
    h('div', { class: 'shelf' }, notice(why), list(v))));
}

/** While the settings are read for the first time: the page's shape without any of them. */
export function waiting(kind: 'apps' | 'settings' | 'consent', step: string): HTMLElement {
  const says = step === 'grant' ? t.starting : t.reading;
  return h('main', { class: kind, id: 'app', 'aria-busy': 'true', 'data-wait': step }, scene(null, h('p', { class: 'unseen', role: 'status' }, says)),
    h('div', { class: 'below', 'aria-hidden': 'true' }, kind === 'apps' ? [h('div', { class: 'side' }, h('div', { class: 'shelves' }, Array.from({ length: 7 }, () => h('b')))),
      h('div', { class: 'shelf' }, h('ol', { class: 'grid' }, Array.from({ length: 10 }, () => h('li', null, h('div', { class: 'open' }, h('span', { class: 'tile' }), h('b'))))))] : null));
}

/** The settings could not be read or did not add up. */
export function unread(kind: 'apps' | 'settings' | 'consent'): HTMLElement {
  return h('main', { class: kind, id: 'app' },
    scene(null, h('h1', { class: 'msg', role: 'alert' }, h('strong', { class: 'word' }, t.unread), h('button', { class: 'btn', 'data-dact': 'reload-settings', 'data-fk': 'reload' }, icon('retry'), t.reload))),
    h('div', { class: 'below' }));
}

const SOURCES: [Source, () => string][] = [['running', () => t.running], ['system', () => t.startMenu], ['file', () => t.file]];

/** The picker's changing part; its title and search field stay in place. */
export function found(p: Picker, scope: CatalogScope | null): HTMLElement {
  const hit = finder(p.query, () => '', () => ''), rows = p.results.filter(hit), shown = rows.slice(0, 60);
  /** What is there twice needs more words to tell apart. */
  const same = (a: Choice) => p.results.filter((x) => catalogKey(x.name) === catalogKey(a.name) && catalogKey(x.exe) === catalogKey(a.exe)).length > 1;
  const brief = (a: Choice) => (weak(a) || !a.exe || same(a) ? facts(a, '') : [a.hint, exeOf(a)].filter(Boolean).join(' · '));
  const body: Child = p.pending ? h('p', { class: 'note', role: 'status' }, t.loading)
    : p.error ? h('p', { class: 'note', role: 'alert' }, p.error)
      : !p.source ? null : !rows.length ? h('p', { class: 'note', role: 'status' }, t.nothing)
        : h('ol', null, shown.map((a) => {
          const i = p.results.indexOf(a), o = scope?.option(a, p.action), limited = o?.note ? t.asFile(exeOf(a)) : '';
          return h('li', { class: 'app', 'data-exe': a.exe }, tile(a.name, 'app'), h('div', { class: 'who' }, h('b', { class: 'name', title: safeText(a.name) }, safeText(a.name)), h('small', { title: facts(a, '') }, brief(a)), limited ? h('small', null, limited) : null),
            o ? h('button', { class: `btn${o.disabled ? ' bare' : ''}`, 'data-dact': 'choose', 'data-i': i, 'data-fk': `choice:${i}`, disabled: o.disabled }, PLAIN[o.label]?.() ?? o.label) : h('span', { class: 'btn', 'aria-disabled': 'true' }, t.saving));
        }), rows.length > shown.length ? h('li', { class: 'note' }, t.moreFound(rows.length - shown.length)) : null);
  return h('div', { class: 'found' }, notice(p.notice), body);
}

export function pickerDialog(p: Picker, scope: CatalogScope | null): HTMLDialogElement {
  return h('dialog', { class: `pick${p.source ? ' full' : ''}`, 'aria-labelledby': 'pick-h' },
    h('header', null, h('h2', { id: 'pick-h' }, p.action === 'exclude' ? t.askOut : t.askIn), h('button', { class: 'ico', 'data-dact': 'close-picker', 'data-fk': 'close-picker', 'aria-label': t.close }, icon('close'))),
    h('div', { class: 'seg', role: 'group', 'aria-label': t.where }, SOURCES.map(([id, label]) => h('button', { 'data-dact': 'source', 'data-source': id, 'data-fk': id, 'aria-pressed': String(id === p.source), disabled: p.pending }, label()))),
    p.results.length > FEW ? searchBox(p.query) : null, found(p, scope));
}

export function askWiden(paused: boolean): HTMLDialogElement {
  return h('dialog', { class: 'ask', 'aria-labelledby': 'ask-h' }, h('h2', { id: 'ask-h' }, t.widen),
    h('p', null, `${t.widenSay}${paused ? t.widenPaused : ''}`),
    h('div', { class: 'acts' }, h('button', { class: 'btn', 'data-dact': 'cancel-expand', 'data-fk': 'cancel-expand' }, t.notNow), h('button', { class: 'btn solid', 'data-dact': 'accept', 'data-fk': 'accept' }, t.agree)));
}
