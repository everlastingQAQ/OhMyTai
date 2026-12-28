// Desktop-only settings contract. The report continues to consume V2 days.
import { FIVE, NONE, type Category } from '../data/categories.ts';
import { language } from '../i18n/lang.ts';
import { both, words } from '../i18n/words.ts';
import { ConsentTextVersion } from './host.ts';
import { casePairs, nameText } from './app-text.generated.ts';

// Use the host's scalar mapping even on WebViews with a different Unicode
// version. JS whole-string casing is contextual and can expand a scalar.
const lower = new Map<string, string>();
const space = /\p{White_Space}/u;
for (const group of casePairs) {
  const chars = [...group];
  for (let i = 0; i < chars.length; i += 2) lower.set(chars[i]!, chars[i + 1]!);
}

export function catalogKey(value: string): string {
  // Match Go TrimSpace for typed queries too. JS trim also strips U+FEFF,
  // which the host permits at the beginning of an executable name.
  let start = 0, end = value.length;
  while (start < end && space.test(value[start]!)) start++;
  while (end > start && space.test(value[end - 1]!)) end--;
  let key = '';
  for (const ch of value.slice(start, end)) key += lower.get(ch) ?? ch;
  return key;
}

export type Scope = 'automatic' | 'selected';
export interface Choice { id: string; exe: string; name: string; category: string; hint?: string }
export interface AppRow extends Choice { policy: 'Standard' | 'Exclude'; source: 'user' | 'catalog' }
export interface Preferences {
  rev: number;
  mode: Scope;
  granted: boolean;
  paused: boolean;
  autostart: boolean;
  apps: AppRow[];
  /** In the user's order. */
  categories: Category[];
}
export type PolicyAction = 'select' | 'exclude' | 'restore';
export type Change =
  | { action: PolicyAction; id: string; exe: string; name?: string }
  | { action: 'edit'; id: string; exe: string; name: string; category: string };
/** `apps` and `at`: with these in it, and at that place. `restore` takes a removal back, under the name as it is stored. */
export type CategoryEdit =
  | { action: 'add' | 'restore'; id: string; name: string; colour: string; apps?: string[]; at?: number }
  | { action: 'edit'; id: string; name: string; colour: string }
  | { action: 'remove'; id: string };
export type Patch = { change: Change } | { scope: { mode: Scope; accept?: number } } | { autostart: boolean }
  | { category: CategoryEdit } | { categories: { keys: string[]; category: string } }
  /** One rule change for every recorded app among the names merged under `head`. */
  | { group: { action: 'exclude'; head: string } | { action: 'restore' | 'select' | 'unexclude'; head: string; only: string[] } };

/** Why a name is turned down, for someone who is typing one. */
const t = words({
  appEmpty: both('名字不能空着。', 'Enter a name.'),
  appSpaces: both('名字前后不要留空格。', 'Remove the spaces at the start or end.'),
  appChars: both('只能用汉字、字母、数字、空格和 _ + -。', 'Use only letters, numbers, spaces and _ + -.'),
  appLong: both('名字太长了，最多 32 个汉字。', 'That name is too long. It can have up to 96 letters, or 32 Chinese characters.'),
  appTaken: both('已经有应用叫这个名字了，换一个。', 'Another app has this name. Choose a different one.'),
  empty: both('起个名字。', 'Enter a name.'),
  chars: both('有的字符不能用，换一个。', 'Some characters can’t be used. Change them.'),
  long: both('名字太长了，最多 20 个字。', 'That name is too long. Use up to 20 characters.'),
  reserved: both('这个名字不能用，换一个。', 'That name can’t be used. Choose a different one.'),
  exists: both('已经有这个分类了。', 'You already have this category.'),
});

export function nameError(name: string, apps: readonly { name: string }[], index: number): string | null {
  const base = name.replace(/\.exe$/i, '');
  if (!base.trim()) return t.appEmpty;
  if (base !== base.trim()) return t.appSpaces;
  if (!nameText.test(base)) return t.appChars;
  if (new TextEncoder().encode(base).length > 96) return t.appLong;
  const key = catalogKey(name);
  if (apps.some((a, i) => i !== index && catalogKey(a.name) === key)) return t.appTaken;
  return null;
}

/** Words the page itself uses for lists of apps. */
const TAKEN = new Set(['未分类', '全部', '不记录']);
/** Those of an English page, which bind only what is typed while it is English, as settings/words.go has them. */
const RESERVED = new Set(['uncategorized', 'all', 'not recorded']);
/** The user's own ones; the page makes them up. */
const OWN = /^k[0-9a-f]{8}$/;
/** As many as there can be. */
export const MOST = 64;

/** Why a category cannot be called `name`. `id`: the one that is to be, so its own name is not in the way. */
export function categoryError(name: string, all: readonly Category[], id: string | null): string | null {
  if (!name) return t.empty;
  if (!/^[\p{L}\p{M}\p{N}\p{P}\p{S} \u200d]+$/u.test(name)) return t.chars;
  if ([...name].length > 20) return t.long;
  if (TAKEN.has(name) || (language() === 'en' && RESERVED.has(name.toLowerCase()))) return t.reserved;
  if (all.some((c) => c.id !== id && catalogKey(c.name) === catalogKey(name))) return t.exists;
  return null;
}

/** An ID nothing has yet. */
export function newId(all: readonly Category[]): string {
  for (;;) {
    const id = `k${crypto.getRandomValues(new Uint32Array(1))[0]!.toString(16).padStart(8, '0')}`;
    if (!all.some((c) => c.id === id)) return id;
  }
}

function object(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}
export function validHint(value: unknown): value is string {
  if (typeof value !== 'string' || value.length > 2 * 72 * 2 + 3) return false;
  const parts = value.split(' · ');
  return parts.length <= 2 && parts.every((s) => [...s].length <= 72 && nameText.test(s));
}

function categories(raw: unknown): Category[] {
  if (!Array.isArray(raw) || raw.length > MOST) throw new Error('Invalid categories');
  const ids = new Set<string>();
  return raw.map((value: unknown): Category => {
    const { id, name, colour } = object(value) ? value : {};
    if (typeof id !== 'string' || !(OWN.test(id) || FIVE.some((c) => c.id === id)) || ids.has(id) ||
      typeof name !== 'string' || !name.trim() || name.length > 96 || typeof colour !== 'string' || !/^[a-z]{2,16}$/.test(colour)) throw new Error('Invalid category');
    ids.add(id);
    return { id, name, colour };
  });
}

/** `known`: the categories an app can be in. */
function choice(value: unknown, legacy: boolean, known: readonly Category[]): Choice {
  const { id, exe, name, category, hint } = object(value) ? value : {};
  if (typeof id !== 'string' || !(legacy && id === '' || /^[pvxcd][0-9a-f]{32}$/.test(id)) ||
    typeof exe !== 'string' || !(id.startsWith('p') && exe === '' ||
      !/^\p{White_Space}/u.test(exe) && /^[^/\\:*?"<>|\u0000-\u001f\u007f-\u009f\ud800-\udfff\ufffd]+\.exe$/iu.test(exe) &&
      new TextEncoder().encode(exe).length <= 255) ||
    typeof name !== 'string' || nameError(name, [], -1) || typeof category !== 'string' || category !== NONE && !known.some((c) => c.id === category)) {
    throw new Error('Invalid application');
  }
  if (hint !== undefined) {
    if (legacy || !validHint(hint)) throw new Error('Unexpected hint');
    return { id, exe, name, category, hint };
  }
  return { id, exe, name, category };
}

export function choices(raw: unknown): Choice[] {
  if (!Array.isArray(raw) || raw.length > 1024) throw new Error('Invalid list');
  // Suggestions know the five words only, also those the user has taken away.
  return raw.map((a) => choice(a, false, FIVE));
}

export function revision(raw: unknown, min = 1): number {
  if (!object(raw) || typeof raw.rev !== 'number' || !Number.isSafeInteger(raw.rev) || raw.rev < Math.max(1, min)) {
    throw new Error('Invalid revision');
  }
  return raw.rev;
}

// Reject malformed or stale payloads as a whole. Never render a partially
// decoded rule or a default value in place of an unknown preference.
export function preferences(raw: unknown, min = 1): Preferences {
  const rev = revision(raw, min);
  const s = object(raw) ? raw.settings : null;
  if (!object(s) || s.rev !== rev || s.version !== 2 || s.mode !== 'automatic' && s.mode !== 'selected' ||
    typeof s.paused !== 'boolean' || typeof s.autostart !== 'boolean' || !Array.isArray(s.apps) ||
    !object(s.sites) || s.sites.enabled !== false || !Array.isArray(s.domains) || s.domains.length !== 0 ||
    !object(s.consent) || typeof s.consent.granted !== 'boolean' || 'at' in s.consent) throw new Error('Invalid preferences');
  const { granted, textVersion } = s.consent;
  if (granted ? !(textVersion === ConsentTextVersion || s.mode === 'selected' && textVersion === 2 && s.apps.length)
    : !s.paused || textVersion !== undefined) throw new Error('Invalid consent');
  const all = categories(s.categories), ids = new Set<string>(), names = new Set<string>();
  const apps = s.apps.map((item: unknown): AppRow => {
    const a = choice(item, true, all);
    if (!object(item) || item.policy !== 'Standard' && item.policy !== 'Exclude' ||
        item.source !== 'user' && item.source !== 'catalog' || !a.id && item.source !== 'user' || 'record' in item) {
      throw new Error('Invalid policy');
    }
    const k = matchKey(a), n = catalogKey(a.name);
    if (ids.has(k) || a.id && ids.has(a.id) || names.has(n)) throw new Error('Duplicate application');
    ids.add(k);
    if (a.id) ids.add(a.id);
    names.add(n);
    return { ...a, policy: item.policy, source: item.source };
  });
  return { rev, mode: s.mode, granted, paused: s.paused, autostart: s.autostart, apps, categories: all };
}

export function weak(a: Choice): boolean { return !a.id || a.id.startsWith('x'); }
export function matchKey(a: Choice): string { return weak(a) ? catalogKey(a.exe) : a.id; }
export function selected(a: AppRow): boolean { return a.policy === 'Standard' && a.source === 'user'; }
export function canStart(p: Preferences): boolean { return p.mode === 'automatic' || p.apps.some(selected); }

// A filename rule may still accept other identities of the one comparable
// kind. A filename-only observation cannot distinguish the excluded app.
// Only the host's registry.lookup authorizes an actual foreground process.
function namesakes(apps: AppRow[]) {
  const deny = new Map<string, Set<string>>();
  for (const row of apps) {
    if (row.policy !== 'Exclude' || !row.exe) continue;
    const exe = catalogKey(row.exe);
    if (!deny.has(exe)) deny.set(exe, new Set());
    deny.get(exe)!.add(row.id[0] ?? 'x');
  }
  return (a: Choice, fileRule: boolean): 'clear' | 'group' | 'uncertain' | 'partial' => {
    const types = deny.get(catalogKey(a.exe));
    if (!types) return 'clear';
    if (types.has('x')) return 'group';
    if (types.size > 1) return 'uncertain';
    if (fileRule && weak(a)) return 'partial';
    return types.has(a.id[0] ?? 'x') ? 'clear' : 'uncertain';
  };
}

// Collateral blocking for an observed identity only. For saved rules use catalogScope.
export function blockedNames(apps: AppRow[]): (a: Choice) => boolean {
  const check = namesakes(apps);
  return (a) => check(a, false) !== 'clear';
}

// One interpretation of the saved rules for the summary, filters, list and
// picker. Selecting a catalog entry makes it a user rule. Revoking an exclusion
// changes only that rule and never promises that recording will resume.
export function catalogScope(p: Preferences) {
  const check = namesakes(p.apps);
  // A package key survives an EXE change. A collision at the displayed
  // basename limits that spelling, never the entire package application.
  function restriction(a: Choice, fileRule: boolean) {
    const reason = check(a, fileRule);
    return a.id.startsWith('p') && reason !== 'clear' ? 'filename' : reason;
  }
  const known = new Map(p.apps.map((a) => [matchKey(a), a]));
  const saved = (a: Choice) => known.get(matchKey(a));
  const excludedText = (a: Choice) => weak(a) ? '整组已排除' : '已排除';
  const stopLabels = { group: '随组停记', uncertain: '存疑停记' };
  const fileLimit = '文件名受限';
  function option(a: Choice, action: 'select' | 'exclude'): { label: string; disabled: boolean; note?: string } {
    const row = saved(a);
    if (row?.policy === 'Exclude') return { label: excludedText(row), disabled: true };
    const reason = restriction(a, true);
    const detail = reason === 'filename' ? { note: fileLimit } : {};
    if (action === 'exclude') return { label: weak(a) ? '排除整组' : '排除此项', disabled: false, ...detail };
    if (reason === 'group' || reason === 'uncertain') return { label: stopLabels[reason], disabled: true };
    if (row && selected(row)) return { label: reason === 'partial' ? '部分排除' : '已指定', disabled: true, ...detail };
    return { label: reason === 'partial' ? '指定其余' : weak(a) ? '指定整组' : '指定此项', disabled: false, ...detail };
  }
  const rules = p.apps.map((a) => {
    const chosen = selected(a);
    const excluded = a.policy === 'Exclude';
    const inactive = !excluded && p.mode === 'selected' && !chosen;
    const reason = restriction(a, chosen);
    const blocked = reason === 'group' || reason === 'uncertain';
    const included = !excluded && !inactive && !blocked;
    const partial = reason === 'partial';
    const limited = included && reason === 'filename';
    const state = excluded ? excludedText(a) : inactive ? '未指定' :
      blocked ? stopLabels[reason] : limited ? fileLimit : partial ? '部分排除' : '已纳入';
    const action: PolicyAction = excluded ? 'restore' : inactive ? 'select' : 'exclude';
    const button = action === 'restore' ? { label: '取消排除', disabled: false } : option(a, action);
    return { chosen, included, partial, limited, excluded, inactive,
      state, off: excluded || !inactive && blocked, artwork: included && reason === 'clear', action, ...button };
  });
  const chosen = rules.filter((r) => r.chosen).length;
  const stopped = rules.filter((r) => r.chosen && !r.included).length;
  const partial = rules.filter((r) => r.partial).length;
  const limited = rules.filter((r) => r.chosen && r.limited).length;
  const excluded = rules.filter((r) => r.excluded).length;
  return { rules, option, saved, chosen, stopped, partial, limited, excluded };
}

export type CatalogScope = ReturnType<typeof catalogScope>;
