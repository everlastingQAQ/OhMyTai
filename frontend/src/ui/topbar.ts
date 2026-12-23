// The bar every page shares: where you are, and whether it is recording.

import type { CaptureView, Recorder } from '../capture.ts';
import { h } from './dom.ts';
import { icon } from './icons.ts';

export type Tab = 'time' | 'apps' | 'settings';

const TABS: [Tab, string][] = [['time', '概览'], ['apps', '应用'], ['settings', '设置']];
const STATE: Record<CaptureView, string> = {
  none: '未连接', demo: '示例数据', off: '没有在记录', loading: '读取中', recording: '正在记录', paused: '已暂停', retrying: '正在重试', error: '状态未知',
};

/** Says what is really known; without a host nothing claims to record. */
function recorderBox({ view, busy }: Pick<Recorder, 'view' | 'busy'>): HTMLElement {
  const paused = view === 'paused', live = (view === 'recording' || paused) && !busy;
  return h('div', { class: 'rec', id: 'rec', 'data-state': view },
    h('span', { class: 'lbt', role: 'status' }, h('i', { class: 'dot', 'aria-hidden': 'true' }), STATE[view]),
    view === 'off' ? null : h('button', {
      class: `btn${paused ? ' solid' : ''}`, 'data-act': 'pause', 'data-fk': 'pause',
      disabled: view === 'retrying', 'aria-disabled': live ? null : 'true', 'aria-busy': busy ? 'true' : null,
    }, icon(paused ? 'play' : 'pause'), paused ? '继续' : '暂停'));
}

/** Draws the bar and keeps the focus in it. `tab` is null where there is nothing to go to; `desktop`: 应用 and 设置 exist. */
export function drawBar(bar: HTMLElement, tab: Tab | null, desktop: boolean, rec: Pick<Recorder, 'view' | 'busy'>): void {
  const is = [tab, desktop, rec.view, rec.busy].join();
  if (bar.dataset.is === is) return;
  bar.dataset.is = is;
  const active = document.activeElement as HTMLElement | null, key = active && bar.contains(active) ? active.dataset.fk : undefined;
  bar.replaceChildren(h('div', { class: 'brand' }, icon('logo'), 'OhMyTai'),
    tab ? h('nav', { 'aria-label': '页面' }, TABS.map(([id, name]) => h('button', {
      class: 'to', 'data-page': id, 'data-fk': `nav:${id}`, 'aria-current': id === tab ? 'page' : null, 'aria-disabled': !desktop && id !== 'time' ? 'true' : null,
    }, name))) : h('div', { class: 'to' }),
    recorderBox(rec));
  if (key) [...bar.querySelectorAll<HTMLButtonElement>('[data-fk]')].find((e) => e.dataset.fk === key && !e.disabled)?.focus({ preventScroll: true });
}
