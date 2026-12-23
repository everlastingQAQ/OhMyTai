// 设置, and the first run where the user decides what may be recorded. The
// consent facts are version 3 (host.ts): their wording may change, what they
// say may not.

import { h, type Child } from '../ui/dom.ts';
import { icon } from '../ui/icons.ts';
import { scene } from '../ui/scene.ts';
import { notice, row, tabs, type AppsState } from './apps-view.ts';
import { canStart, type Preferences, type Scope } from './catalog.ts';
import type { AboutInfo } from './host.ts';

const MODES: [Scope, string][] = [['automatic', '用到的都记'], ['selected', '只记选中的']];
const SEMVER_BUILD = /^v?(\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?)(?:\+([0-9A-Za-z.-]+))?$/;
const OS_ARCH = /^[a-z0-9_-]+\/[a-z0-9_-]+$/i;

export interface AboutView {
  info: AboutInfo | null;
  canCopy: boolean;
  canOpenDataDir: boolean;
  canOpenLink: boolean;
}

function cleanBuild(raw: string | undefined): string {
  if (typeof raw !== 'string') return 'dev';
  const s = raw.trim();
  if (!s || s.length > 128 || /[/\\\x00-\x1f\x7f]/.test(s)) return 'dev';
  return s;
}

/** Formats build id for display (e.g. "0.2.0+0142e0c12345" -> "v0.2.0 · 0142e0c", fallback "dev"). */
export function formatAboutVersion(raw: string | undefined): string {
  const s = cleanBuild(raw);
  const m = SEMVER_BUILD.exec(s);
  if (!m) return s;
  const ver = m[1]!;
  const meta = m[2];
  if (!meta) return `v${ver}`;
  return `v${ver} · ${meta.length > 7 ? meta.slice(0, 7) : meta}`;
}

/** Formats copyable version text strictly without paths, usernames, or app names. */
export function versionCopyText(info: AboutInfo | null | undefined): string {
  const build = cleanBuild(info?.build);
  const os = typeof info?.os === 'string' && OS_ARCH.test(info.os.trim()) ? info.os.trim() : '';
  return os ? `OhMyTai ${build} (${os})` : `OhMyTai ${build}`;
}

function aboutSection(about: AboutView | null | undefined): HTMLElement | null {
  if (!about || (!about.info && !about.canOpenDataDir && !about.canOpenLink)) return null;
  const rows: HTMLElement[] = [];
  if (about.info) {
    rows.push(h('li', null, h('div', null,
      h('span', { class: 'about-meta' }, h('span', null, '版本'), h('span', { class: 'about-ver' }, formatAboutVersion(about.info.build))),
      about.canCopy ? h('div', { class: 'about-acts' },
        h('button', { class: 'btn', 'data-dact': 'copy-version', 'data-fk': 'copy-version' }, '复制版本信息')) : null)));
  }
  if (about.canOpenDataDir) {
    rows.push(h('li', null, h('div', null,
      h('span', null, '数据目录'),
      h('div', { class: 'about-acts' },
        h('button', { class: 'btn', 'data-dact': 'open-data-dir', 'data-fk': 'open-data-dir' }, '打开数据目录')))));
  }
  if (about.canOpenLink) {
    rows.push(h('li', null, h('div', null,
      h('span', null, '更新与源码'),
      h('div', { class: 'about-acts' },
        h('button', { class: 'btn', 'data-dact': 'open-link', 'data-link': 'releases', 'data-fk': 'link:releases' }, '查看最新版本'),
        h('button', { class: 'btn', 'data-dact': 'open-link', 'data-link': 'repo', 'data-fk': 'link:repo' }, '项目主页')))));
  }
  if (!rows.length) return null;
  return h('section', { class: 'about', 'aria-labelledby': 'about-h' }, h('h2', { id: 'about-h' }, '关于'), h('ul', { class: 'sets' }, rows));
}

/** `on` and `off`: how many apps are recorded and how many are not. `looks`: the part about colours. */
export function settingsPage(p: Preferences, on: number, off: number, locked: boolean, mismatch: boolean, looks: HTMLElement | null, why: string | null, about?: AboutView | null): HTMLElement {
  const chosen = p.mode === 'selected';
  return h('main', { class: 'settings', id: 'app' }, scene(null, h('h1', { class: 'unseen' }, '设置'), notice(why),
    h('div', { class: 'parts' }, h('section', { 'aria-labelledby': 'rec-h' }, h('h2', { id: 'rec-h' }, '记录'), h('ul', { class: 'sets' },
      h('li', null, h('label', null, h('span', null, '开机启动'), h('input', { class: 'switch', type: 'checkbox', role: 'switch', 'data-dact': 'autostart', 'data-fk': 'autostart', checked: p.autostart, disabled: locked })),
        mismatch ? h('p', { class: 'notice' }, icon('warn'), h('span', null, 'Windows 里的启动项和这里不一致'),
          h('button', { class: 'btn', 'data-dact': 'apply-autostart', 'data-fk': 'apply-autostart', disabled: locked }, p.autostart ? '也打开' : '也关掉')) : null),
      h('li', null, h('div', null, h('span', { id: 'mode-h' }, '记录范围'), h('div', { class: 'seg solid', role: 'group', 'aria-labelledby': 'mode-h' },
        MODES.map(([id, name]) => h('button', { 'data-dact': 'mode', 'data-mode': id, 'data-fk': `mode:${id}`, 'aria-pressed': String(p.mode === id), disabled: locked }, name))))),
      h('li', null, h('button', { 'data-dact': 'see', 'data-tab': chosen ? 'all' : 'off', 'data-fk': 'see' }, h('span', null, chosen ? '选中的应用' : '不记录的应用'), h('span', { class: 'go' }, chosen ? on : off, icon('right')))))), looks)),
  h('div', { class: 'below' }, aboutSection(about)));
}

const list = (title: string, items: Child[]) => h('section', null, h('h2', null, title), h('ul', { class: 'facts' }, items.map((x) => h('li', null, x))));

/** What is stored, what never is, and how time is counted. */
const facts = () => [
  list('会存下来的', [
    '应用的名字、标识、程序文件名和分类',
    '前台用它的起止时间',
    '允许记录的应用的重编码 PNG 图标缓存（只按哈希命名，不含应用名、路径、进程号或标题，排除应用即删，出错不影响计时）',
    '暂停、锁屏、休眠和用了不记录的应用时，只存时长和原因，不存是哪个应用',
  ]),
  list('不会存的', ['完整路径、窗口标题、网址', '键入的内容和屏幕画面']),
  list('怎么算时间', ['只算你正在用的前台应用', '连续 5 分钟没有操作，这一整段都不算；只放视频也一样，静音的也是', '浏览器只有总时间，没有网站明细', h('strong', null, '浏览器的无痕窗口也可能计时'), '关掉窗口也会继续记，要停就点暂停，或者从托盘暂停、退出', '同名的程序按文件名认，会合在一起；和不记录的分不清时，先不记']),
];

export function consentPage(v: AppsState, agreed: boolean, why: string | null): HTMLElement {
  const p = v.prefs, auto = p.mode === 'automatic', go = canStart(p), all = tabs(v), on = all[0]!.rows, off = all.at(-1)!.rows;
  const group = (title: string, rows: typeof on, act: 'add' | 'except' | null) => h('section', null, h('header', null, h('h2', null, title, rows.length ? h('i', null, rows.length) : null),
    act && h('button', { class: `btn${act === 'add' && !rows.length ? ' solid' : ''}`, 'data-dact': act, 'data-fk': act, disabled: v.locked }, icon('plus'), '添加')), rows.length ? h('ol', { class: 'grid' }, rows.map((x) => row(v, x))) : null);
  return h('main', { class: 'consent', id: 'app', 'data-phase': 'consent_needed' }, scene(null, h('h1', { class: 'msg' }, h('strong', { class: 'word' }, '记录哪些应用？'))),
    h('div', { class: 'below' }, notice(why),
      h('div', { class: 'column' },
        h('fieldset', { class: 'opts' }, h('legend', { class: 'unseen' }, '记录范围'), MODES.map(([id, name]) => h('label', { class: 'opt' },
          h('input', { class: 'check', type: 'radio', name: 'mode', value: id, 'data-dact': 'mode', 'data-mode': id, 'data-fk': `mode:${id}`, checked: p.mode === id, disabled: v.locked }), name))),
        auto && !on.length ? null : group('会记录的', on, auto ? null : 'add'), auto || off.length ? group('不记录的', off, 'except') : null),
      h('div', { class: 'column' }, facts(), h('p', { class: 'note' }, '数据只保存在这台电脑上，记录范围以后随时能改。'))),
    // Always in sight, however long the lists above are.
    h('div', { class: 'grant' },
      h('label', { class: 'agree' }, h('input', { class: 'check', type: 'checkbox', 'data-dact': 'agree', 'data-fk': 'agree', checked: agreed, disabled: v.locked || !go }),
        h('span', null, auto ? '我同意在这台电脑上自动记录前台应用的使用时长，不记录的除外' : '我同意在这台电脑上记录选中的应用的使用时长')),
      h('button', { class: 'btn solid big', 'data-dact': 'grant', 'data-fk': 'grant', disabled: v.locked || !agreed || !go }, '开始记录')));
}
