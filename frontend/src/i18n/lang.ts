// The language in force. The background decides it (the user's choice, else
// that of Windows) and tells it in the status; the page only takes it over, and
// Chinese holds until it has. The window's address names it too, for the first
// paint.

export type Lang = 'zh' | 'en';

let now: Lang = 'zh';
const listeners = new Set<() => void>();

export const language = (): Lang => now;

/**
 * For what is built once and stays: it has to word itself again. A page that is
 * drawn anew each time needs no more than to be drawn. Listeners hear in the
 * order they came, at once.
 */
export function onLanguage(listener: () => void): () => void {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

/** `said`: what the status names. Anything but "en" is Chinese. True when this is another language than before, so that what is on show has to be drawn again. */
export function setLanguage(said: unknown): boolean {
  const next: Lang = said === 'en' ? 'en' : 'zh';
  if (next === now) return false;
  now = next;
  // For the fonts, and for what the style sheets say of one language only (:lang).
  if (typeof document !== 'undefined') document.documentElement.lang = next === 'en' ? 'en' : 'zh-CN';
  for (const l of [...listeners]) l();
  return true;
}
