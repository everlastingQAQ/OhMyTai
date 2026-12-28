// How long a pause can last and how one is told: the same in the bar, in the
// tray panel and in the tray's menu.

import type { PauseFor } from '../data/source.ts';
import { both, words } from '../i18n/words.ts';
import { h } from './dom.ts';

const t = words({
  half: both('30 分钟', '30 minutes'),
  hour: both('1 小时', '1 hour'),
  tomorrow: both('到明天', 'Until tomorrow'),
  ever: both('一直暂停', 'Until I resume'),
  paused: both('已暂停', 'Paused'),
  /** The background words the end itself, in the same language: "18:03", "tomorrow", "Jan 3". */
  until: both((end: string) => `已暂停，${end}${end.includes(':') ? ' ' : ''}继续`, (end) => `Paused until ${end}`),
});

/** In the order offered; '' is a pause until it is ended. */
export const pauses = (): readonly (readonly [length: PauseFor | '', say: string])[] => [['30m', t.half], ['1h', t.hour], ['tomorrow', t.tomorrow], ['', t.ever]];

/** `resumes`: "18:03", "明天" or a date; '' for a pause without an end. */
export const pausedText = (resumes: string): string => (resumes ? t.until(resumes) : t.paused);

/** The choices, opened by a button with `popovertarget` of this id. */
export const pauseMenu = (id: string): HTMLElement => h('div', { class: 'menu', id, popover: '' },
  pauses().map(([length, say], i) => h('button', { type: 'button', 'data-act': 'pause-for', 'data-for': length, 'data-fk': `pause-for:${length}`, autofocus: i === 0 }, say)));
