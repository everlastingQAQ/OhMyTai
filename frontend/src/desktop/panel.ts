// What the background's phase and connection mean, in words: a page for
// phases that have no day to show, and lines under the bar for everything the
// user should know. Pure builders; nothing here talks to the host.

import { h } from '../ui/dom.ts';
import { icon } from '../ui/icons.ts';
import { scene } from '../ui/scene.ts';
import type { ConnInfo, Status } from './host.ts';

/** Phases that show the day pages. */
export const MOUNTED = new Set(['recording', 'paused', 'source_retry']);
/** Phases whose settings can be looked at. */
export const SETTINGS = new Set(['recording', 'paused', 'config_error', 'reconfiguring', 'opening', 'source_retry']);

const PHASE: Record<string, [title: string, body?: string]> = {
  starting: ['正在启动…'],
  opening: ['正在启动…'],
  reconfiguring: ['正在应用设置…'],
  standby: ['这边先不记录', '另一个 Windows 会话正在用 OhMyTai，它退出以后这里再接着来。'],
  recovery_needed: ['数据库需要恢复', '数据文件都留着别动，按恢复说明在副本上处理。'],
  storage_error: ['存不了数据，记录停了'],
  config_error: ['应用名单有问题，记录停了', '在“应用”里改好再重试。'],
  source_error: ['记录停了', '系统采集中断了好几次，已经存下的都还在。'],
  stopping: ['正在退出…'],
};

const CODE: Record<string, string> = {
  write: '写入数据库失败，检查一下磁盘和文件再重试。',
  datadir: '没法安全地访问数据目录，检查一下它的所有者、权限和路径。',
  lock: '没法锁定这台电脑上的数据库。',
  storage: '访问不了本机存储，检查一下磁盘空间和文件权限。',
  close_failed: '没法确认数据库已经关好。从托盘或状态窗口退出，再重新启动 OhMyTai。',
  disk_full: '磁盘空间不够了。',
  marker: '写不了运行标记。',
  settings_io: '设置文件读不了或存不了。',
  replaced: '数据库文件被换过。',
  platform: '这个系统不支持记录。',
};

const BUSY = new Set(['starting', 'opening', 'reconfiguring', 'stopping']);

/** One headline in the sky, what else has to be known, and what can be done. */
export function message(title: string, body = '', attrs: Record<string, string> = {}, ...more: (Node | null)[]): HTMLElement {
  return h('main', { class: 'message', id: 'app', ...attrs },
    scene(null, h('h1', { class: 'msg', id: 'total' }, h('strong', { class: 'word' }, title)), body ? h('p', { class: 'say' }, body) : null, more), h('div', { class: 'below' }));
}

export function statusPage(s: Status): HTMLElement {
  const [title, body = ''] = PHASE[s.phase] ?? ['状态未知', `阶段：${s.phase}`];
  const denied = s.phase === 'storage_error' && ['datadir', 'lock', 'marker', 'settings_io'].includes(s.code ?? '');
  const again = ['recovery_needed', 'storage_error', 'config_error', 'source_error'].includes(s.phase) && s.code !== 'close_failed';
  const code = s.code && (CODE[s.code] ?? (BUSY.has(s.phase) ? '' : `代码：${s.code}`));
  return message(denied ? '本机存储有问题，没法记录' : title, body, { 'data-phase': s.phase, 'aria-live': 'polite' },
    code ? h('p', { class: 'say code' }, code) : null,
    again ? h('div', { class: 'acts' }, h('button', { class: 'btn solid', 'data-dact': 'retry', 'data-fk': 'd-retry' }, icon('retry'), '重试'),
      s.phase === 'config_error' ? h('button', { class: 'btn', 'data-page': 'apps', 'data-fk': 'd-apps' }, '看看应用') : null) : null);
}

export type Dismiss = { kind: 'last' | 'reset' | 'settled' } | { kind: 'write'; lost: number; unconfirmed: number };
export interface Banner { id: string; text: string; tone: 'info' | 'warn'; action?: [cmd: string, label: string]; dismiss?: Dismiss }

/** `applying`: new settings are taking longer than a blink. */
export function banners(c: ConnInfo | null, s: Status | null, unsavedPause: boolean, applying = false): Banner[] {
  const out: Banner[] = [];
  const add = (id: string, tone: Banner['tone'], text: string, action?: Banner['action'], dismiss?: Dismiss) =>
    out.push({ id, tone, text, ...(action ? { action } : {}), ...(dismiss ? { dismiss } : {}) });
  if (c?.state === 'disconnected') {
    if (c.canStart) add('conn', 'warn', '后台没有在运行', ['start', '启动 OhMyTai']);
    else if (c.stopping) add('conn', 'warn', '和后台断开了，它可能正在退出');
    else add('conn', 'warn', '和后台断开了，正在重连…', ['reconnect', '立即重试']);
  } else if (c?.state === 'mismatch') add('conn', 'warn', '正在运行的是另一个版本的 OhMyTai。从托盘退出它，再重新打开。');
  else if (c?.state === 'exiting') add('conn', 'info', '正在退出…');
  if (!s) return out;
  if (s.settled === 'first') add('settled', 'info', '装好了，以后从开始菜单打开。解压的文件夹可以删掉。', undefined, { kind: 'settled' });
  else if (s.settled === 'update') add('settled', 'info', '换成新版了。解压的文件夹可以删掉。', undefined, { kind: 'settled' });
  const trayDown = s.tray === 'unavailable' || s.tray === 'retrying';
  if (s.ipc === 'failed' || s.ipc === 'squatted') {
    add('ipc', 'warn', trayDown ? '托盘和本机通信都用不了。到任务栏的 OhMyTai 状态窗口里确认退出，再重新启动。' : '本机通信出了问题。从托盘退出，再重新启动。');
  } else if (trayDown) add('tray', 'warn', '托盘图标暂时用不了。再双击一次 OhMyTai，可以打开状态窗口退出后台。');
  if (s.phase === 'source_retry') add('src', 'warn', '记录暂时中断，正在自动重试');
  if (applying) add('cfg', 'info', '正在应用设置…');
  if (s.autostartState === 'mismatch') add('autostart', 'warn', 'Windows 里的启动项和设置不一致', c?.state === 'connected' ? ['settings', '去设置'] : undefined);
  else if (s.autostartState) add('autostart', 'warn', '没法核对 Windows 的启动项。检查一下系统启动项和应用权限。');
  const pausedForLast = s.unclean && s.paused && s.consent;
  if (s.lastExit && s.lastExit !== 'ok') {
    add('last', 'warn', [
      ({ source_failed: '上次运行时记录中断过，可能少记了一会儿。', close_failed: '上次没能确认数据库已经关好。', write_failed: '上次运行时写入出过错。' } as Record<string, string>)[s.lastExit] ?? '上次退出没有做完。',
      s.lastLost ? `确认丢了 ${s.lastLost} 秒。` : '',
      s.lastUnconfirmed ? `有 ${s.lastUnconfirmed} 秒还不确定有没有存上。` : '',
      pausedForLast ? '现在先暂停着，没问题就点“继续”。' : '',
    ].join(''), undefined, { kind: 'last' });
  } else if (pausedForLast) {
    add('unclean', 'warn', '上次没有正常结束，现在先暂停着，没问题就点“继续”。', undefined, { kind: 'last' });
  }
  if (s.settings === 'unsaved' || unsavedPause) add('save', 'warn', `${unsavedPause || s.paused ? '已经暂停。' : ''}设置还没存上，稍后会自动重试。`);
  if (s.settings === 'reset') add('reset', 'warn', '设置文件读不出来，已经恢复成默认的。原来的文件改了名，还留着。', undefined, { kind: 'reset' });
  if (s.read === 'stalled') add('read', 'warn', '读取卡住了，页面上的数据可能不是最新的。');
  const w = s.write;
  if (w) {
    const ongoing = [
      w.state === 'failed' && '写入已经停止，数据文件请留着别动。',
      w.state === 'verifying' && '正在核对写入结果。',
      w.full || w.state === 'full' ? '内存里等着写入的数据满了，新的记录可能会丢。' : w.near && '内存里等着写入的数据快满了。',
      w.class === 'full' && '磁盘空间不够了。',
      w.delayed && '已经至少 30 秒没存上了。',
    ].filter(Boolean);
    const newLoss = w.lost > (s.seenLost ?? 0) || w.unconfirmed > (s.seenUnconfirmed ?? 0);
    const loss = (newLoss || ongoing.length) ? [
      w.lost > 0 && `这次运行确认丢了 ${w.lost} 秒。`,
      w.unconfirmed > 0 && `另有 ${w.unconfirmed} 秒还不确定有没有存上。`,
    ].filter(Boolean) : [];
    const notes = [...ongoing, ...loss];
    if (notes.length) add('write', 'warn', notes.join(''), undefined, !ongoing.length && newLoss ? { kind: 'write', lost: w.lost, unconfirmed: w.unconfirmed } : undefined);
  }
  if (s.zone === 'fallback') add('zone', 'info', '认不出系统时区，重启 OhMyTai 试试。');
  return out;
}

export function bannerRows(list: Banner[]): HTMLElement[] {
  return list.map((b) => h('div', { class: `banner ${b.tone}`, 'data-banner': b.id }, icon(b.tone === 'warn' ? 'warn' : 'info'), h('span', null, b.text),
    b.action ? h('button', { class: 'btn', 'data-dact': b.action[0], 'data-fk': `b-${b.action[0]}` }, b.action[1]) : null,
    b.dismiss ? h('button', { class: 'btn', 'data-dismiss': b.id, 'data-fk': `d-${b.id}` }, '知道了') : null));
}
