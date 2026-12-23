// 应用: the categories on the left, and beside them the apps in the chosen one;
// every app that was ever used is in one of these lists, or in that of those
// which are not recorded. And the dialog that adds one. Builders only; pages.ts
// owns the state.

import { NONE } from '../data/categories.ts';
import { safeText } from '../data/text.ts';
import { h, type Child } from '../ui/dom.ts';
import { dur } from '../ui/format.ts';
import { icon } from '../ui/icons.ts';
import { appMenu, categoryMenu, key as dot } from '../ui/menu.ts';
import { scene } from '../ui/scene.ts';
import { tile } from '../ui/tile.ts';
import type { DesktopBook } from './book.ts';
import { catalogKey, matchKey, MOST, weak, type AppRow, type CatalogScope, type Choice, type Preferences } from './catalog.ts';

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
  /** Seconds used in the last seven days by shown name; null until known. */
  week: Map<string, number> | null;
  /** The same when the page was opened, by rule: rows keep their place while it stays open. */
  order: Map<string, number>;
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

const exeOf = (a: Choice) => safeText(a.exe, 255);
const identity = (a: Choice) => (weak(a) ? '按文件名识别' : `${a.id[0] === 'p' ? '商店应用' : '应用标识'} ${a.id.slice(1, 7)}`);
const facts = (a: Choice, about: string) => [about || a.hint, a.exe && exeOf(a), identity(a)].filter(Boolean).join(' · ');

/** What the rule's own words mean to someone who never read a manual. */
const PLAIN: Record<string, string> = {
  排除此项: '不记录', 排除整组: '同名的都不记录', 已排除: '已经不记录', 整组已排除: '已经不记录',
  指定此项: '记录', 指定整组: '同名的都记录', 指定其余: '其余的都记录', 已指定: '已经在记录', 部分排除: '已经在记录', 随组停记: '同名的不记录', 存疑停记: '分不清，先不记',
};

/** What a rule leaves open when it does not simply mean all of the app or none of it. */
export function reach(a: AppRow, r: Rule): string {
  if (r.excluded) return weak(a) ? `叫 ${exeOf(a)} 的程序都不记录` : '';
  if (r.partial) return `叫 ${exeOf(a)} 的程序里有不记录的，其余照常`;
  if (r.limited) return `用 ${exeOf(a)} 这个名字运行时不记录，换了名字可能照常`;
  if (r.included || (r.inactive && !r.note)) return '';
  return r.state === '随组停记' ? `叫 ${exeOf(a)} 的程序都不记录，它也一样` : '和不记录的应用同名，分不清，先不记录';
}

interface Row { a: AppRow; r: Rule; key: string }

function finder(query: string, about: (name: string) => string, kind: (id: string) => string): (a: Choice) => boolean {
  const q = catalogKey(query);
  return (a) => !q || [a.name, a.exe, a.hint ?? '', about(a.name), kind(a.category), identity(a)].some((s) => catalogKey(s).includes(q));
}

/** Every list with its apps, the most used first. That of the apps in no category is there while it has any. */
export function tabs(v: Pick<AppsState, 'prefs' | 'scope' | 'order' | 'book'>): { id: Tab; name: string; rows: Row[] }[] {
  const used = (x: Row) => v.order.get(x.key) ?? 0, { kinds } = v.book;
  const all = v.prefs.apps.map((a, i): Row => ({ a, r: v.scope.rules[i]!, key: matchKey(a) })).reverse().sort((x, y) => used(y) - used(x)), on = all.filter((x) => x.r.included);
  return [{ id: 'all', name: '全部', rows: on }, ...[...kinds.all, kinds.of(NONE)].map((c) => ({ id: c.id, name: c.name, rows: on.filter((x) => x.a.category === c.id) })).filter((t) => t.rows.length || t.id !== NONE),
    { id: 'off', name: '不记录', rows: all.filter((x) => !x.r.included) }];
}

/** The list shown; one that is not there any more gives way to all. */
export const tabOf = (v: AppsState) => { const all = tabs(v); return all.find((t) => t.id === v.tab) ?? all[0]!; };

export function row(v: AppsState, { a, r, key }: Row): HTMLElement {
  const name = safeText(a.name), time = v.week?.get(catalogKey(a.name)) ?? 0, note = reach(a, r), title = [facts(a, v.book.about(a.name)), note].filter(Boolean).join('\n');
  const inside = [tile(a.name, 'app', v.book.icon(a.name)), h('span', { class: 'name', title }, name), h('span', { class: 'used', title: '最近 7 天' }, time ? dur(time) : null)];
  // Of what only shares a name with those left out there is nothing to switch.
  const back = r.excluded || r.inactive;
  return h('li', { class: r.included ? null : 'out', 'data-exe': a.exe, 'data-rule': r.state },
    v.open ? h('button', { class: 'open', 'data-app': a.name, 'data-fk': `app:${key}` }, inside) : h('div', { class: 'open' }, inside),
    appMenu(a.name, back, { disabled: v.locked, 'data-fk': `more:${key}` }),
    r.included ? categoryMenu(a.name, a.category, v.book.kinds, { disabled: v.locked, 'data-fk': `cat-of:${key}` })
      : back ? h('button', { class: 'btn', 'data-act': 'restore', 'data-name': a.name, 'data-fk': `rule:${key}`, 'aria-label': `恢复记录 ${name}`, disabled: v.locked }, icon(r.excluded ? 'undo' : 'plus'), r.excluded ? '恢复' : '记录')
        : h('span', { class: 'note', title: note }, '同名的不记录'));
}

/** The chosen list, or whatever was found in any of them. It is drawn alone while someone types, so the search field is never lost. */
export function list(v: AppsState): HTMLElement {
  const all = tabs(v), now = tabOf(v), { id } = now, manual = v.prefs.mode === 'selected', c = v.book.kinds.all.find((x) => x.id === id);
  const found = v.query ? [...all[0]!.rows, ...all.at(-1)!.rows].filter((x) => finder(v.query, v.book.about, (k) => v.book.kinds.of(k).name)(x.a)) : now.rows;
  const shown = found.length < v.limit + 2 ? found : found.slice(0, v.limit), rest = found.length - shown.length;
  // What is used comes by itself; only what shall be left out before that has to be picked.
  const add = c ? { 'data-act': 'fill-cat', 'data-id': id, 'data-fk': 'fill' } : id === 'off' ? { 'data-dact': 'except', 'data-fk': 'except' } : manual && id === 'all' ? { 'data-dact': 'add', 'data-fk': 'add' } : null;
  const head = v.query ? h('h2', { role: 'status' }, found.length ? `找到 ${found.length} 个` : '没找到')
    : [h('h2', null, c ? dot(c) : null, now.name), c ? h('button', { class: 'btn bare', 'data-act': 'edit-cat', 'data-id': id, 'data-fk': 'edit-cat', disabled: v.locked }, '修改') : null,
      add ? h('button', { class: `btn${!shown.length && id !== 'off' ? ' solid' : ''}`, ...add, disabled: v.locked }, icon('plus'), '添加') : null];
  return h('section', { id: 'list' }, h('header', null, head), shown.length ? h('ol', { class: 'grid' }, shown.map((x) => row(v, x)))
    : v.query ? null : h('p', { class: 'note', role: 'status' }, id === 'off' ? '没有' : manual && id === 'all' ? '还没选应用' : '还没有应用'),
  rest ? h('button', { class: 'link rest', 'data-dact': 'more', 'data-fk': 'more' }, `另外 ${rest} 个`, icon('down')) : null);
}

export function searchBox(value: string, disabled = false): HTMLElement {
  return h('label', { class: 'box find' }, icon('search'), h('input', { type: 'search', 'aria-label': '查找应用', placeholder: '查找', value, autocomplete: 'off', spellcheck: 'false', 'data-dact': 'search', 'data-fk': 'search', disabled }));
}

export const notice = (text: string | null): HTMLElement | null => (text ? h('p', { class: 'notice', role: 'alert' }, icon('warn'), text) : null);

export function appsPage(v: AppsState, why: string | null): HTMLElement {
  const all = tabs(v), now = v.query ? null : tabOf(v).id, { kinds } = v.book;
  const to = ({ id, name, rows }: (typeof all)[number]) => h('button', { class: id === 'off' ? 'apart' : null, 'data-dact': 'tab', 'data-tab': id, 'data-fk': `tab:${id}`, 'aria-pressed': String(now === id) },
    id === 'all' || id === 'off' ? null : dot(kinds.of(id)), h('span', { title: name }, name), rows.length ? h('i', null, rows.length) : null);
  return h('main', { class: 'apps', id: 'app' }, scene(null, h('h1', { class: 'unseen' }, '应用')),
    h('div', { class: 'below' }, h('div', { class: 'side' }, v.prefs.apps.length > FEW || v.query ? searchBox(v.query) : null,
      h('div', { class: 'shelves', role: 'group', 'aria-label': '分类' }, all.slice(0, -1).map(to),
        h('button', { class: 'new', 'data-act': 'new-cat', 'data-fk': 'new-cat', disabled: v.locked || kinds.all.length >= MOST }, icon('plus'), h('span', null, '新分类')), to(all.at(-1)!))),
    h('div', { class: 'shelf' }, notice(why), list(v))));
}

/** While the settings are read for the first time: the page's shape without any of them. */
export function waiting(kind: 'apps' | 'settings' | 'consent', step: string): HTMLElement {
  const says = step === 'grant' ? '正在开始记录' : '正在读取';
  return h('main', { class: kind, id: 'app', 'aria-busy': 'true', 'data-wait': step }, scene(null, h('p', { class: 'unseen', role: 'status' }, says)),
    h('div', { class: 'below', 'aria-hidden': 'true' }, kind === 'apps' ? [h('div', { class: 'side' }, h('div', { class: 'shelves' }, Array.from({ length: 7 }, () => h('b')))),
      h('div', { class: 'shelf' }, h('ol', { class: 'grid' }, Array.from({ length: 10 }, () => h('li', null, h('div', { class: 'open' }, h('span', { class: 'tile' }), h('b'))))))] : null));
}

/** The settings could not be read or did not add up. */
export function unread(kind: 'apps' | 'settings' | 'consent'): HTMLElement {
  return h('main', { class: kind, id: 'app' },
    scene(null, h('h1', { class: 'msg', role: 'alert' }, h('strong', { class: 'word' }, '没读到现在的设置'), h('button', { class: 'btn', 'data-dact': 'reload-settings', 'data-fk': 'reload' }, icon('retry'), '重新读取'))),
    h('div', { class: 'below' }));
}

const SOURCES: [Source, string][] = [['running', '正在运行的'], ['system', '开始菜单里的'], ['file', '选一个 .exe…']];

/** The picker's changing part; its title and search field stay in place. */
export function found(p: Picker, scope: CatalogScope | null): HTMLElement {
  const hit = finder(p.query, () => '', () => ''), rows = p.results.filter(hit), shown = rows.slice(0, 60);
  /** What is there twice needs more words to tell apart. */
  const same = (a: Choice) => p.results.filter((x) => catalogKey(x.name) === catalogKey(a.name) && catalogKey(x.exe) === catalogKey(a.exe)).length > 1;
  const brief = (a: Choice) => (weak(a) || !a.exe || same(a) ? facts(a, '') : [a.hint, exeOf(a)].filter(Boolean).join(' · '));
  const body: Child = p.pending ? h('p', { class: 'note', role: 'status' }, '正在读取…')
    : p.error ? h('p', { class: 'note', role: 'alert' }, p.error)
      : !p.source ? null : !rows.length ? h('p', { class: 'note', role: 'status' }, '没找到')
        : h('ol', null, shown.map((a) => {
          const i = p.results.indexOf(a), o = scope?.option(a, p.action), limited = o?.note ? `用 ${exeOf(a)} 这个名字运行时不记录` : '';
          return h('li', { class: 'app', 'data-exe': a.exe }, tile(a.name, 'app'), h('div', { class: 'who' }, h('b', { class: 'name', title: safeText(a.name) }, safeText(a.name)), h('small', { title: facts(a, '') }, brief(a)), limited ? h('small', null, limited) : null),
            o ? h('button', { class: `btn${o.disabled ? ' bare' : ''}`, 'data-dact': 'choose', 'data-i': i, 'data-fk': `choice:${i}`, disabled: o.disabled }, PLAIN[o.label] ?? o.label) : h('span', { class: 'btn', 'aria-disabled': 'true' }, '正在保存…'));
        }), rows.length > shown.length ? h('li', { class: 'note' }, `还有 ${rows.length - shown.length} 个`) : null);
  return h('div', { class: 'found' }, notice(p.notice), body);
}

export function pickerDialog(p: Picker, scope: CatalogScope | null): HTMLDialogElement {
  return h('dialog', { class: `pick${p.source ? ' full' : ''}`, 'aria-labelledby': 'pick-h' },
    h('header', null, h('h2', { id: 'pick-h' }, p.action === 'exclude' ? '不记录哪个应用？' : '记录哪个应用？'), h('button', { class: 'ico', 'data-dact': 'close-picker', 'data-fk': 'close-picker', 'aria-label': '关闭' }, icon('close'))),
    h('div', { class: 'seg', role: 'group', 'aria-label': '从哪里找' }, SOURCES.map(([id, label]) => h('button', { 'data-dact': 'source', 'data-source': id, 'data-fk': id, 'aria-pressed': String(id === p.source), disabled: p.pending }, label))),
    p.results.length > FEW ? searchBox(p.query) : null, found(p, scope));
}

export function askWiden(paused: boolean): HTMLDialogElement {
  return h('dialog', { class: 'ask', 'aria-labelledby': 'ask-h' }, h('h2', { id: 'ask-h' }, '以后用到的应用都记录？'),
    h('p', null, `新装的应用和浏览器的无痕窗口也算在内，不记录的除外。数据只存在这台电脑上。${paused ? '现在还暂停着，要自己点“继续”。' : ''}`),
    h('div', { class: 'acts' }, h('button', { class: 'btn', 'data-dact': 'cancel-expand', 'data-fk': 'cancel-expand' }, '先不改'), h('button', { class: 'btn solid', 'data-dact': 'accept', 'data-fk': 'accept' }, '同意，都记录')));
}
