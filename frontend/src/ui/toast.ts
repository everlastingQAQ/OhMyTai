import { h } from './dom.ts';

export interface Toast { el: HTMLElement; say(text: string, undo?: { label: string; run(): void }): void; hide(): void }

/** One short line at the bottom; it may offer to take the action back. */
export function createToast(): Toast {
  const el = h('div', { class: 'toast', role: 'status', 'aria-live': 'polite' });
  let timer = 0;
  const hide = () => { clearTimeout(timer); el.classList.remove('show'); };
  return {
    el, hide,
    say(text, undo) {
      clearTimeout(timer);
      const button = undo ? h('button', { class: 'link' }, undo.label) : null;
      button?.addEventListener('click', () => { hide(); undo!.run(); }, { once: true });
      el.replaceChildren(text, ...(button ? [button] : []));
      el.classList.add('show');
      timer = window.setTimeout(hide, undo ? 6000 : 2600);
    },
  };
}
