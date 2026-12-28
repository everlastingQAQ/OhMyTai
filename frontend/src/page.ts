// The pages without a desktop around them, for sample data and files: the bar
// with a recorder of its own, and 应用 and 设置 that only say where they are.

import { mount, type AppHandle } from './app.ts';
import { createRecorder } from './capture.ts';
import type { DaySource } from './data/source.ts';
import { both, words } from './i18n/words.ts';
import { h } from './ui/dom.ts';
import { createToast } from './ui/toast.ts';
import { drawBar, type Tab } from './ui/topbar.ts';
import { entry, settled } from './ui/trail.ts';

const t = words({ elsewhere: both((tab: string) => `${tab}要在桌面端里打开`, (tab: string) => `Open ${tab} in the desktop app`) });

export interface PageOptions { source: DaySource | null; clock?: () => number; refreshMs?: number }

export function startPage(root: HTMLElement, opts: PageOptions): { app: AppHandle; destroy(): void } {
  const { source } = opts, bar = h('header', { class: 'top' }), box = h('div', { class: 'host' }), toast = createToast();
  root.replaceChildren(bar, box, toast.el);
  const draw = () => drawBar(bar, 'time', false, rec);
  const rec = createRecorder(source?.capture, !source ? 'none' : source.capture ? 'loading' : source.kind === 'demo' ? 'demo' : 'none', draw, toast.say);
  draw();
  const app = mount(box, opts), life = new AbortController(), on = { signal: life.signal }, read = () => void rec.read();
  bar.addEventListener('click', (e) => {
    const b = (e.target as Element).closest<HTMLButtonElement>('button'), tab = b?.dataset.page as Tab | undefined;
    if (!b || b.disabled) return;
    if (tab === 'time') settled(() => app.home()); else if (tab) toast.say(t.elsewhere(b.textContent!)); else void rec.toggle();
  }, on);
  addEventListener('popstate', () => { if (entry()?.ohmytai !== 'apps' && entry()?.ohmytai !== 'settings') app.show(); }, on);
  document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'visible') read(); }, on);
  read();
  app.show();
  return { app, destroy() { life.abort(); rec.stop(); toast.hide(); app.destroy(); root.replaceChildren(); } };
}
