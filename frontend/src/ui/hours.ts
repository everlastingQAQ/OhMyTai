// What the two charts of the hours of use share.

import { both, words } from '../i18n/words.ts';
import { css, h, pct } from './dom.ts';

const t = words({ oclock: both(' 点', '') });

/** The hours named under a chart of a whole day. */
export const hourScale = (): HTMLElement => h('div', { class: 'scale', 'aria-hidden': 'true' },
  [0, 6, 12, 18, 24].map((hour) => css(h('span', null, hour, hour ? '' : t.oclock), { left: pct(hour / 24) })));

/** Of this colour the warm one of the weekend would not be told apart. */
export const warm = (hue: string): boolean => /--c-(amber|coral|rose|brown)\)/.test(hue);
