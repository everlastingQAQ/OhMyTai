// What the background's phase and connection mean, in words: a page for
// phases that have no day to show, and lines under the bar for everything the
// user should know. Pure builders; nothing here talks to the host.

import { both, words } from '../i18n/words.ts';
import { h } from '../ui/dom.ts';
import { icon } from '../ui/icons.ts';
import { scene } from '../ui/scene.ts';
import type { ConnInfo, Status } from './host.ts';

/** Phases that show the day pages. */
export const MOUNTED = new Set(['recording', 'paused', 'source_retry']);
/** Phases whose settings can be looked at. */
export const SETTINGS = new Set(['recording', 'paused', 'config_error', 'reconfiguring', 'opening', 'source_retry']);

const t = words({
  starting: both('正在启动…', 'Starting…'),
  applying: both('正在应用设置…', 'Applying settings…'),
  standby: both('这边先不记录', 'Not recording here'),
  standbySay: both('另一个 Windows 会话正在用 OhMyTai，它退出以后这里再接着来。', 'Another Windows session is using OhMyTai. Recording picks up here once it quits there.'),
  recovery: both('数据库需要恢复', 'The database needs recovery'),
  recoverySay: both('原来的数据文件都留着。', 'Your original data files are all still there.'),
  storageStopped: both('存不了数据，记录停了', 'Can’t save data, so recording stopped'),
  configStopped: both('应用名单有问题，记录停了', 'A problem in the app list stopped recording'),
  configSay: both('在“应用”里改好再重试。', 'Fix it in Apps, then try again.'),
  sourceStopped: both('记录停了', 'Recording stopped'),
  sourceSay: both('系统采集中断了好几次，已经存下的都还在。', 'Recording broke off several times. Everything already saved is still there.'),
  quitting: both('正在退出…', 'Quitting…'),
  unknown: both('状态未知', 'Status unknown'),
  phase: both((phase: string) => `阶段：${phase}`, (phase: string) => `Phase: ${phase}`),
  code: both((code: string) => `代码：${code}`, (code: string) => `Code: ${code}`),
  write: both('写入数据库失败，检查一下磁盘和文件再重试。', 'Writing to the database failed. Check the disk and the files, then try again.'),
  datadir: both('没法安全地访问数据目录，检查一下它的所有者、权限和路径。', 'Can’t safely access the data folder. Check its owner, permissions and path.'),
  lock: both('没法锁定这台电脑上的数据库。', 'Can’t lock the database on this computer.'),
  storage: both('访问不了本机存储，检查一下磁盘空间和文件权限。', 'Can’t access storage on this computer. Check disk space and file permissions.'),
  closeFailed: both('没法确认数据库已经关好。从托盘或状态窗口退出，再重新启动 OhMyTai。', 'Can’t confirm that the database closed properly. Quit from the tray or the status window, then start OhMyTai again.'),
  diskFull: both('磁盘空间不够了。', 'Not enough disk space.'),
  marker: both('写不了运行标记。', 'Can’t write the running marker.'),
  settingsIo: both('设置文件读不了或存不了。', 'Can’t read or save the settings file.'),
  replaced: both('数据库文件被换过。', 'The database file has been replaced.'),
  unreadable: both('数据库读不出来。', 'Can’t read the database.'),
  repair: both('数据库暂时没能修好，请重试。', 'The database couldn’t be repaired this time. Try again.'),
  newer: both('数据库来自更新的版本，请先更新 OhMyTai。', 'The database is from a newer version. Update OhMyTai first.'),
  swap: both('上次的替换还没做完。关掉占用数据文件的程序再重试。', 'The last replacement isn’t finished. Close any program using the data files, then try again.'),
  platform: both('这个系统不支持记录。', 'Recording isn’t supported on this system.'),
  denied: both('本机存储有问题，没法记录', 'A storage problem prevents recording'),
  retry: both('重试', 'Try again'),
  seeApps: both('看看应用', 'Go to Apps'),
  notRunning: both('后台没有在运行', 'OhMyTai isn’t running'),
  start: both('启动 OhMyTai', 'Start OhMyTai'),
  leaving: both('和后台断开了，它可能正在退出', 'Disconnected from OhMyTai. It may be quitting'),
  reconnecting: both('和后台断开了，正在重连…', 'Disconnected from OhMyTai. Reconnecting…'),
  reconnect: both('立即重试', 'Try now'),
  mismatch: both('正在运行的是另一个版本的 OhMyTai。从托盘退出它，再重新打开。', 'Another version of OhMyTai is running. Quit it from the tray, then open this one again.'),
  settledFirst: both('装好了，以后从开始菜单打开。解压的文件夹可以删掉。', 'Installed. From now on, open it from the Start menu. You can delete the unzipped folder.'),
  settledUpdate: both('换成新版了。解压的文件夹可以删掉。', 'Updated to the new version. You can delete the unzipped folder.'),
  bothDown: both('托盘和本机通信都用不了。到任务栏的 OhMyTai 状态窗口里确认退出，再重新启动。', 'The tray and the local connection aren’t working. Quit from the OhMyTai status window on the taskbar, then start again.'),
  ipcDown: both('本机通信出了问题。从托盘退出，再重新启动。', 'Connection problem. Quit from the tray, then start again.'),
  trayDown: both('托盘图标暂时用不了。再双击一次 OhMyTai，可以打开状态窗口退出后台。', 'The tray icon isn’t working for now. Double-click OhMyTai again to open the status window, where you can quit it.'),
  interrupted: both('记录暂时中断，正在自动重试', 'Recording interrupted, retrying'),
  startupDiffers: both('Windows 里的启动项和设置不一致', 'The Windows startup entry doesn’t match your settings'),
  toSettings: both('去设置', 'Open Settings'),
  startupUnchecked: both('没法核对 Windows 的启动项。检查一下系统启动项和应用权限。', 'Can’t check the Windows startup entry. Check your startup apps and app permissions.'),
  heldPaused: both('上次的设置没有保存成功，先暂停记录，确认后点“继续”。', 'A change wasn’t saved, so recording is paused. Check, then select Resume.'),
  resumed: both('已自动继续记录。', 'Recording resumed.'),
  lastSource: both('上次运行时记录中断过，可能少记了一会儿。', 'Recording broke off during the last run; some time may be missing.'),
  lastClose: both('上次没能确认数据库已经关好。', 'Last time, the database may not have closed properly.'),
  lastWrite: both('上次运行时写入出过错。', 'Writing failed during the last run.'),
  lastUnfinished: both('上次退出没有做完。', 'Quitting didn’t finish last time.'),
  lost: both((n: number) => `确认丢了 ${n} 秒。`, (n: number) => `${n} sec confirmed lost.`),
  unconfirmed: both((n: number) => `有 ${n} 秒还不确定有没有存上。`, (n: number) => `${n} sec may not have been saved.`),
  unclean: both('上次没有正常退出。', 'OhMyTai didn’t close properly last time.'),
  uncleanAnd: both((now: string) => `上次没有正常退出，${now}`, (now: string) => `OhMyTai didn’t close properly last time. ${now}`),
  pausedAlready: both('已经暂停。', 'Paused.'),
  unsaved: both('设置还没存上，稍后会自动重试。', 'Settings aren’t saved yet. Will retry.'),
  settingsReset: both('设置文件读不出来，已经恢复成默认的。原来的文件改了名，还留着。', 'Couldn’t read the settings file, so the defaults are back. The old file was renamed and kept.'),
  namesReset: both('合并和历史分类读不出来，已经清空。原来的文件改了名，还留着。', 'Couldn’t read your merged apps and past categories, so they were cleared. The old file was renamed and kept.'),
  namesNewer: both('合并和历史分类是新版本存的，这里先不用。', 'A newer version saved your merged apps and past categories, so they aren’t used here.'),
  namesUnread: both('合并和历史分类读不出来，这次先不用。', 'Couldn’t read your merged apps and past categories, so they aren’t used this time.'),
  editsReset: both('改过的记录读不出来，时间按原来的算。原来的文件改了名，还留着。', 'Couldn’t read your changes to records, so time counts as first recorded. The old file was renamed and kept.'),
  editsNewer: both('改过的记录是新版本存的，先按原来的算，也改不了。', 'A newer version saved your changes to records. Time counts as first recorded and can’t be edited.'),
  editsUnread: both('改过的记录读不出来，先按原来的算，也改不了。', 'Couldn’t read your changes to records. Time counts as first recorded and can’t be edited.'),
  stalled: both('读取卡住了，页面上的数据可能不是最新的。', 'Reading is stuck, so this page may be out of date.'),
  writeStopped: both('写入已经停止，数据文件请留着别动。', 'Writing has stopped. Keep the data files.'),
  verifying: both('正在核对写入结果。', 'Checking the result of a write.'),
  bufferFull: both('内存里等着写入的数据满了，新的记录可能会丢。', 'The write buffer is full. New records may be lost.'),
  bufferNear: both('内存里等着写入的数据快满了。', 'The write buffer is almost full.'),
  delayed: both('已经至少 30 秒没存上了。', 'Nothing has been saved for at least 30 seconds.'),
  runLost: both((n: number) => `这次运行确认丢了 ${n} 秒。`, (n: number) => `${n} sec confirmed lost in this run.`),
  runUnconfirmed: both((n: number) => `另有 ${n} 秒还不确定有没有存上。`, (n: number) => `Another ${n} sec may not have been saved.`),
  zone: both('认不出系统时区，重启 OhMyTai 试试。', 'Couldn’t read the system time zone. Try restarting OhMyTai.'),
  gotIt: both('知道了', 'Got it'),
  /** Between sentences. */
  gap: both('', ' '),
});

/** Looked up when shown, so that the words are those of the language in force. */
const PHASE: Record<string, () => [title: string, body?: string]> = {
  starting: () => [t.starting],
  opening: () => [t.starting],
  reconfiguring: () => [t.applying],
  standby: () => [t.standby, t.standbySay],
  recovery_needed: () => [t.recovery, t.recoverySay],
  storage_error: () => [t.storageStopped],
  config_error: () => [t.configStopped, t.configSay],
  source_error: () => [t.sourceStopped, t.sourceSay],
  stopping: () => [t.quitting],
};

const CODE: Record<string, () => string> = {
  write: () => t.write,
  datadir: () => t.datadir,
  lock: () => t.lock,
  storage: () => t.storage,
  close_failed: () => t.closeFailed,
  disk_full: () => t.diskFull,
  marker: () => t.marker,
  settings_io: () => t.settingsIo,
  replaced: () => t.replaced,
  recovery_needed: () => t.unreadable,
  repair: () => t.repair,
  newer: () => t.newer,
  swap: () => t.swap,
  platform: () => t.platform,
};

const BUSY = new Set(['starting', 'opening', 'reconfiguring', 'stopping']);

/** A phase in a few words, as its page is headed. */
export const phaseTitle = (phase: string): string => PHASE[phase]?.()[0] ?? t.unknown;

/** One headline in the sky, what else has to be known, and what can be done. */
export function message(title: string, body = '', attrs: Record<string, string> = {}, ...more: (Node | null)[]): HTMLElement {
  return h('main', { class: 'message', id: 'app', ...attrs },
    scene(null, h('h1', { class: 'msg', id: 'total' }, h('strong', { class: 'word' }, title)), body ? h('p', { class: 'say' }, body) : null, more), h('div', { class: 'below' }));
}

/** `rescue`: restoring over what recording stopped on, where that can be done. */
export function statusPage(s: Status, rescue: { button: Node; below: Node } | null = null): HTMLElement {
  const [title, body = ''] = PHASE[s.phase]?.() ?? [t.unknown, t.phase(s.phase)];
  const denied = s.phase === 'storage_error' && ['datadir', 'lock', 'marker', 'settings_io'].includes(s.code ?? '');
  const again = ['recovery_needed', 'storage_error', 'config_error', 'source_error'].includes(s.phase) && s.code !== 'close_failed';
  const code = s.code && (CODE[s.code]?.() ?? (BUSY.has(s.phase) ? '' : t.code(s.code)));
  const acts = [
    again ? h('button', { class: 'btn solid', 'data-dact': 'retry', 'data-fk': 'd-retry' }, icon('retry'), t.retry) : null,
    again && s.phase === 'config_error' ? h('button', { class: 'btn', 'data-page': 'apps', 'data-fk': 'd-apps' }, t.seeApps) : null,
    rescue?.button ?? null,
  ].filter((n) => n !== null);
  return message(denied ? t.denied : title, s.code === 'newer' ? '' : body, { 'data-phase': s.phase, 'aria-live': 'polite' },
    code ? h('p', { class: 'say code' }, code) : null,
    acts.length ? h('div', { class: 'acts' }, acts) : null,
    rescue?.below ?? null);
}

export type Dismiss = { kind: 'last' | 'reset' | 'settled' | 'names' | 'corrections' } | { kind: 'write'; lost: number; unconfirmed: number };
export interface Banner { id: string; text: string; tone: 'info' | 'warn'; action?: [cmd: string, label: string]; dismiss?: Dismiss }

/** `applying`: new settings are taking longer than a blink. */
export function banners(c: ConnInfo | null, s: Status | null, unsavedPause: boolean, applying = false): Banner[] {
  const out: Banner[] = [];
  const add = (id: string, tone: Banner['tone'], text: string, action?: Banner['action'], dismiss?: Dismiss) =>
    out.push({ id, tone, text, ...(action ? { action } : {}), ...(dismiss ? { dismiss } : {}) });
  if (c?.state === 'disconnected') {
    if (c.canStart) add('conn', 'warn', t.notRunning, ['start', t.start]);
    else if (c.stopping) add('conn', 'warn', t.leaving);
    else add('conn', 'warn', t.reconnecting, ['reconnect', t.reconnect]);
  } else if (c?.state === 'mismatch') add('conn', 'warn', t.mismatch);
  else if (c?.state === 'exiting') add('conn', 'info', t.quitting);
  if (!s) return out;
  if (s.settled === 'first') add('settled', 'info', t.settledFirst, undefined, { kind: 'settled' });
  else if (s.settled === 'update') add('settled', 'info', t.settledUpdate, undefined, { kind: 'settled' });
  const trayDown = s.tray === 'unavailable' || s.tray === 'retrying';
  if (s.ipc === 'failed' || s.ipc === 'squatted') {
    add('ipc', 'warn', trayDown ? t.bothDown : t.ipcDown);
  } else if (trayDown) add('tray', 'warn', t.trayDown);
  if (s.phase === 'source_retry') add('src', 'warn', t.interrupted);
  if (applying) add('cfg', 'info', t.applying);
  if (s.autostartState === 'mismatch') add('autostart', 'warn', t.startupDiffers, c?.state === 'connected' ? ['settings', t.toSettings] : undefined);
  else if (s.autostartState) add('autostart', 'warn', t.startupUnchecked);
  // Why recording is as it is after the last run. A pause the user made is
  // theirs, and is not put down to how that run ended.
  const held = s.held && s.phase === 'paused'; // elsewhere there is no 继续
  const on = s.unclean && s.consent && s.phase === 'recording';
  const now = held ? t.heldPaused : on ? t.resumed : '';
  const sentences = (parts: (string | false)[]) => parts.filter(Boolean).join(t.gap);
  if (s.lastExit && s.lastExit !== 'ok') {
    add('last', 'warn', sentences([
      ({ source_failed: t.lastSource, close_failed: t.lastClose, write_failed: t.lastWrite } as Record<string, string>)[s.lastExit] ?? t.lastUnfinished,
      s.lastLost ? t.lost(s.lastLost) : '',
      s.lastUnconfirmed ? t.unconfirmed(s.lastUnconfirmed) : '',
      now,
    ]), undefined, { kind: 'last' });
  } else if (held) {
    add('held', 'warn', now, undefined, { kind: 'last' });
  } else if (s.unclean && s.consent) {
    add('unclean', on ? 'info' : 'warn', on ? t.uncleanAnd(now) : t.unclean, undefined, { kind: 'last' });
  }
  // What is held says it already, and what to do about it.
  if (!held && (s.settings === 'unsaved' || unsavedPause)) add('save', 'warn', sentences([(unsavedPause || s.paused) && t.pausedAlready, t.unsaved]));
  if (s.settings === 'reset') add('reset', 'warn', t.settingsReset, undefined, { kind: 'reset' });
  if (s.names === 'reset') add('names', 'warn', t.namesReset, undefined, { kind: 'names' });
  else if (s.names === 'newer' || s.names === 'unread') add('names', 'warn', s.names === 'newer' ? t.namesNewer : t.namesUnread, undefined, { kind: 'names' });
  if (s.corrections === 'reset') add('corrections', 'warn', t.editsReset, undefined, { kind: 'corrections' });
  else if (s.corrections === 'newer' || s.corrections === 'unread') add('corrections', 'warn', s.corrections === 'newer' ? t.editsNewer : t.editsUnread, undefined, { kind: 'corrections' });
  if (s.read === 'stalled') add('read', 'warn', t.stalled);
  const w = s.write;
  if (w) {
    const ongoing = [
      w.state === 'failed' && t.writeStopped,
      w.state === 'verifying' && t.verifying,
      w.full || w.state === 'full' ? t.bufferFull : w.near && t.bufferNear,
      w.class === 'full' && t.diskFull,
      w.delayed && t.delayed,
    ].filter(Boolean);
    const newLoss = w.lost > (s.seenLost ?? 0) || w.unconfirmed > (s.seenUnconfirmed ?? 0);
    const loss = (newLoss || ongoing.length) ? [
      w.lost > 0 && t.runLost(w.lost),
      w.unconfirmed > 0 && t.runUnconfirmed(w.unconfirmed),
    ].filter(Boolean) : [];
    const notes = [...ongoing, ...loss];
    if (notes.length) add('write', 'warn', notes.join(t.gap), undefined, !ongoing.length && newLoss ? { kind: 'write', lost: w.lost, unconfirmed: w.unconfirmed } : undefined);
  }
  if (s.zone === 'fallback') add('zone', 'info', t.zone);
  return out;
}

export function bannerRows(list: Banner[]): HTMLElement[] {
  return list.map((b) => h('div', { class: `banner ${b.tone}`, 'data-banner': b.id }, icon(b.tone === 'warn' ? 'warn' : 'info'), h('span', null, b.text),
    b.action ? h('button', { class: 'btn', 'data-dact': b.action[0], 'data-fk': `b-${b.action[0]}` }, b.action[1]) : null,
    b.dismiss ? h('button', { class: 'btn', 'data-dismiss': b.id, 'data-fk': `d-${b.id}` }, t.gotIt) : null));
}
