// The two things asked of every page in both languages, for any suite to call
// on a page in any state:
//
//   await english(p, 'the week', { data: ['记事本'] })
//     no Chinese in the English interface, accessible names included, but what
//     the user or an app supplied; and nothing cut off, wider than its place,
//     on top of something else or broken over two lines that should be one.
//
//   const before = await said(p)
//     what a page says and where, digits aside. `differences(before, after)`
//     holds a Chinese page against the same one of an earlier build.
//
//   const before = await boxes(p)
//     the same for where every box is, which also tells of what says nothing:
//     a switch, a swatch, a field. `moved(before, after)` compares two.
import assert from 'node:assert/strict';

const none = (found, what) => {
  const bad = [...new Set(found)];
  assert.ok(!bad.length, `${what}: ${bad.join(' | ')}`);
};

/** A language is called what it calls itself. */
const NAMES = ['中文'];

/** Every text of the page, shown or not, and every accessible name; `shown` with its place for what is on show. */
export const said = (p) => p.evaluate(() => {
  const out = [];
  if (document.title) out.push({ text: document.title, of: 'title' });
  const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT), range = document.createRange();
  for (let n; (n = walk.nextNode());) {
    const e = n.parentElement, text = n.data.trim();
    if (!text || e.closest('script, style, noscript')) continue;
    const shown = e.checkVisibility({ visibilityProperty: true, opacityProperty: true });
    range.selectNodeContents(n);
    const r = range.getBoundingClientRect();
    out.push({ text, of: 'text', ...(shown && r.width ? { at: [r.x, r.y, r.width, r.height].map(Math.round) } : {}) });
  }
  for (const e of document.body.querySelectorAll('*')) {
    for (const name of ['aria-label', 'aria-description', 'aria-valuetext', 'title', 'placeholder', 'alt', 'data-tip', 'label']) {
      const text = e.getAttribute(name)?.trim();
      if (text) out.push({ text, of: name });
    }
    if (e.matches('input[type=button], input[type=submit]') && e.value) out.push({ text: e.value, of: 'value' });
  }
  return out;
});

const HAN = /[\u3000-\u303f\u3400-\u9fff\uff00-\uffef]/;

/** No Chinese but `data`: names the user or an app supplied, as they are. */
export async function noChinese(p, where, { data = [] } = {}) {
  const own = [...data, ...NAMES].sort((a, b) => b.length - a.length);
  const bad = (await said(p)).filter((s) => HAN.test(own.reduce((text, d) => text.replaceAll(d, ''), s.text))).map((s) => `${s.of}: ${s.text}`);
  none(bad, `Chinese in the English interface, ${where}`);
}

/**
 * Nothing cut off, off the window, on top of something else, or on two lines
 * where one is meant, and in the rounded face no quotation mark as wide as a
 * Chinese one. `long`: selectors of what may be cut short, for names
 * that are told in full elsewhere.
 */
export async function fits(p, where, { long = '' } = {}) {
  const bad = await p.evaluate((long) => {
    const out = [], top = [...document.querySelectorAll('dialog[open], [popover]:popover-open')].pop() ?? document.body;
    const name = (e, text) => `${e.tagName.toLowerCase()}${typeof e.className === 'string' && e.className ? `.${e.className.trim().replace(/\s+/g, '.')}` : ''} "${(text ?? e.textContent).trim().slice(0, 40)}"`;
    // What only a screen reader hears is clipped away on purpose.
    const seen = (e) => e.checkVisibility({ visibilityProperty: true, opacityProperty: true }) && !e.closest('.sr, .unseen');
    const root = document.querySelector('#root, #fly') ?? document.body;
    for (const e of [document.documentElement, root]) if (e.scrollWidth > e.clientWidth + 1) out.push(`wider than the window: ${e.scrollWidth} > ${e.clientWidth}`);
    /** What a text belongs to for lying on another: what scrolls or stays put by itself. */
    const layer = (e) => { for (let x = e; x && x !== top; x = x.parentElement) if (/fixed|sticky/.test(getComputedStyle(x).position)) return x; return top; };
    const runs = [];
    const walk = document.createTreeWalker(top, NodeFilter.SHOW_TEXT), range = document.createRange();
    for (let n; (n = walk.nextNode());) {
      const e = n.parentElement, text = n.data.trim();
      if (!text || !seen(e) || e.closest('option, .tip:not(.show), .toast:not(.show)')) continue;
      // The rounded face draws these as Chinese has them, a whole letter wide, on
      // every system. (Other text falls back to Windows' own, absent here.)
      if (/^"?Round\b/.test(getComputedStyle(e).fontFamily)) for (const mark of n.data.matchAll(/[‘’“”]/g)) {
        range.setStart(n, mark.index); range.setEnd(n, mark.index + 1);
        if (range.getBoundingClientRect().width > 0.7 * parseFloat(getComputedStyle(e).fontSize)) out.push(`a full-width ${mark[0]}: ${name(e, text)}`);
      }
      range.selectNodeContents(n);
      const rects = [...range.getClientRects()].filter((r) => r.width > 1 && r.height > 1);
      for (const r of rects) {
        // What of it can be seen: a box that scrolls shows the rest when asked to.
        let { left, right, top: head, bottom: foot } = r, scrolled = false;
        // A line's box is taller than its letters, the more so the larger they are.
        const air = r.height * 0.18, slack = Math.max(1.5, air);
        for (let x = e; x && x !== document.body; x = x.parentElement) {
          const s = getComputedStyle(x), c = x.getBoundingClientRect();
          // The sky only cuts off the glow of its sun.
          if (x.matches('.scene')) continue;
          for (const [axis, over, a, b] of [['x', s.overflowX, 'left', 'right'], ['y', s.overflowY, 'top', 'bottom']]) {
            if (over === 'visible') continue;
            const cut = axis === 'x' ? left < c.left - 1.5 || right > c.right + 1.5 : head < c.top - slack || foot > c.bottom + slack;
            if (/auto|scroll/.test(over)) scrolled ||= cut && axis === 'y';
            else if (cut && !scrolled && !(long && x.matches(long))) out.push(`cut ${axis === 'x' ? 'at a side' : 'at top or foot'}: ${name(e, text)} by ${name(x, '')}`);
            left = Math.max(left, axis === 'x' ? c[a] : left);
            if (axis === 'x') right = Math.min(right, c[b]); else { head = Math.max(head, c[a]); foot = Math.min(foot, c[b]); }
          }
        }
        if (r.left < -1.5 || r.right > innerWidth + 1.5) out.push(`off the window: ${name(e, text)} ${Math.round(r.left)}–${Math.round(r.right)}`);
        if (right - left > 2 && foot - head > 2 && !e.closest('.tip, .toast')) runs.push({ e, text, left, right, head: Math.max(head, r.top + air), foot: Math.min(foot, r.bottom - air), layer: layer(e) });
      }
    }
    for (let i = 0; i < runs.length; i++) {
      const a = runs[i];
      for (let j = i + 1; j < runs.length; j++) {
        const b = runs[j];
        if (a.e === b.e || a.layer !== b.layer) continue;
        const w = Math.min(a.right, b.right) - Math.max(a.left, b.left), h = Math.min(a.foot, b.foot) - Math.max(a.head, b.head);
        if (w > 2 && h > 2) out.push(`on top of each other: ${name(a.e, a.text)} and ${name(b.e, b.text)}`);
      }
    }
    for (const e of top.querySelectorAll('*')) {
      if (!seen(e) || (long && e.matches(long))) continue;
      const s = getComputedStyle(e);
      if (s.textOverflow === 'ellipsis' && e.scrollWidth > e.clientWidth + 1) out.push(`cut short: ${name(e)}`);
      else if (e.matches('button, .to, th, .seg, .lbt') && e.clientWidth && s.overflowX === 'visible' && e.scrollWidth > e.clientWidth + 1) out.push(`spills out: ${name(e)} ${e.scrollWidth} > ${e.clientWidth}`);
      if (e.matches('.btn, .seg button, nav .to, .lbt')) {
        const lines = new Set();
        const inner = document.createTreeWalker(e, NodeFilter.SHOW_TEXT);
        for (let n; (n = inner.nextNode());) if (n.data.trim() && seen(n.parentElement)) { range.selectNodeContents(n); for (const r of range.getClientRects()) lines.add(Math.round((r.top + r.height / 2) / 8)); }
        const at = [...lines].sort((a, b) => a - b);
        if (at.length && at.at(-1) - at[0] > 1) out.push(`on two lines: ${name(e)}`);
      }
    }
    return out;
  }, long);
  none(bad, `does not fit, ${where}`);
}

export async function english(p, where, options = {}) {
  await noChinese(p, where, options);
  await fits(p, where, options);
}

/**
 * Takes 语言 off a page, which an earlier build does not have: in one column it
 * pushes down all that is under it, and the rest has to lie as it did.
 */
export const withoutLanguage = (p) => p.evaluate(() => document.querySelector('.language')?.remove());

/**
 * Takes off the page of an earlier build what 概览 has given up since: how each
 * row and category changed, and the rows and categories of what was used then
 * and not now. The page compared with it has to be without them by itself.
 */
export const withoutComparisons = (p) => p.evaluate(() => {
  for (const e of document.querySelectorAll('.rank li.gone, .rank .change')) e.remove();
  for (const e of document.querySelectorAll('.tabs button[aria-pressed=false] i')) if (e.textContent === '0%') e.parentElement.remove();
  for (const e of document.querySelectorAll('.rank.compared')) e.classList.remove('compared');
});

/** Where every box of the page is, in the order of the document. `.beside` only holds what was there before. */
export const boxes = (p) => p.evaluate(() => [...document.body.querySelectorAll('*:not(.beside)')].map((e) => {
  const r = e.getBoundingClientRect();
  return { of: `${e.tagName.toLowerCase()}.${[...e.classList].join('.')}`, at: [r.x, r.y, r.width, r.height].map(Math.round) };
}));

/** Where the boxes of two pages, as `boxes` has them, are more than `by` pixels apart. */
export function moved(before, after, by = 2) {
  for (let i = 0; i < Math.max(before.length, after.length); i++) {
    if (before[i]?.of !== after[i]?.of) return [`not the same boxes from the ${i + 1}th on: ${before[i]?.of} → ${after[i]?.of}`];
  }
  return before.flatMap((s, i) => (s.at.some((v, k) => Math.abs(v - after[i].at[k]) > by) ? [`${s.of}: ${s.at} → ${after[i].at}`] : []));
}

/** Digits aside: the two pages were not drawn in the same second. */
const plain = (s) => s.replace(/\d+/g, '0').replace(/\s+/g, ' ');

/** Where two pages, as `said` has them, differ in their words or, by more than `by` pixels, in their places. */
export function differences(before, after, by = 2) {
  const out = [];
  const key = (s) => `${s.of}: ${plain(s.text)}`;
  const a = before.map(key), b = after.map(key);
  for (let i = 0; i < Math.max(a.length, b.length); i++) if (a[i] !== b[i]) return [`words differ from the ${i + 1}th on: ${a.slice(i, i + 4).join(' | ')} → ${b.slice(i, i + 4).join(' | ')}`];
  before.forEach((s, i) => {
    const t = after[i];
    if (!s.at !== !t.at) out.push(`${s.text}: ${s.at ? 'no longer shown' : 'now shown'}`);
    else if (s.at && s.at.some((v, k) => Math.abs(v - t.at[k]) > by)) out.push(`${s.text}: ${s.at} → ${t.at}`);
  });
  return out;
}
