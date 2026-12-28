// 语言, beside 外观: the language OhMyTai speaks, in this window, the tray and
// its notices. The choice is told to the background; the status that follows
// has everything worded anew.

import { onLanguage } from '../i18n/lang.ts';
import { both, words } from '../i18n/words.ts';
import { h } from '../ui/dom.ts';

const t = words({
  title: both('语言', 'Language'),
  row: both('界面语言', 'Display language'),
  system: both('跟随系统', 'Match Windows'),
  failed: both('没改成，再试一次', 'Couldn’t change it. Try again'),
});

/** A language is called what it calls itself, whichever is in force. */
const CHOICES: readonly (readonly [id: string, name: () => string])[] = [['system', () => t.system], ['zh', () => '中文'], ['en', () => 'English']];
/** The phases in which the background takes the choice (hostapi). */
const TAKES = new Set(['consent_needed', 'recording', 'paused', 'source_retry', 'source_error', 'config_error']);

export interface LanguageRow {
  el: HTMLElement;
  /** As the status has it now. */
  sync(choice: string | undefined, phase: string): void;
}

export function createLanguageRow(choose: (choice: string) => Promise<unknown>, say: (text: string) => void): LanguageRow {
  let sending = false;
  const title = h('h2', { id: 'language-h' });
  const buttons = CHOICES.map(([id]) => h('button', { type: 'button', 'data-language': id, 'data-fk': `language:${id}` }));
  const name = h('span', null);
  const el = h('section', { class: 'group language', 'aria-labelledby': 'language-h' }, title,
    h('div', { class: 'pane' }, name, h('div', { class: 'seg solid', role: 'group', 'aria-labelledby': 'language-h' }, buttons)));
  const word = () => {
    title.textContent = t.title;
    name.textContent = t.row;
    buttons.forEach((b, i) => { b.textContent = CHOICES[i]![1](); });
  };
  word();
  // It lasts as long as the page it is in.
  onLanguage(word);
  el.addEventListener('click', (e) => {
    const b = (e.target as Element).closest<HTMLButtonElement>('button[data-language]');
    if (!b || b.disabled || sending || b.getAttribute('aria-pressed') === 'true') return;
    sending = true;
    void choose(b.dataset.language!).catch(() => say(t.failed)).finally(() => { sending = false; });
  });
  return {
    el,
    sync(choice, phase) {
      // The page it is in is about to be drawn anew, which takes the focus off whatever is moved.
      const held = el.contains(document.activeElement) ? (document.activeElement as HTMLElement) : null;
      if (held) queueMicrotask(() => { if (document.activeElement === document.body && held.isConnected) held.focus({ preventScroll: true }); });
      for (const b of buttons) {
        b.setAttribute('aria-pressed', String(b.dataset.language === (choice ?? 'system')));
        b.disabled = !TAKES.has(phase);
      }
    },
  };
}
