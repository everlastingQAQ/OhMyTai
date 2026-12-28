import { both, words } from '../i18n/words.ts';

const said = words({ unnamed: both('（未命名）', '(unnamed)') });

const CONTROL = /[\u0000-\u001f\u007f-\u009f​-‏‪-‮⁠-⁩﻿]/g;

/**
 * Text from the data source (app names, domains, categories). Strips control,
 * zero-width and bidi-override characters and caps the length. Callers still
 * set it via textContent only.
 */
export function safeText(s: string, max = 80): string {
  const t = s.replace(CONTROL, '').trim();
  const chars = [...t];
  return chars.length > max ? chars.slice(0, max - 1).join('') + '…' : t || said.unnamed;
}
