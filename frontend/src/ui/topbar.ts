// The bar every page shares: where you are, and whether it is recording.

import type { CaptureView, Recorder } from '../capture.ts';
import { language } from '../i18n/lang.ts';
import { both, words } from '../i18n/words.ts';
import { h } from './dom.ts';
import { icon } from './icons.ts';
import { pausedText, pauseMenu } from './pause.ts';

export type Tab = 'time' | 'apps' | 'settings';

const TABS = ['time', 'apps', 'settings'] as const satisfies readonly Tab[];
const t = words({
  time: both('概览', 'Overview'), apps: both('应用', 'Apps'), settings: both('设置', 'Settings'),
  none: both('未连接', 'Not connected'), demo: both('示例数据', 'Sample data'), off: both('没有在记录', 'Not recording'), loading: both('读取中', 'Loading'),
  recording: both('正在记录', 'Recording'), paused: both('已暂停', 'Paused'), retrying: both('正在重试', 'Retrying'), error: both('状态未知', 'Status unknown'),
  pause: both('暂停', 'Pause'), resume: both('继续', 'Resume'),
  pages: both('页面', 'Pages'),
});

/** Says what is really known; without a host nothing claims to record. */
type Shown = Pick<Recorder, 'view' | 'busy' | 'timed' | 'resumes'>;

function recorderBox({ view, busy, timed, resumes }: Shown): HTMLElement {
  const paused = view === 'paused', live = (view === 'recording' || paused) && !busy;
  // Where the host can end a pause by itself, the button asks how long.
  const asks = timed === true && view === 'recording' && !busy;
  return h('div', { class: 'rec', id: 'rec', 'data-state': view },
    h('span', { class: 'lbt', role: 'status' }, h('i', { class: 'dot', 'aria-hidden': 'true' }), paused ? pausedText(resumes ?? '') : t[view satisfies CaptureView]),
    view === 'off' ? null : h('button', {
      class: `btn${paused ? ' solid' : ''}`, 'data-act': 'pause', 'data-fk': 'pause', popovertarget: asks ? 'pause-for' : null,
      disabled: view === 'retrying', 'aria-disabled': live ? null : 'true', 'aria-busy': busy ? 'true' : null,
    }, icon(paused ? 'play' : 'pause'), paused ? t.resume : t.pause),
    asks ? pauseMenu('pause-for') : null);
}

/** Draws the bar and keeps the focus in it. `tab` is null where there is nothing to go to; `desktop`: 应用 and 设置 exist. */
export function drawBar(bar: HTMLElement, tab: Tab | null, desktop: boolean, rec: Shown): void {
  const is = [tab, desktop, rec.view, rec.busy, rec.timed, rec.resumes, language()].join();
  if (bar.dataset.is === is) return;
  bar.dataset.is = is;
  const active = document.activeElement as HTMLElement | null, key = active && bar.contains(active) ? active.dataset.fk : undefined;
  bar.replaceChildren(h('div', { class: 'brand' }, icon('logo'), 'OhMyTai'),
    tab ? h('nav', { 'aria-label': t.pages }, TABS.map((id) => h('button', {
      class: 'to', 'data-page': id, 'data-fk': `nav:${id}`, 'aria-current': id === tab ? 'page' : null, 'aria-disabled': !desktop && id !== 'time' ? 'true' : null,
    }, t[id]))) : h('div', { class: 'to' }),
    recorderBox(rec));
  if (key) [...bar.querySelectorAll<HTMLButtonElement>('[data-fk]')].find((e) => e.dataset.fk === key && !e.disabled)?.focus({ preventScroll: true });
}
