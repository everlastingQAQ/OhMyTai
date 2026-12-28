// 设置, and the first run where the user decides what may be recorded. The
// consent facts are version 3 (host.ts): their wording may change, what they
// say may not.

import { both, words } from '../i18n/words.ts';
import { h, type Child } from '../ui/dom.ts';
import { icon } from '../ui/icons.ts';
import { scene } from '../ui/scene.ts';
import { notice, row, tabs, type AppsState } from './apps-view.ts';
import { canStart, type Preferences, type Scope } from './catalog.ts';
import type { AboutInfo } from './host.ts';

const t = words({
  everything: both('用到的都记', 'Everything I use'),
  picked: both('只记选中的', 'Only apps I pick'),
  version: both('版本', 'Version'),
  copyVersion: both('复制版本信息', 'Copy version info'),
  dataDir: both('数据目录', 'Data folder'),
  openDataDir: both('打开数据目录', 'Open data folder'),
  source: both('更新与源码', 'Updates and source code'),
  releases: both('查看最新版本', 'Latest release'),
  project: both('项目主页', 'Project page'),
  about: both('关于', 'About'),

  settings: both('设置', 'Settings'),
  recording: both('记录', 'Recording'),
  autostart: both('开机启动', 'Start with Windows'),
  startupDiffers: both('Windows 里的启动项和这里不一致', 'The Windows startup entry doesn’t match this'),
  turnOn: both('也打开', 'Turn on there too'),
  turnOff: both('也关掉', 'Turn off there too'),
  scope: both('记录范围', 'What’s recorded'),
  pickedApps: both('选中的应用', 'Picked apps'),
  offApps: both('不记录的应用', 'Apps not recorded'),

  // What is stored and how time is counted: both languages say the same, no more and no less.
  kept: both('会存下来的', 'What is saved'),
  keptApps: both('应用的名字、标识、程序文件名和分类', 'Each app’s name, ID, program file name and category'),
  keptTimes: both('前台用它的起止时间；按放视频、开会算的时段另做标记', 'When you started and stopped using it in front; time counted because of video or a meeting is marked as such'),
  keptIcons: both('允许记录的应用的重编码 PNG 图标缓存（只按哈希命名，不含应用名、路径、进程号或标题，排除应用即删，出错不影响计时）', 'A cache of re-encoded PNG icons of apps that may be recorded (named only by a hash, with no app name, path, process ID or title; deleted as soon as an app is excluded; an error here doesn’t affect timing)'),
  keptAway: both('暂停、锁屏、休眠和用了不记录的应用时，只存时长和原因，不存是哪个应用', 'While paused, locked, asleep or using an app that isn’t recorded, only the length of time and the reason are saved, not which app'),
  keptSites: both('Chrome、Edge 里当前网页的域名（比如 example.com）和网站图标', 'The domain of the current page in Chrome and Edge (such as example.com) and the site’s icon'),
  never: both('不会存的', 'What is never saved'),
  neverPages: both('完整路径、窗口标题、网页的完整地址', 'Full paths, window titles or full web addresses'),
  neverAddresses: both('完整路径、窗口标题、网址', 'Full paths, window titles or web addresses'),
  neverContent: both('键入的内容和屏幕画面', 'What you type, or what is on your screen'),
  counted: both('怎么算时间', 'How time is counted'),
  onlyFront: both('只算你正在用的前台应用', 'Only the app you’re using in front counts'),
  idle: both('连续 5 分钟没有操作，这一整段都不算', 'After 5 minutes in a row with no input, none of that stretch counts'),
  video: both('Chrome、Edge、Firefox、VLC、mpv 在前台放视频时照常算，静音也算', 'Video playing in front in Chrome, Edge, Firefox, VLC or mpv still counts, even when muted'),
  awake: both('PotPlayer、哔哩哔哩、腾讯视频放视频，腾讯会议、Zoom 开会时，只要屏幕保持常亮，也照常算', 'Video in PotPlayer, Bilibili or Tencent Video, and meetings in Tencent Meeting or Zoom, also count as long as the screen stays on'),
  bySite: both('装了扩展的 Chrome、Edge 按网站分开记', 'Chrome and Edge with the extension are recorded site by site'),
  noSites: both('浏览器只有总时间，没有网站明细', 'Browsers have total time only, with no breakdown by site'),
  privateNoSites: both('浏览器的无痕窗口也可能计时，但不记网站', 'Private browser windows may be timed too, but their sites aren’t recorded'),
  private: both('浏览器的无痕窗口也可能计时', 'Private browser windows may be timed too'),
  closing: both('关掉窗口也会继续记，要停就点暂停，或者从托盘暂停、退出', 'Recording goes on after you close the window. To stop it, select Pause, or pause or quit from the tray'),
  namesakes: both('同名的程序按文件名认，会合在一起；和不记录的分不清时，先不记', 'Programs with the same name are identified by file name and counted together; one that can’t be told apart from an app that isn’t recorded is not recorded'),

  ask: both('记录哪些应用？', 'Which apps should be recorded?'),
  add: both('添加', 'Add'),
  willRecord: both('会记录的', 'Will be recorded'),
  wontRecord: both('不记录的', 'Not recorded'),
  localOnly: both('数据只保存在这台电脑上，记录范围以后随时能改。', 'The data is kept only on this computer. You can change what’s recorded at any time.'),
  agreeAll: both('我同意在这台电脑上自动记录前台应用的使用时长，不记录的除外', 'I agree to have the time I use apps in front recorded automatically on this computer, except apps not recorded'),
  agreePicked: both('我同意在这台电脑上记录选中的应用的使用时长', 'I agree to have the time I use the picked apps recorded on this computer'),
  start: both('开始记录', 'Start recording'),
});

const MODES: [Scope, () => string][] = [['automatic', () => t.everything], ['selected', () => t.picked]];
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
      h('span', { class: 'about-meta' }, h('span', null, t.version), h('span', { class: 'about-ver' }, formatAboutVersion(about.info.build))),
      about.canCopy ? h('div', { class: 'about-acts' },
        h('button', { class: 'btn', 'data-dact': 'copy-version', 'data-fk': 'copy-version' }, t.copyVersion)) : null)));
  }
  if (about.canOpenDataDir) {
    rows.push(h('li', null, h('div', null,
      h('span', null, t.dataDir),
      h('div', { class: 'about-acts' },
        h('button', { class: 'btn', 'data-dact': 'open-data-dir', 'data-fk': 'open-data-dir' }, t.openDataDir)))));
  }
  if (about.canOpenLink) {
    rows.push(h('li', null, h('div', null,
      h('span', null, t.source),
      h('div', { class: 'about-acts' },
        h('button', { class: 'btn', 'data-dact': 'open-link', 'data-link': 'releases', 'data-fk': 'link:releases' }, t.releases),
        h('button', { class: 'btn', 'data-dact': 'open-link', 'data-link': 'repo', 'data-fk': 'link:repo' }, t.project)))));
  }
  if (!rows.length) return null;
  return h('section', { class: 'about', 'aria-labelledby': 'about-h' }, h('h2', { id: 'about-h' }, t.about), h('ul', { class: 'sets' }, rows));
}

/** `on` and `off`: how many apps are recorded and how many are not. `looks` and `data`: the parts about colours and about the records. */
export function settingsPage(p: Preferences, on: number, off: number, locked: boolean, mismatch: boolean, looks: HTMLElement | null, why: string | null, about?: AboutView | null, data?: HTMLElement | null, websites?: HTMLElement | null): HTMLElement {
  const chosen = p.mode === 'selected';
  return h('main', { class: 'settings', id: 'app' }, scene(null, h('h1', { class: 'unseen' }, t.settings), notice(why),
    h('div', { class: 'parts' }, h('div', { class: 'own' }, h('section', { 'aria-labelledby': 'rec-h' }, h('h2', { id: 'rec-h' }, t.recording), h('ul', { class: 'sets' },
      h('li', null, h('label', null, h('span', null, t.autostart), h('input', { class: 'switch', type: 'checkbox', role: 'switch', 'data-dact': 'autostart', 'data-fk': 'autostart', checked: p.autostart, disabled: locked })),
        mismatch ? h('p', { class: 'notice' }, icon('warn'), h('span', null, t.startupDiffers),
          h('button', { class: 'btn', 'data-dact': 'apply-autostart', 'data-fk': 'apply-autostart', disabled: locked }, p.autostart ? t.turnOn : t.turnOff)) : null),
      h('li', null, h('div', null, h('span', { id: 'mode-h' }, t.scope), h('div', { class: 'seg solid', role: 'group', 'aria-labelledby': 'mode-h' },
        MODES.map(([id, name]) => h('button', { 'data-dact': 'mode', 'data-mode': id, 'data-fk': `mode:${id}`, 'aria-pressed': String(p.mode === id), disabled: locked }, name()))))),
      h('li', null, h('button', { 'data-dact': 'see', 'data-tab': chosen ? 'all' : 'off', 'data-fk': 'see' }, h('span', null, chosen ? t.pickedApps : t.offApps), h('span', { class: 'go' }, chosen ? on : off, icon('right')))), websites)), data), looks)),
  h('div', { class: 'below' }, aboutSection(about)));
}

const list = (title: string, items: Child[]) => h('section', null, h('h2', null, title), h('ul', { class: 'facts' }, items.map((x) => h('li', null, x))));

/** What is stored, what never is, and how time is counted. `sites`: whether 网站 is switched on. */
const facts = (sites: boolean) => [
  list(t.kept, [t.keptApps, t.keptTimes, t.keptIcons, t.keptAway, ...(sites ? [t.keptSites] : [])]),
  list(t.never, [sites ? t.neverPages : t.neverAddresses, t.neverContent]),
  list(t.counted, [t.onlyFront, t.idle, t.video, t.awake, sites ? t.bySite : t.noSites, h('strong', null, sites ? t.privateNoSites : t.private), t.closing, t.namesakes]),
];

export function consentPage(v: AppsState, agreed: boolean, why: string | null, sites = false): HTMLElement {
  const p = v.prefs, auto = p.mode === 'automatic', go = canStart(p), all = tabs(v), on = all[0]!.rows, off = all.at(-1)!.rows;
  const group = (title: string, rows: typeof on, act: 'add' | 'except' | null) => h('section', null, h('header', null, h('h2', null, title, rows.length ? h('i', null, rows.length) : null),
    act && h('button', { class: `btn${act === 'add' && !rows.length ? ' solid' : ''}`, 'data-dact': act, 'data-fk': act, disabled: v.locked }, icon('plus'), t.add)), rows.length ? h('ol', { class: 'grid' }, rows.map((x) => row(v, x))) : null);
  return h('main', { class: 'consent', id: 'app', 'data-phase': 'consent_needed' }, scene(null, h('h1', { class: 'msg' }, h('strong', { class: 'word' }, t.ask))),
    h('div', { class: 'below' }, notice(why),
      h('div', { class: 'column' },
        h('fieldset', { class: 'opts' }, h('legend', { class: 'unseen' }, t.scope), MODES.map(([id, name]) => h('label', { class: 'opt' },
          h('input', { class: 'check', type: 'radio', name: 'mode', value: id, 'data-dact': 'mode', 'data-mode': id, 'data-fk': `mode:${id}`, checked: p.mode === id, disabled: v.locked }), name()))),
        auto && !on.length ? null : group(t.willRecord, on, auto ? null : 'add'), auto || off.length ? group(t.wontRecord, off, 'except') : null),
      h('div', { class: 'column' }, facts(sites), h('p', { class: 'note' }, t.localOnly))),
    // Always in sight, however long the lists above are.
    h('div', { class: 'grant' },
      h('label', { class: 'agree' }, h('input', { class: 'check', type: 'checkbox', 'data-dact': 'agree', 'data-fk': 'agree', checked: agreed, disabled: v.locked || !go }),
        h('span', null, auto ? t.agreeAll : t.agreePicked)),
      h('button', { class: 'btn solid big', 'data-dact': 'grant', 'data-fk': 'grant', disabled: v.locked || !agreed || !go }, t.start)));
}
