// The pages in both languages, state by state, against the real background of
// desktop/cmd/devbridge. In English: by day, dusk and night, at 1280, 720, 480
// and 360 px of width, no Chinese but data, and everything fits (i18n-check).
// With --base, the dist of an earlier build: in Chinese every page says what it
// said there, where it said it, 语言 and the comparisons 概览 gave up aside; on
// 设置 every box is where it was too.
//   npm run build && node scripts/english-e2e.mjs --bridge <devbridge binary> --out <dir> [--dist <dir>] [--base <dist>] [--only <text>]
//
// The states are what the files states-*.mjs beside this one export:
//   { name, host: background()'s options, page: 'desktop.html', widths, data: [...],
//     long: 'selectors that may be cut short', reach: async (t) => {},
//     chinese: false where the build compared with has no such page }
// `reach` leads there from a page freshly loaded, by what does not depend on
// the language. `t` is what a scene of lab.mjs has.
import { mkdirSync, readdirSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { boxes, differences, english, moved, said, withoutComparisons, withoutLanguage } from './i18n-check.mjs';
import { background, launch, open, opt, tools } from './lab.mjs';

const root = join(import.meta.dirname, '..'), only = opt('--only', '');
const bridge = resolve(opt('--bridge', '')), dist = resolve(opt('--dist', join(root, 'dist'))), base = opt('--base', ''), out = resolve(opt('--out', join(root, 'out', 'english-e2e')));
mkdirSync(out, { recursive: true });

const states = [];
for (const file of readdirSync(import.meta.dirname).filter((f) => /^states-.*\.mjs$/.test(f)).sort()) states.push(...(await import(`./${file}`)).default);

// Two pages are compared only when they are of the same records: each at its
// time of day (fromHour), not counted from the moment of the run, and none over
// another, where the store would keep only one of the two.
for (const { name, host } of states) {
  let end = -Infinity;
  for (const r of [...(host?.history ?? [])].sort((a, b) => b.ago - a.ago)) {
    if (!r.fromHour) throw new Error(`${name}: a record of ${r.app} is counted from now`);
    if (-r.ago < end) throw new Error(`${name}: a record of ${r.app}, ${r.ago} s back, lies over an earlier one`);
    end = -r.ago + r.seconds;
  }
}

const LOOKS = ['day', 'dusk', 'night'], WIDTHS = [1280, 720, 480, 360], HEIGHT = 720;
const results = [];
const browser = await launch();

/** A window on a background of its own, for one state; `at` leads there anew. */
async function stage(from, state, lang, use) {
  const system = lang === 'en' ? 'en-US' : '';
  const host = await background(bridge, from, { ...state.host, ...(system ? { system } : {}) });
  try {
    const w = await open(browser, host, { width: WIDTHS[0], height: HEIGHT, locale: system || 'zh-CN' });
    await w.p.emulateMedia({ reducedMotion: 'reduce' });
    const t = { ...tools(w, host, out), ...w, host };
    const at = async (look, width) => {
      await w.p.setViewportSize({ width: state.widths ? width : WIDTHS[0], height: HEIGHT });
      // As the window process opens it: the look and the language in the address.
      const page = state.page ?? 'desktop.html';
      await w.p.goto(`${host.origin}/${page}${page.includes('?') ? '&' : '?'}look=${look}.222-100.222-100${lang === 'en' ? '&lang=en' : ''}`);
      await state.reach(t);
    };
    const settle = async () => { await w.p.evaluate(() => document.fonts.ready.then(() => {})); await w.p.waitForTimeout(150); };
    await use({ p: w.p, at, settle, errors: w.errors, context: w.p.context() });
    await w.p.context().close();
  } finally {
    await host.exit().catch(() => {});
    host.discard();
  }
}

const short = (e) => (e instanceof Error ? e.message.split('\n').slice(0, 40).join(' / ').slice(0, 1600) : String(e));

async function inEnglish(state) {
  const bad = [], failed = (where, e) => bad.push(`${where}: ${short(e)}`);
  await stage(dist, state, 'en', async ({ p, at, settle, errors }) => {
    const widths = state.widths ?? WIDTHS;
    for (const look of LOOKS) {
      try {
        await at(look, widths[0]);
        for (const width of widths) {
          await p.setViewportSize({ width, height: HEIGHT });
          await settle();
          const where = `${look} ${width}`;
          if (look !== 'dusk' && (width === widths[0] || (look === 'day' && width === widths.at(-1)))) await p.screenshot({ path: join(out, `${state.name.replaceAll(' ', '-')}-${look}-${width}.png`) });
          // The same words whatever the width and the light: said once.
          await english(p, state.name, { data: state.data, long: state.long }).catch((e) => failed(where, e));
        }
      } catch (e) { failed(look, e); }
    }
    if (errors.length) bad.push(`errors of the page: ${errors.join(' ')}`);
  });
  return bad;
}

async function inChinese(state) {
  const bad = [];
  for (const width of state.widths ?? [1280, 720]) {
    const pages = [];
    for (const from of [resolve(base), dist]) {
      await stage(from, state, 'zh', async ({ p, at, settle }) => {
        await at('day', width);
        if (!state.widths) await p.setViewportSize({ width, height: HEIGHT });
        await settle();
        await withoutLanguage(p);
        if (from !== dist) await withoutComparisons(p);
        const settings = await p.locator('main.settings').count();
        pages.push({ words: await said(p), boxes: settings ? await boxes(p) : [] });
      });
    }
    const [was, is] = pages, d = [...differences(was.words, is.words), ...moved(was.boxes, is.boxes)];
    if (d.length) bad.push(`at ${width}: ${d.slice(0, 8).join(' / ')}`);
  }
  return bad;
}

const queue = states.filter((s) => s.name.includes(only)).flatMap((s) => [['English', s, inEnglish], ...(base && s.chinese !== false ? [['Chinese', s, inChinese]] : [])]);
await Promise.all(Array.from({ length: 4 }, async () => {
  for (let job; (job = queue.shift());) {
    const [lang, state, run] = job;
    const bad = await run(state).catch((e) => [short(e)]);
    results.push(bad.length === 0);
    console.log(`${bad.length ? 'FAIL' : 'PASS'}  ${lang}: ${state.name}`);
    for (const b of [...new Set(bad)]) console.log(`        ${b}`);
  }
}));
await browser.close();
const passed = results.filter(Boolean).length;
console.log(`\n${passed} of ${results.length} passed\nscreenshots: ${out}`);
process.exit(passed === results.length && results.length ? 0 : 1);
