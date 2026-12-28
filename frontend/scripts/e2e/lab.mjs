// What the browser checks of the pages share: a server for the built page, a
// browser, what a page says, and the runner. Each file beside this one adds
// its checks when it is imported.
import assert from 'node:assert/strict';
import { AsyncLocalStorage } from 'node:async_hooks';
import { mkdirSync, writeFileSync } from 'node:fs';
import { availableParallelism } from 'node:os';
import { join, resolve } from 'node:path';
import { launch, opt, picture } from '../lab.mjs';
import { startServer } from '../server.mjs';

const root = join(import.meta.dirname, '..', '..');
const out = resolve(opt('--out', join(root, 'out', 'e2e')));
export const samples = opt('--samples', null);
const only = opt('--only', '');
const jobs = Number(opt('--jobs', Math.min(8, Math.max(1, Math.floor(availableParallelism() / 2)))));
mkdirSync(out, { recursive: true });

const server = await startServer(0, [
  ['/fixtures/', join(root, 'test', 'fixtures')],
  ['/harness/', join(root, 'test', 'harness')],
  ...(samples ? [['/samples/', samples]] : []),
  ['/', resolve(opt('--dist', join(root, 'dist')))],
]);
export const origin = `http://127.0.0.1:${server.address().port}`;
const browser = await launch(), foreign = [], errors = [], checks = [];
export const notes = [];
export const check = (name, fn) => checks.push({ name, fn, opened: [] });
/** The check that runs, so whatever it opened is closed with it. */
const running = new AsyncLocalStorage();

export async function page(width = 1280, height = 800, extra = {}) {
  const ctx = await browser.newContext({ viewport: { width, height }, timezoneId: 'Asia/Shanghai', locale: 'zh-CN', deviceScaleFactor: 1, ...extra });
  running.getStore().opened.push(ctx);
  const p = await ctx.newPage();
  p.setDefaultTimeout(10000);
  p.on('request', (r) => { const u = r.url(); if (!u.startsWith(origin) && !u.startsWith('data:')) foreign.push(u); });
  p.on('pageerror', (e) => errors.push(`${p.url()}: ${e.message}`));
  // A missing day file (404) is the "no data" signal of the static source.
  p.on('console', (m) => { if (m.type() === 'error' && !/status of 404/.test(m.text())) errors.push(`${p.url()}: ${m.text()}`); });
  return p;
}
export const shot = (p, name, full = true) => picture(p, join(out, name), full);
export const text = (p, sel) => p.locator(sel).first().innerText();
/** Until what is shown has been read, or has failed. */
export const settled = (p) => p.locator('#app h1:not([aria-busy])').waitFor();
export const focusKey = (p) => p.evaluate(() => document.activeElement?.dataset?.fk ?? document.activeElement?.tagName);
/** How far the page is scrolled. */
export const scrolled = (p) => p.evaluate(() => Math.round(document.querySelector('#root').scrollTop));
export const atScroll = (p, want) => p.waitForFunction((y) => Math.abs(document.querySelector('#root').scrollTop - y) < 1.5, want);
/** Minutes in "1 小时 4 分", "16 分钟" or the same without spaces. */
export const mins = (s) => Number(/(\d+)\s*小时/.exec(s)?.[1] ?? 0) * 60 + Number(/(\d+)\s*分/.exec(s)?.[1] ?? 0);
export const sum = (xs) => xs.reduce((a, x) => a + mins(x), 0);

/** What a page says: texts without spaces and without the letters that stand for pictures. A total on its way is waited for. */
export const view = async (p) => (await p.waitForFunction(() => !document.querySelector('h1 [data-counting]')), p.evaluate(() => {
  const t = (e) => {
    if (!e) return null;
    const c = e.cloneNode(true);
    for (const x of c.querySelectorAll('[aria-hidden=true]')) x.remove();
    return c.textContent.replace(/\s/g, '');
  };
  const one = (s) => document.querySelector(s), all = (s) => [...document.querySelectorAll(s)], squares = all('.cells .sq');
  const tip = (e) => (e?.dataset.tip ?? '').split('\n').map((l) => l.split('\t').map((x) => x.replace(/\s/g, '')).join(' ')).join('，');
  // A day's hill tells its stretches when pointed at; an hour of the average day, its averages by kind and by day of the week.
  const stretches = (li) => (li.dataset.tip ?? '').split('\n').slice(1).flatMap((l) => l.split('\t')).map((x) => x.replace('–', '-'));
  const averages = all('.usual .hits i').flatMap((x, hour) => x.dataset.tip.split('\n').slice(1).map((l) => l.split('\t')).map(([day, said]) => [`${day}${hour}点到${hour + 1}点`, said.replace(/\s/g, '')]));
  return {
    page: one('#app')?.className ?? null, hash: location.hash, entries: navigation.entries().length, self: t(one('.self strong')),
    by: t(one('.date .seg [aria-pressed=true]')), name: t(one('.which')), now: one('.which.current') !== null, head: t(one('h1 strong')), delta: t(one('.delta')),
    bars: all('.bars li').map((li) => (li.querySelector('.bar') ? tip(li.querySelector('.bar')) : '-')), heights: all('.bars li').map((li) => li.querySelector('.fill')?.offsetHeight ?? 0),
    ticks: all('.bars .tick').map(t), rules: all('.rule').map(t), here: t(one('.tick.this')), orb: one('.now') !== null,
    cats: all('.tabs button').map(t), cat: one('.tabs [aria-pressed=true]')?.dataset.cat ?? null, hour: t(one('.only')),
    // The apps under the row of the brief ones are read by the checks of that row.
    rows: all('.rank ol > li > .row, .rank .row:not(li *)').map(t), sites: all('.rank .sites .row').map(t), rest: t(one('.rank .rest')), uses: t(one('.uses h2')), line: all('.it').map(t), more: t(one('.line .rest')),
    squares: squares.length, marked: squares.filter((x) => x.matches('.on')).map((x) => x.dataset.open.slice(4)),
    levels: Object.fromEntries(squares.filter((x) => x.dataset.l !== '0').map((x) => [x.dataset.open.slice(9), Number(x.dataset.l)])),
    strips: all('.hills li').map((li) => `${t(li.querySelector('span'))} ${stretches(li).join(' ')}`.trim()),
    usual: Object.fromEntries(averages.filter(([, said]) => said !== '没用过' && said !== '不到1分钟')),
    can: all('.date .ico').map((x) => !x.disabled), focus: document.activeElement?.dataset?.fk ?? document.activeElement?.tagName ?? null,
  };
}));
/** A few of these things: `await says(p, 'head', 'delta')`. */
export const says = async (p, ...keys) => { const v = await view(p); return keys.map((k) => v[k]); };
export const press = async (p, key) => { await p.click(`[data-fk="${key}"]`); await settled(p); };
export const at = (p, name) => p.locator(`main.${name}`).waitFor();
/** Shows the sites of a browser, where they are not shown. */
export const unfold = async (p, browser) => {
  const row = p.locator(`.rank [data-sites="app:${browser}"]`);
  if ((await row.getAttribute('aria-expanded')) === 'false') { await row.click(); await settled(p); }
};
/** Files named by date; `now` in the viewer's zone. */
export const files = (dir, now, extra = '') => `${origin}/?data=/fixtures/${dir}/&now=${now}${extra}`;
export const DEMO = `${origin}/?demo&now=2026-12-17T20:43`;

/** Runs all checks whose name contains --only, a few at a time, and ends the process. */
export async function run() {
  const todo = checks.filter((c) => c.name.includes(only));
  let next = 0;
  await Promise.all(Array.from({ length: jobs }, async () => {
    while (next < todo.length) {
      const c = todo[next++], n = next, from = Date.now();
      await running.run(c, async () => {
        try { await c.fn(); c.result = 'PASS'; }
        catch (e) {
          c.result = 'FAIL';
          c.why = e instanceof Error ? e.message.split('\n').slice(0, 14).join(' / ') : String(e);
          const last = c.opened.at(-1)?.pages()[0];
          await last?.screenshot({ path: join(out, `failed-${n}.png`) }).catch(() => {});
        }
      });
      c.ms = Date.now() - from;
      for (const ctx of c.opened) await ctx.close().catch(() => {});
    }
  }));
  // A broken fixture logs one refused day as a warning, not an error.
  for (const [name, xs] of [['no requests leave the local origin', foreign], ['no page errors or console errors', errors]]) {
    todo.push({ name, result: xs.length ? 'FAIL' : 'PASS', why: xs.slice(0, 5).join(' / ') });
  }
  await browser.close();
  server.close();
  const failed = todo.filter((c) => c.result === 'FAIL');
  const report = [...todo.map((c) => `${c.result}  ${c.name}${c.why ? `\n      ${c.why}` : ''}`), ...notes.map((n) => `INFO  ${n}`)].join('\n');
  writeFileSync(join(out, 'e2e-results.txt'), report + '\n');
  console.log(report);
  console.log(`\n${todo.length - failed.length} of ${todo.length} passed; slowest: ${[...todo].sort((a, b) => (b.ms ?? 0) - (a.ms ?? 0)).slice(0, 3).map((c) => `${((c.ms ?? 0) / 1000).toFixed(1)} s ${c.name.slice(0, 50)}`).join('; ')}\nscreenshots: ${out}`);
  process.exit(failed.length ? 1 : 0);
}
export { assert };
