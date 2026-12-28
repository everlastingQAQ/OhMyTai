// Static inline icons. Constant markup only, never data.

const line = (d: string, width = 2) =>
  `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="${width}" stroke-linecap="round" stroke-linejoin="round">${d}</svg>`;

const SVG = {
  logo: '<svg viewBox="0 0 28 28"><path d="M4.5 17.5a9.5 9.5 0 1 1 19 0Z" fill="currentColor"/><path d="M3 22.5h22" stroke="currentColor" stroke-width="2.6" stroke-linecap="round"/></svg>',
  pause: line('<path d="M8.5 6v12M15.5 6v12"/>', 3.2),
  play: '<svg viewBox="0 0 24 24" fill="currentColor"><path d="M7.5 5.6v12.8a1 1 0 0 0 1.5.86l10.6-6.4a1 1 0 0 0 0-1.72L9 4.74a1 1 0 0 0-1.5.86Z"/></svg>',
  left: line('<path d="M14.5 6l-6 6 6 6"/>'),
  right: line('<path d="M9.5 6l6 6-6 6"/>'),
  down: line('<path d="M6.5 9.5l5.5 5.5 5.5-5.5"/>'),
  back: line('<path d="M19 12H5.5M11 6l-6 6 6 6"/>', 2.2),
  dots: '<svg viewBox="0 0 24 24" fill="currentColor"><circle cx="5.5" cy="12" r="1.9"/><circle cx="12" cy="12" r="1.9"/><circle cx="18.5" cy="12" r="1.9"/></svg>',
  close: line('<path d="M7 7l10 10M17 7L7 17"/>'),
  done: line('<circle cx="12" cy="12" r="10"/><path d="M7.2 12.4l3.2 3.2 6.4-7"/>', 1.7),
  plus: line('<path d="M12 5v14M5 12h14"/>'),
  undo: line('<path d="M8.5 5L4.5 9l4 4"/><path d="M5 9h9a5 5 0 0 1 0 10h-3"/>'),
  retry: line('<path d="M19 12a7 7 0 1 1-2.1-5M19 3.5V8h-4.5"/>'),
  search: line('<circle cx="11" cy="11" r="6.5"/><path d="M16 16l4 4"/>'),
  info: line('<circle cx="12" cy="12" r="8.5"/><path d="M12 11.3v4.7M12 8v.01"/>'),
  download: line('<path d="M12 4v11M7 11l5 5 5-5M5 20h14"/>'),
  restore: line('<path d="M4 12a8 8 0 1 0 3-6.2M4 4v5h5"/>'),
  table: line('<path d="M4 5h16v14H4zM4 10h16M10 10v9"/>'),
  warn: line('<path d="M12 4.5l8.5 15h-17Z"/><path d="M12 10.5v3.7M12 16.8v.01"/>'),
} as const;

export type IconName = keyof typeof SVG;

const cache = new Map<IconName, Element>();

export function icon(name: IconName): Element {
  let tpl = cache.get(name);
  if (!tpl) {
    const t = document.createElement('template');
    t.innerHTML = SVG[name];
    tpl = t.content.firstElementChild!;
    tpl.setAttribute('aria-hidden', 'true');
    tpl.setAttribute('focusable', 'false');
    tpl.setAttribute('class', 'i');
    cache.set(name, tpl);
  }
  return tpl.cloneNode(true) as Element;
}
