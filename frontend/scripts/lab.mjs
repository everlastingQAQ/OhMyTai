// What the browser suites share: options, a Chromium, a look for anything
// outside the window; and for the desktop suites scenes, each with a
// throwaway profile whose real background (desktop/cmd/devbridge, synthetic
// samples only) stands behind desktop.html.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:net';
import { homedir, tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { chromium } from 'playwright-core';

const args = process.argv.slice(2);
export const opt = (name, def) => { const i = args.indexOf(name); return i >= 0 ? args[i + 1] : def; };

/** CHROME_PATH, or the newest Chromium in the Playwright cache; with scrollbars, as the window has them. */
export function launch() {
  const cache = join(homedir(), '.cache', 'ms-playwright');
  const dir = existsSync(cache) && readdirSync(cache).filter((d) => /^chromium-\d+$/.test(d)).sort().pop();
  const exe = process.env.CHROME_PATH ?? (dir && join(cache, dir, 'chrome-linux64', 'chrome'));
  return chromium.launch({ ignoreDefaultArgs: ['--hide-scrollbars'], ...(exe && existsSync(exe) ? { executablePath: exe } : {}) });
}

/** A picture of what the window shows, or of the whole page, which the window scrolls in #root. */
export async function picture(p, path, whole) {
  const size = (h) => p.evaluate((h) => { const r = document.querySelector('#root'); if (r) { r.style.height = h && 'auto'; r.style.minHeight = h; } }, h);
  if (whole) await size('100vh');
  await p.screenshot({ path, fullPage: whole });
  if (whole) await size('');
}

/** Every word and control ends inside the window; what a box cuts off or scrolls on its own counts as far as that box shows it. */
export const noOverflow = async (p) => assert.deepEqual(await p.evaluate(() => {
  const root = document.querySelector('#root'), W = root.clientWidth, bad = [];
  const look = (r, e, what) => {
    if (!r.width || getComputedStyle(e).visibility !== 'visible' || e.closest('.tip, .toast')) return;
    let { left, right } = r;
    for (let x = e; x && x !== root; x = x.parentElement) {
      // The sky only cuts off the glow of its sun.
      if (getComputedStyle(x).overflowX === 'visible' || x.matches('.scene')) continue;
      const c = x.getBoundingClientRect();
      left = Math.max(left, c.left);
      right = Math.min(right, c.right);
    }
    if (right > left && (left < -1 || right > W + 1)) bad.push(`${what} ${Math.round(left)}–${Math.round(right)}`);
  };
  for (const e of root.querySelectorAll('button, select, input, .tile, .orb')) look(e.getBoundingClientRect(), e, e.className);
  const words = document.createTreeWalker(root, NodeFilter.SHOW_TEXT), range = document.createRange();
  while (words.nextNode()) { range.selectNodeContents(words.currentNode); look(range.getBoundingClientRect(), words.currentNode.parentElement, words.currentNode.data.slice(0, 20)); }
  for (const e of [root, document.documentElement]) if (e.scrollWidth > e.clientWidth) bad.push(`the page is wider than the window: ${e.scrollWidth} > ${e.clientWidth}`);
  return bad;
}), [], 'outside the window');

const eyes = new WeakMap();

/** Runs `look` in the page with `arg`, and with a picture of it as `window.seen`: its pixels, four numbers each, and its width. */
export async function seen(p, look, arg) {
  // Straight from Chromium, which packs it three times as fast as p.screenshot().
  if (!eyes.has(p)) eyes.set(p, await p.context().newCDPSession(p));
  const { data } = await eyes.get(p).send('Page.captureScreenshot', { format: 'png', optimizeForSpeed: true });
  await p.evaluate(async (png) => {
    const img = new Image();
    img.src = `data:image/png;base64,${png}`;
    await img.decode();
    const c = Object.assign(document.createElement('canvas'), { width: img.width, height: img.height }), g = c.getContext('2d', { willReadFrequently: true });
    g.drawImage(img, 0, 0);
    const lin = (v) => ((v /= 255) <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
    /** `bright`: brightness as WCAG has it, 0 to 1. */
    window.seen = { pixels: g.getImageData(0, 0, img.width, img.height).data, width: img.width, height: img.height, bright: (r, g, b) => 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b) };
  }, data);
  return p.evaluate(look, arg);
}

/**
 * Every word on show stands out from what lies behind it as WCAG AA asks for:
 * 4.5 to 1, large ones and those of what cannot be used or is yet to come 3.
 */
export const readable = async (p, where) => {
  // The toast goes by its own clock. It stays as it is now until the reading is
  // done: gone halfway, its white words would be measured against the page.
  const stay = (held) => p.evaluate((held) => {
    for (const t of document.querySelectorAll('.toast')) {
      const on = t.classList.contains('show');
      for (const [k, v] of Object.entries({ transition: 'none', opacity: on ? '1' : '0', visibility: on ? 'visible' : 'hidden', translate: on ? '-50%' : '-50% 12px' })) t.style[k] = held ? v : '';
      t.toggleAttribute('data-held', held && on);
    }
  }, held);
  await stay(true);
  try { await measure(p, where); } finally { await stay(false); }
};

async function measure(p, where) {
  // One colour may still be fading into another.
  await p.evaluate(() => Promise.all(document.getAnimations().filter((a) => Number.isFinite(a.effect?.getComputedTiming().endTime)).map((a) => a.finished.catch(() => {}))));
  const words = await p.evaluate(() => {
    const out = [], walk = document.createTreeWalker(document.querySelector('dialog[open]') ?? document.querySelector('#root, #fly'), NodeFilter.SHOW_TEXT), range = document.createRange();
    // However a colour is written, painting it tells its red, green, blue and how much of it covers.
    const brush = document.createElement('canvas').getContext('2d', { willReadFrequently: true }), known = new Map();
    const paint = (c) => {
      if (!known.has(c)) {
        brush.clearRect(0, 0, 1, 1);
        brush.fillStyle = c;
        brush.fillRect(0, 0, 1, 1);
        const [r, g, b, a] = brush.getImageData(0, 0, 1, 1).data;
        known.set(c, [r, g, b, a / 255]);
      }
      return known.get(c);
    };
    for (let n; (n = walk.nextNode());) {
      const e = n.parentElement, c = getComputedStyle(e);
      // What is on its way out is not read any more.
      if (!n.data.trim() || e.closest('.tile, option, .toast:not(.show, [data-held])') || !e.checkVisibility({ visibilityProperty: true, opacityProperty: true })) continue;
      let shown = 1;
      for (let x = e; x; x = x.parentElement) shown *= Number(getComputedStyle(x).opacity);
      range.selectNodeContents(n);
      const large = parseFloat(c.fontSize) >= 24 || (parseFloat(c.fontSize) >= 18.6 && Number(c.fontWeight) >= 700);
      for (const r of range.getClientRects()) {
        const at = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2);
        // Under something else, or cut off.
        if (at && !e.contains(at) && !at.contains(e)) continue;
        // Of a row half scrolled away, or a name too long for its place, only what is there.
        let { top, bottom: foot, left, right } = r;
        for (let x = e; x; x = x.parentElement) {
          const s = getComputedStyle(x), c = x.getBoundingClientRect();
          if (s.overflowY !== 'visible') { top = Math.max(top, c.top); foot = Math.min(foot, c.bottom); }
          if (s.overflowX !== 'visible') { left = Math.max(left, c.left); right = Math.min(right, c.right); }
        }
        if (foot - top < 2 || right - left < 2) continue;
        out.push({ x: left, y: top, w: right - left, h: foot - top, colour: paint(c.color), shown, need: large || e.closest(':disabled, [aria-disabled], [inert], .later, .dim, .stale') ? 3 : 4.5, text: n.data.trim().slice(0, 16) });
      }
    }
    // Only what is behind the words. A sheet made by script is allowed where a <style> is not.
    const hide = new CSSStyleSheet();
    hide.replaceSync('* { color: transparent !important; }');
    document.adoptedStyleSheets = [hide];
    return out;
  });
  assert.ok(words.length > 3, 'words to read');
  const bad = await seen(p, (words) => words.flatMap((w) => {
    const { pixels, width, height, bright } = window.seen;
    const x = Math.max(0, Math.floor(w.x)), y = Math.max(0, Math.floor(w.y)), right = Math.min(width, Math.ceil(w.x + w.w)), foot = Math.min(height, Math.ceil(w.y + w.h)), all = [], [r, g, b, a] = w.colour, over = a * w.shown;
    for (let j = y; j < foot; j += 2) for (let i = x; i < right; i += 2) {
      const at = (j * width + i) * 4, back = [pixels[at], pixels[at + 1], pixels[at + 2]], one = bright(...back), two = bright(...[r, g, b].map((v, k) => v * over + back[k] * (1 - over)));
      all.push((Math.max(one, two) + 0.05) / (Math.min(one, two) + 0.05));
    }
    // Not for a pixel or two of a star or a line.
    const least = all.sort((m, n) => m - n)[Math.floor(all.length * 0.04)];
    return least < w.need ? [`${w.text} ${least.toFixed(2)} < ${w.need}`] : [];
  }), words);
  await p.evaluate(() => { document.adoptedStyleSheets = []; });
  assert.deepEqual([...new Set(bad)], [], `hard to read ${where}`);
}

export async function until(f, what, ms = 8000) {
  for (const end = Date.now() + ms; ;) {
    const v = await f();
    if (v) return v;
    if (Date.now() > end) throw new Error(`timeout: ${what}`);
    await new Promise((r) => setTimeout(r, 25));
  }
}

const zoneAt = (off) => ({ off: off * 3600, name: off ? `Etc/GMT${off > 0 ? '-' : '+'}${Math.abs(off)}` : 'Etc/UTC' });

/** A fixed-offset zone where it is early afternoon now: a run around midnight sees the same days. */
export const noonZone = () => zoneAt(13 - new Date().getUTCHours());

/** Seconds a zone is ahead of UTC now, to the hour below. */
const offsetOf = (name) => { const at = new Date(), there = new Date(at.toLocaleString('en-US', { timeZone: name })), utc = new Date(at.toLocaleString('en-US', { timeZone: 'UTC' })); return Math.floor((there - utc) / 3600000) * 3600; };

/** Where somebody looks at that host: by night, already or still on another date, or on the late morning of the same. */
const viewerZone = ({ off }, night) => { const h = off / 3600; return zoneAt(night ? (h > 1 ? h - 14 : h + 12) : h - 2).name; };

const freePort = () => new Promise((ok, no) => {
  const s = createServer();
  s.once('error', no);
  s.listen(0, '127.0.0.1', () => { const { port } = s.address(); s.close(() => ok(port)); });
});

/**
 * A profile in a new temporary directory and its background. `consentDays`:
 * Editor and Chat were agreed to that long ago. `settings`: a profile with
 * these settings instead, whose last run ended cleanly unless `unclean`.
 * `categories`: with those of its own. `history`: records that are in the
 * database before it starts. `files`: more files of the profile, by name, as
 * they are. `zoneName`: the host's zone, one with daylight
 * saving say, instead of noonZone(). `system`: the display language of the
 * Windows stood in for, Chinese when not said.
 */
export async function background(bin, dist, { files = null, consentDays = 0, settings = null, categories = null, unclean = false, lastExit = null, settled = '', history = null, zoneName = null, system = '' } = {}) {
  const data = mkdtempSync(join(tmpdir(), 'ohmytai-e2e-')), zone = zoneName ? { name: zoneName, off: offsetOf(zoneName) } : noonZone(), addr = `127.0.0.1:${await freePort()}`, origin = `http://${addr}`;
  if (settings) {
    const at = '2026-01-01T01:00:00Z', file = (path, value) => writeFileSync(join(data, path), JSON.stringify(value), { mode: 0o600 });
    file('settings.json', { version: 2, rev: 1, mode: 'automatic', consent: { granted: true, at, textVersion: 3 }, paused: false, autostart: false, sites: { enabled: false }, apps: [], domains: [], ...settings });
    if (categories) file('categories.json', { version: 1, apps: {}, ...categories });
    mkdirSync(join(data, 'state'));
    if (lastExit) file('state/last-exit.json', { at, committed: 1, ...lastExit });
    else if (!unclean) file('state/last-exit.json', { code: 0, reason: 'ok', at, committed: 1 });
  }
  for (const [name, content] of Object.entries(files ?? {})) writeFileSync(join(data, name), content, { mode: 0o600 });
  if (history) writeFileSync(join(data, 'seed-history.json'), JSON.stringify(history), { mode: 0o600 });
  const proc = spawn(bin, ['-dist', dist, '-data', data, '-addr', addr, '-zone', zone.name, ...(consentDays ? ['-seed-consent-days', String(consentDays)] : []), ...(settled ? ['-settled', settled] : []), ...(history ? ['-history', join(data, 'seed-history.json')] : []), ...(system ? ['-system-language', system] : [])], { stdio: ['ignore', 'pipe', 'pipe'] });
  let log = '';
  for (const s of [proc.stdout, proc.stderr]) s.on('data', (b) => { log += b; });
  const gone = new Promise((ok) => proc.on('exit', ok));
  const api = async (path, body) => (await fetch(`${origin}/bridge/${path}`, body === undefined ? {} : { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })).json();
  const status = () => api('status');
  await until(async () => { try { return (await status()).phase !== 'starting'; } catch { return proc.exitCode !== null; } }, 'the background is up', 10000);
  return {
    origin, data, zone, api, status,
    /** Seconds of a fixture app that ended so long ago. */
    feed: (app, seconds, endAgo = 0) => api('feed', { app, seconds, endAgo }),
    phase: (want) => until(async () => (await status()).phase === want, want),
    disk: () => JSON.parse(readFileSync(join(data, 'settings.json'), 'utf8')),
    /** Another window changes the settings meanwhile. */
    async change(patch) {
      const { epoch, generation } = await api('conn');
      const { error } = await api('call', { method: 'settings.update', ref: { epoch, generation }, params: { rev: this.disk().rev, patch } });
      assert.equal(error, null);
    },
    log: () => log.replaceAll(data, '<tmp>'),
    /** Leaves the way the tray does; the exit code. */
    async exit() {
      if (proc.exitCode === null) await api('exit', {}).catch(() => {});
      const code = await Promise.race([gone, new Promise((r) => setTimeout(() => r('still running'), 15000).unref())]);
      if (proc.exitCode === null) proc.kill();
      return code;
    },
    discard() { rmSync(data, { recursive: true, force: true }); },
  };
}

/**
 * Runs in the page before its own scripts, as `window.gate`: the test can
 * hold back, change or delay what the window process answers.
 */
function gate(hold) {
  const request = window.fetch.bind(window), Stream = window.EventSource, late = [];
  const applying = (s) => s?.phase === 'reconfiguring' || s?.phase === 'opening';
  let emit = null, changed = false;
  /** The newest status the page has, and the one it keeps while new settings seem to be applied. */
  let seen = null, last = null;
  const show = (s) => {
    if (changed && applying(s)) last = s;
    // Both phases can pass between two statuses. The first one after the change then stands in for them, still on the old store.
    else if (changed && !last && s.statusRev > seen.statusRev) last = { ...s, phase: 'reconfiguring', storeGen: seen.storeGen, statusRev: s.statusRev - 0.5 };
    const now = last ?? s;
    if (!seen || now.statusRev > seen.statusRev) seen = now;
    return now;
  };
  const later = window.setTimeout.bind(window);
  // 6000 ms: how long such an offer is shown (src/ui/toast.ts).
  window.setTimeout = (run, ms, ...rest) => (window.gate.keep && ms === 6000 ? 0 : later(run, ms, ...rest));
  const g = window.gate = {
    /** The next answer to each of these waits, in this order; `held` names the one that does until `free()`. */
    hold, held: '', free() {},
    /** Changes the next answer to a method: { 'settings.get': (answer) => {} }. */
    spoil: {},
    /** Delivers a synthetic server event through the page's EventSource listener. */
    push(msg) { emit?.({ data: JSON.stringify(msg) }); },
    /** From the next change on the background seems to be applying settings, until `done()`. */
    slow: false,
    /** An offer to take something back stays from now on, however long the test takes to get to it. */
    keep: false,
    done() { g.slow = changed = false; last = null; for (const go of late.splice(0)) go(); },
  };
  window.fetch = async (url, init) => {
    if (url !== '/bridge/call') return request(url, init);
    const { method } = JSON.parse(init.body);
    if (g.slow && method === 'settings.update') changed = true;
    const r = await request(url, init);
    if (g.hold[0] === method) {
      g.held = g.hold.shift();
      await new Promise((go) => { g.free = () => { g.held = ''; go(); }; });
    }
    const spoil = g.spoil[method];
    delete g.spoil[method];
    if (!spoil && method !== 'status.get') return r;
    const answer = await r.json();
    if (spoil) spoil(answer);
    else if (answer.result) answer.result = show(answer.result);
    return { json: async () => answer };
  };
  window.EventSource = class extends Stream {
    set onmessage(cb) {
      emit = cb;
      super.onmessage = (m) => {
        const { kind, data } = JSON.parse(m.data), had = last;
        if (kind !== 'evt') { cb(m); return; }
        const s = data.n === 'status.changed' ? show(data.p) : had;
        if (s === data.p || !last) { cb(m); return; }
        if (s !== had) cb({ data: JSON.stringify({ kind, data: { ...data, p: s } }) });
        // All that follows such a status belongs to the new settings.
        late.push(() => cb(m));
      };
    }
  };
}

/**
 * A window on a background. The viewer's own zone differs from the host's:
 * every date and clock must come from the host, only the light is the
 * viewer's. It opens by night; `turn` moves the viewer to where it is day, or
 * back. `sent`: what the page asked the background; `lists`: the app lists it
 * asked for.
 */
export async function open(browser, host, { width = 1280, height = 860, hold = [], locale = 'zh-CN' } = {}) {
  const ctx = await browser.newContext({ viewport: { width, height }, locale }), p = await ctx.newPage(), cdp = await ctx.newCDPSession(p);
  const zone = (night) => cdp.send('Emulation.setTimezoneOverride', { timezoneId: viewerZone(host.zone, night) });
  const turn = async (look) => {
    // At once: how it fades is looked at in e2e.mjs.
    await p.emulateMedia({ reducedMotion: 'reduce' });
    await zone(look === 'dark');
    await p.evaluate(() => { document.dispatchEvent(new Event('visibilitychange')); });
    assert.equal(await p.evaluate(() => document.documentElement.className), look);
    await p.emulateMedia({ reducedMotion: null });
  };
  await zone(true);
  const sent = [], lists = [], foreign = [], errors = [];
  p.setDefaultTimeout(6000);
  p.on('request', (r) => {
    const u = r.url();
    if (!u.startsWith(host.origin) && !u.startsWith('data:')) foreign.push(u);
    if (u.endsWith('/bridge/call')) sent.push(JSON.parse(r.postData() ?? 'null'));
    if (/\/bridge\/(list|pick)$/.test(u)) lists.push(r.postData());
  });
  p.on('pageerror', (e) => errors.push(e.message));
  p.on('console', (m) => { if (m.type() === 'error' && !/net::ERR_/.test(m.text())) errors.push(m.text()); });
  await p.addInitScript(gate, hold);
  await p.goto(`${host.origin}/desktop.html`);
  return { p, sent, lists, foreign, errors, turn };
}

export const flat = (s) => s.replace(/\s/g, '');

/** Hands and eyes for a window. */
export function tools({ p, sent, turn }, host, out) {
  const act = (cmd) => p.locator(`[data-dact="${cmd}"]`);
  const shown = (page) => p.locator(`main.${page}:not([data-wait])`).waitFor();
  /** What these say, without spaces, without the letters that stand for pictures and what a closed menu holds. */
  const read = async (sel) => {
    await p.locator(sel).first().waitFor({ state: 'attached' });
    return p.evaluate((sel) => [...document.querySelectorAll(sel)].map((e) => {
      const c = e.cloneNode(true);
      for (const x of c.querySelectorAll('[aria-hidden=true], option, [popover]')) x.remove();
      return c.textContent.replace(/\s/g, '');
    }), sel);
  };
  return {
    act, shown,
    /** An app on 应用 or the first run, and one a picker found. */
    row: (exe) => p.locator(`#app li[data-exe="${exe}"]`),
    offer: (exe) => p.locator(`dialog li[data-exe="${exe}"]`),
    /** What stands behind the three dots of a row, or of the page of an app. */
    async more(what, where = p.locator('.self')) { await where.locator('.dots').click(); await where.locator('.menu button', { hasText: what }).click(); },
    text: async (sel) => (await read(sel))[0],
    texts: read,
    said: (text) => p.locator('.toast.show', { hasText: text }).waitFor(),
    rec: (state) => p.locator(`#rec[data-state=${state}]`).waitFor(),
    async go(id) { await p.click(`[data-page=${id}]`); await shown(id); },
    size: (width, height) => p.setViewportSize({ width, height }),
    shot: (name) => p.screenshot({ path: join(out, `${name}.png`) }),
    focus: () => p.evaluate(() => document.activeElement?.dataset?.fk ?? document.activeElement?.tagName),
    /** Everything on show can be read, by day and by night. */
    async readable(where) { for (const look of ['light', 'dark']) { await turn(look); await readable(p, `${where}, ${look}`); } },
    /** How far the page is scrolled. */
    scrolled: () => p.evaluate(() => Math.round(document.querySelector('#root').scrollTop)),
    calls: (method) => sent.filter((c) => c.method === method).length,
    /** Once the headline of the page is this. */
    async total(want) {
      const now = () => p.evaluate(() => document.querySelector('#total strong')?.textContent.replace(/\s/g, '') ?? null);
      await until(async () => (await now()) === want, `total ${want}`, 10000).catch(async (e) => { throw new Error(`${e.message}, not ${await now()}`); });
    },
    /** Is the page element of now still the one shown later? */
    async same() { const el = await p.$('#app'); return () => el.evaluate((e) => e.isConnected); },
    banner: (id) => p.locator(`.banner[data-banner=${id}]`),
    /** Breaks the connection; the old one's name. */
    async drop() { const { epoch, generation } = await host.api('conn'); await host.api('drop', {}); return { epoch, generation }; },
    /** An answer held back (`gate`). */
    hold: (...methods) => p.evaluate((x) => { window.gate.hold = x; }, methods),
    held: (method) => until(() => p.evaluate((m) => window.gate.held === m, method), `${method} held back`),
    free: () => p.evaluate(() => window.gate.free()),
    /** Settings seem to take long from the next change on. */
    slow: () => p.evaluate(() => { window.gate.slow = true; }),
    done: () => p.evaluate(() => window.gate.done()),
    /** Offers to take something back do not run out from now on. */
    keepOffers: () => p.evaluate(() => { window.gate.keep = true; }),
  };
}

/**
 * Scenes run side by side, each on its own profile and background; the
 * checks of one scene build on each other. Options for all: --bridge
 * <devbridge binary>, --out <dir>, --dist <dir>, --only <scene name part>.
 */
export function suite(name) {
  const root = join(import.meta.dirname, '..'), only = opt('--only', '');
  const bridge = resolve(opt('--bridge', '')), dist = resolve(opt('--dist', join(root, 'dist'))), out = resolve(opt('--out', join(root, 'out', name)));
  const scenes = [], blank = () => ({ results: [], sent: [], foreign: [], errors: [] });
  mkdirSync(out, { recursive: true });
  const check = async (s, name, fn, w) => {
    const r = { name };
    s.results.push(r);
    try { await fn(); } catch (e) {
      r.why = e instanceof Error ? e.message.split('\n').slice(0, 12).join(' / ') : String(e);
      await w?.p.screenshot({ path: join(out, `failed-${scenes.indexOf(s) + 1}-${s.results.length}.png`) }).catch(() => {});
      await w?.p.evaluate(() => { window.gate.hold = []; window.gate.free(); window.gate.done(); }).catch(() => {});
    }
  };
  return {
    out,
    /** `options.host` for background(), `options.window` for open(). */
    scene(name, options, run) { if (name.includes(only)) scenes.push({ name, options, run, ...blank() }); },
    /** `after`: checks of everything the pages sent, by name. */
    async run(after = {}) {
      const browser = await launch();
      await Promise.all(scenes.map(async (s) => {
        const host = await background(bridge, dist, s.options.host), w = await open(browser, host, s.options.window);
        Object.assign(s, { sent: w.sent, foreign: w.foreign, errors: w.errors });
        await s.run({ ...tools(w, host, out), ...w, host, check: (name, fn) => check(s, name, fn, w) });
        await w.p.context().close();
        await check(s, 'the background ends with exit code 0', async () => assert.equal(await host.exit(), 0));
        if (s.results.some((r) => r.why)) writeFileSync(join(out, `background-${scenes.indexOf(s) + 1}.log`), host.log());
        host.discard();
      }));
      await browser.close();
      const end = { name: 'all scenes', ...blank() }, every = (key) => scenes.flatMap((s) => s[key]);
      for (const [name, fn] of Object.entries(after)) await check(end, name, () => fn(every('sent')));
      await check(end, 'no requests leave the local origin', () => assert.deepEqual(every('foreign'), []));
      await check(end, 'no page errors or console errors', () => assert.deepEqual(every('errors'), []));
      const all = [...scenes, end], rows = all.flatMap((s) => s.results), failed = rows.filter((r) => r.why);
      const report = all.map((s) => `${s.name}\n${s.results.map((r) => `  ${r.why ? 'FAIL' : 'PASS'}  ${r.name}${r.why ? `\n        ${r.why}` : ''}`).join('\n')}`).join('\n');
      writeFileSync(join(out, `${name}-results.txt`), report + '\n');
      console.log(`${report}\n\n${rows.length - failed.length} of ${rows.length} passed\nscreenshots: ${out}`);
      process.exit(failed.length ? 1 : 0);
    },
  };
}
