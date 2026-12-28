// 外观: when the window is light and when dark, and the colour of either. A
// small window shows each of the two as it will be; what is chosen counts at
// once and is kept by the window process.

import { onLanguage } from '../i18n/lang.ts';
import { both, words } from '../i18n/words.ts';
import { css, h } from '../ui/dom.ts';
import { lightAt, panes, shine, styleText, type Mode, type Sky, type Style } from '../ui/light.ts';
import { colours, HOME, PRESETS, same, type Theme, type Tint } from '../ui/tint.ts';
import { amend } from '../ui/trail.ts';
import type { SavedLook, Transport } from './host.ts';

const t = words({
  sky: both('跟天色', 'Follow the daylight'),
  system: both('跟系统', 'Match Windows'),
  day: both('白天', 'Day'),
  dusk: both('傍晚', 'Dusk'),
  night: both('夜里', 'Night'),
  colorsOf: both((theme: string) => `${theme}的颜色`, (theme: string) => `${theme} color`),
  strengthOf: both((theme: string) => `${theme}的浓淡`, (theme: string) => `${theme} strength`),
  own: both('自己调', 'Custom'),
  color: both('颜色', 'Color'),
  strength: both('浓淡', 'Strength'),
  appearance: both('外观', 'Appearance'),
});

const MODES: [Mode, () => string][] = [['sky', () => t.sky], ['system', () => t.system], ['day', () => t.day], ['dusk', () => t.dusk], ['night', () => t.night]];
const THEMES: [Theme, () => string][] = [['day', () => t.day], ['night', () => t.night]];

/** 概览 in small: its bar, a number, and a day of bars under the sun or the moon. */
function picture(): HTMLElement {
  const bars = [22, 46, 58, 40, 52, 16, 34, 48, 28].map((y, i) => `<rect x="${22 + i * 29}" y="${148 - y}" width="16" height="${y}" rx="4"/>`).join('');
  const el = h('div', { class: 'mini', role: 'img' });
  el.innerHTML = `<svg viewBox="0 0 300 168" aria-hidden="true" focusable="false"><g fill="var(--ink)"><rect x="42" y="17" width="20" height="5" rx="2.5"/><g opacity=".5"><rect x="72" y="17" width="20" height="5" rx="2.5"/><rect x="102" y="17" width="20" height="5" rx="2.5"/></g></g>
<rect x="250" y="12" width="30" height="14" rx="4" fill="var(--tint-2)"/><path d="M20.5 22.5h13" stroke="var(--mark)" stroke-width="2" stroke-linecap="round"/><g fill="var(--main)"><path d="M22 19.5a5 5 0 1 1 10 0Z" fill="var(--mark)"/><rect x="45" y="27" width="14" height="2" rx="1"/>${bars}</g>
<path d="M20 148.5h260" stroke="var(--line)"/></svg>`;
  el.append(h('i'), h('b'));
  return el;
}

export function createLooks(sky: Sky, save: (s: Style) => void): { el: HTMLElement; wear(kept: SavedLook): void } {
  /** Whether someone turns the colour by themselves. */
  const own: Record<Theme, boolean> = { day: false, night: false };
  const preset = (t: Tint) => PRESETS.findIndex(([, p]) => same(p, t));
  const modes = h('div', { class: 'seg solid modes', role: 'group', 'aria-labelledby': 'look-h' }, MODES.map(([id]) => h('button', { 'data-look': id, 'data-fk': `look:${id}` })));

  const parts = THEMES.map(([theme, name]) => {
    const mini = picture(), one = (tint: Tint) => { const c = colours(theme, tint); return { '--a': c.sky(theme === 'day' ? '#a4d5f3' : '#1b274e'), '--b': c.paint.main! }; };
    const presets = PRESETS.map(([, tint], i) => css(h('button', { 'data-tint': i, 'data-fk': `tint:${theme}-${i}` }), one(tint)));
    const any = h('button', { class: 'any', 'data-tint': 'own', 'data-fk': `tint:${theme}-own` });
    const dots = h('div', { class: 'swatches', role: 'group' }, presets, any);
    const slide = (id: 'hue' | 'rich', max: number) => h('label', null, '', h('input', { class: 'range', type: 'range', min: 0, max, 'data-slide': id, 'data-fk': `slide:${theme}-${id}` }));
    const hue = slide('hue', 359), rich = slide('rich', 150), sliders = h('div', { class: 'sliders' }, hue, rich);
    const el = h('div', { class: 'theme' }, mini, dots, sliders), [hueIn, richIn] = [hue, rich].map((x) => x.querySelector('input')!) as [HTMLInputElement, HTMLInputElement];
    const change = (tint: Tint) => { sky.wear({ ...sky.style, [theme]: tint }); draw(); };
    dots.addEventListener('click', (e) => {
      const id = (e.target as Element).closest<HTMLElement>('button')?.dataset.tint;
      if (id === undefined) return;
      own[theme] = id === 'own';
      if (own[theme]) draw(); else { change(PRESETS[Number(id)]![1]); save(sky.style); }
    });
    sliders.addEventListener('input', () => change({ hue: Number(hueIn.value), rich: Number(richIn.value) }));
    sliders.addEventListener('change', () => save(sky.style));

    function show(): void {
      const { style } = sky, tint = style[theme], at = own[theme] ? -1 : preset(tint);
      // Whoever keeps the dusk sees it where the day is otherwise: it wears the day's colours.
      const dusk = style.mode === 'dusk' && theme === 'day', say = dusk ? t.dusk : name();
      shine(lightAt(0, Date.now() / 1000, { ...style, mode: dusk ? 'dusk' : theme }), mini);
      mini.setAttribute('aria-label', say);
      mini.querySelector('b')!.textContent = say;
      dots.setAttribute('aria-label', t.colorsOf(say));
      hueIn.setAttribute('aria-label', t.colorsOf(say));
      richIn.setAttribute('aria-label', t.strengthOf(say));
      presets.forEach((b, i) => { const preset = PRESETS[i]![0]; b.title = preset; b.setAttribute('aria-label', preset); });
      any.title = t.own;
      any.setAttribute('aria-label', t.own);
      hue.firstChild!.textContent = t.color;
      rich.firstChild!.textContent = t.strength;
      const kept = style.mode === 'dusk' ? 'day' : style.mode;
      el.classList.toggle('idle', kept !== theme && (kept === 'day' || kept === 'night'));
      dots.querySelectorAll('button').forEach((b, i) => b.setAttribute('aria-pressed', String(i === (at < 0 ? PRESETS.length : at))));
      sliders.hidden = at >= 0;
      hueIn.value = String(tint.hue);
      richIn.value = String(tint.rich);
      // Each track shows what it leads to.
      const of = (t: Partial<Tint>) => colours(theme, { ...HOME, ...t }).paint.main;
      css(hueIn, { '--track': Array.from({ length: 13 }, (_, i) => of({ hue: (i * 30) % 360 })).join(), '--at': of({ hue: tint.hue })! });
      css(richIn, { '--track': [0, 50, 100, 150].map((r) => of({ hue: tint.hue, rich: r })).join(), '--at': of(tint)! });
    }
    return { el, show };
  });

  const title = h('h2', { id: 'look-h' });
  /** The words are put on with the rest: the section is built once. */
  function draw(): void {
    title.textContent = t.appearance;
    MODES.forEach(([, name], i) => { modes.children[i]!.textContent = name(); });
    for (const b of modes.children) b.setAttribute('aria-pressed', String((b as HTMLElement).dataset.look === sky.style.mode));
    for (const p of parts) p.show();
  }
  modes.addEventListener('click', (e) => {
    const mode = (e.target as Element).closest<HTMLElement>('button')?.dataset.look as Mode | undefined;
    if (!mode || mode === sky.style.mode) return;
    sky.wear({ ...sky.style, mode });
    draw();
    save(sky.style);
  });
  draw();
  onLanguage(draw);
  return {
    el: h('section', { class: 'group looks', 'aria-labelledby': 'look-h' }, title, h('div', { class: 'pane' }, modes, h('div', { class: 'themes' }, parts.map((p) => p.el)))),
    /** Puts on what the window has kept, which a restored backup brought. */
    wear({ mode, day, night }) {
      sky.wear({ mode, day: { hue: day.hue, rich: day.rich }, night: { hue: night.hue, rich: night.rich } });
      amend('look', styleText(sky.style));
      own.day = own.night = false;
      draw();
    },
  };
}

/** Hands each choice to the window process, one at a time: of those that come meanwhile only the last counts. */
export function keeper(t: Transport, failed: () => void): (s: Style) => void {
  let next: Style | null = null, busy = false;
  return async (style) => {
    next = style;
    if (busy) return;
    busy = true;
    while (next) {
      const s: Style = next;
      next = null;
      const pane = panes(s), ok = await t.setLook?.({ mode: s.mode, day: { ...s.day, pane: pane.day }, night: { ...s.night, pane: pane.night } }).catch(() => false);
      if (ok) amend('look', styleText(s)); else if (!next) failed();
    }
    busy = false;
  };
}
