// The part of websites-e2e.mjs about the dialog that leads through installing
// the extension: 设置's page against the real background, while the browser it
// is about is not yet connected, and until it is.
import { mkdirSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { chromium } from 'playwright-core';

/** Folders as Windows may answer them: any user name, a data directory elsewhere. */
const FOLDERS = [
  'C:\\Users\\张 伟\\AppData\\Local\\OhMyTai\\browser\\extension',
  'D:\\重定向的 资料\\Ann O\'Brien & 王 (工作) 100%\\AppData\\Local\\OhMyTai\\browser\\extension',
  '\\\\server\\home$\\li.lei\\AppData\\Local\\OhMyTai\\browser\\extension',
];
const STEPS = {
  chrome: ['打开扩展页', '打开“开发者模式”', '点“加载未打包的扩展程序”', '粘贴文件夹的位置'],
  edge: ['打开扩展页', '打开“开发人员模式”', '点“加载解压缩的扩展”', '粘贴文件夹的位置'],
};

/**
 * `connect` puts the extension into the real Chromium that stands for Chrome;
 * `registration` is where that one looks for our helper.
 */
export async function guideChecks({ executablePath, base, out, check, until, call, connect, registration }) {
  const shots = join(out, 'guide');
  mkdirSync(shots, { recursive: true });
  const browser = await chromium.launch({ executablePath });
  const errors = [];
  /** 设置 in a window of its own. `folder`: answered in place of the real one. */
  async function settings({ folder, width = 1100, height = 720 } = {}) {
    const context = await browser.newContext({ viewport: { width, height }, locale: 'zh-CN', permissions: ['clipboard-read', 'clipboard-write'] });
    const page = await context.newPage();
    page.setDefaultTimeout(8000);
    page.on('pageerror', (e) => errors.push(e.message));
    await page.clock.install();
    if (folder) await page.route('**/bridge/call', async (route) => {
      if (route.request().postDataJSON().method !== 'websites.get') return route.continue();
      const response = await route.fetch(), body = await response.json();
      if (body.result) body.result.folder = folder;
      return route.fulfill({ response, json: body });
    });
    await page.goto(`${base}/desktop.html`);
    await page.click('[data-page=settings]');
    await page.locator('li.web [data-fk="web:open"]').waitFor();
    return page;
  }

  const dialog = (p) => p.locator('dialog.guide');
  const title = (p) => dialog(p).locator('h3').innerText();
  const said = (p) => dialog(p).locator('.guide-step').innerText();
  const button = (p, act) => dialog(p).locator(`[data-guide="${act}"]`);
  const focused = (p) => p.evaluate(() => document.activeElement?.dataset.guide ?? document.activeElement?.dataset.fk ?? document.activeElement?.tagName);
  const clipboard = (p) => p.evaluate(() => navigator.clipboard.readText());
  /** 网站's own dialog, where the guide is started from and which it hands back to. */
  const sites = (p) => p.locator('dialog.web-dialog');
  const show = async (p) => { if (!(await sites(p).count())) await p.click('li.web [data-fk="web:open"]'); await sites(p).waitFor(); };
  const open = async (p, id) => { await show(p); await p.click(`dialog.web-dialog [data-fk="web:guide:${id}"]`); await dialog(p).waitFor(); };
  /** How many dialogs, and with them backdrops, are up. */
  const up = (p) => p.locator('dialog[open]').count();
  const copied = (p, want) => until(`${want} copied`, async () => (await clipboard(p)) === want && (await said(p)).includes('已经复制好了'), 4000).then(() => true, () => false);
  const fits = (p) => dialog(p).evaluate((d) => {
    const r = d.getBoundingClientRect(), wide = [...d.querySelectorAll('*')].filter((e) => !e.closest('.sk-field') && e.getBoundingClientRect().right > r.right + 0.5);
    // One thing under another, and nothing of the sketch cut off above or below.
    const boxes = (sel) => [...d.querySelectorAll(sel)].map((e) => e.getBoundingClientRect());
    const stacked = boxes('.guide-step > *, .sk, .acts').every((b, i, all) => !i || b.top >= all[i - 1].bottom - 0.5);
    const sketch = boxes('.sk')[0], whole = boxes('.sk b, .sk em, .sk-hit, .sk-switch, .sk-load').every((b) => !sketch || (b.top >= sketch.top && b.bottom <= sketch.bottom && b.left >= sketch.left && b.right <= sketch.right));
    return r.left >= 0 && r.right <= innerWidth && r.top >= 0 && r.bottom <= innerHeight && d.scrollWidth <= d.clientWidth && d.scrollHeight <= d.clientHeight && !wide.length && stacked && whole;
  });
  /** Each step of one browser, looked at and pictured. */
  async function through(p, id, folder, name) {
    await open(p, id);
    const seen = [], fitting = [];
    for (let step = 0; step < 4; step++) {
      if (step) await button(p, 'next').click();
      if (step === 0 || step === 3) await copied(p, step ? folder : `${id}://extensions`);
      seen.push(await title(p));
      fitting.push(await fits(p));
      await p.screenshot({ path: join(shots, `${id}-${step + 1}-${name}.png`) });
    }
    check(`${id}, ${name}: four steps with the browser's own names, each within the window`, seen.join() === STEPS[id].join() && fitting.every(Boolean), `${seen.join(' / ')} ${fitting}`);
    return p;
  }

  try {
    // ---------- the steps, with the real folder ----------
    const folder = (await call('websites.get')).folder;
    const page = await settings();
    await page.click('[data-look="day"]');
    const rows = () => sites(page).locator('.browsers > li').allInnerTexts().then((all) => all.map((t) => t.replace(/\s+/g, ' ')).join('; '));
    await show(page);
    check('each browser that is not connected has one button, and nothing more is told there', (await rows()) === 'Chrome 没连上 装扩展; Edge 没连上 装扩展' && (await sites(page).locator(':is(ol, code)').count()) === 0, await rows());
    await open(page, 'chrome');
    check('the guide takes the place of the dialog: one backdrop', (await up(page)) === 1 && (await sites(page).count()) === 0, `${await up(page)}`);
    check('it opens at step 1 with the address copied and the focus on 下一步', (await title(page)) === '打开扩展页' && await copied(page, 'chrome://extensions') && (await focused(page)) === 'next'
      && (await said(page)).includes('1 / 4') && await page.getByRole('dialog', { name: '在 Chrome 里装扩展' }).count() === 1);
    for (let i = 0; i < 3; i++) await page.keyboard.press('Enter');
    const real = await copied(page, folder), shown = await dialog(page).locator('.sk-field bdi').textContent();
    check('by keyboard to step 4, where the folder the background answers is copied and shown', (await title(page)) === '粘贴文件夹的位置' && real && shown === folder && folder.includes(' ') && folder.includes('数据'), folder);
    check('there is nothing further to press, and the focus stays in the dialog', !(await button(page, 'next').isVisible()) && (await focused(page)) === 'copy');
    await page.evaluate(() => navigator.clipboard.writeText('something else'));
    await page.keyboard.press('Enter');
    check('copying again copies the folder again and says so', await copied(page, folder) && (await button(page, 'copy').innerText()) === '复制好了');
    const hint = () => dialog(page).locator('.guide-late').innerText();
    const early = await hint();
    await page.clock.fastForward(25_000);
    await until('the hint', async () => (await hint()).includes('还没连上'), 3000);
    check('after a while without a connection it says what to look at', early === '' && (await hint()).includes('开关'), await hint());
    await page.screenshot({ path: join(shots, 'chrome-4-not-yet.png') });
    await button(page, 'back').click();
    check('上一步 goes back and takes the hint away', (await title(page)) === STEPS.chrome[2] && (await hint()) === '');
    await button(page, 'next').click();

    // ---------- another program's ----------
    writeFileSync(registration, '{"name":"ohmytai.sites","path":"/usr/bin/other"}');
    await call('websites.update', { enabled: true }); // tries the registration again
    await until('taken', async () => (await said(page)).includes('被别的程序占用了'), 5000);
    check('taken by another program while open: it says so', (await focused(page)) === 'next' && (await button(page, 'next').innerText()) === '关闭' && !(await dialog(page).locator('.sk').count()));
    await page.screenshot({ path: join(shots, 'chrome-taken.png') });
    rmSync(registration);
    await call('websites.update', { enabled: true });
    await until('free again', async () => (await dialog(page).locator('h3').innerText()) === STEPS.chrome[3], 5000);
    check('and goes back to the step once it is free', true);

    // ---------- other folders, both browsers, other hours ----------
    for (const [look, hour] of [['day', 'day'], ['night', 'night']]) {
      const p = await settings({ folder: FOLDERS[0] });
      await p.click(`[data-look="${look}"]`);
      for (const id of ['chrome', 'edge']) {
        await through(p, id, FOLDERS[0], hour);
        await button(p, 'quit').click();
      }
      await p.context().close();
    }
    for (const [i, odd] of FOLDERS.entries()) {
      const p = await settings({ folder: odd });
      await open(p, 'edge');
      for (let n = 0; n < 3; n++) await button(p, 'next').click();
      check(`folder ${i + 1} is copied and shown to the letter`, await copied(p, odd) && (await dialog(p).locator('.sk-field bdi').textContent()) === odd, odd);
      await p.context().close();
    }
    for (const [name, width, height, look] of [['narrow', 320, 720, 'day'], ['narrow-night', 390, 720, 'night'], ['dusk', 1100, 720, 'dusk']]) {
      const p = await settings({ folder: FOLDERS[0], width, height });
      await p.click(`[data-look="${look}"]`);
      for (const id of ['chrome', 'edge']) {
        await through(p, id, FOLDERS[0], name);
        await button(p, 'quit').click();
      }
      await p.context().close();
    }

    // ---------- closing, and copying that fails ----------
    const other = await settings({ folder: FOLDERS[1] });
    await other.click('[data-look="day"]');
    await open(other, 'edge');
    await other.keyboard.press('Escape');
    await dialog(other).waitFor({ state: 'detached' });
    await sites(other).waitFor();
    check('Escape closes it, the dialog is back and the focus is on 装扩展', (await focused(other)) === 'web:guide:edge' && (await up(other)) === 1, `${await focused(other)}, ${await up(other)}`);
    await other.keyboard.press('Escape');
    await sites(other).waitFor({ state: 'detached' });
    check('and Escape again closes that one, with the focus on the row', (await focused(other)) === 'web:open', await focused(other));
    await other.evaluate(() => { navigator.clipboard.writeText = () => Promise.reject(new Error('refused')); });
    await open(other, 'edge');
    await until('said', async () => (await said(other)).includes('没复制上'), 3000);
    const selected = async () => { await dialog(other).locator('code').click(); return other.evaluate(() => String(getSelection())); };
    check('an address that cannot be copied is said so and can be selected', (await selected()) === 'edge://extensions');
    await other.screenshot({ path: join(shots, 'edge-1-not-copied.png') });
    for (let n = 0; n < 3; n++) await button(other, 'next').click();
    await until('said', async () => (await said(other)).includes('没复制上'), 3000);
    check('and so is the folder', (await selected()) === FOLDERS[1]);
    await other.screenshot({ path: join(shots, 'edge-4-not-copied.png') });
    await other.click('dialog.guide [data-guide="quit"]');
    await other.context().close();

    // ---------- connected ----------
    const late = await settings();
    await late.click('[data-look="night"]');
    await open(late, 'chrome'); // still at step 1 when the connection comes
    await connect();
    for (const [p, when] of [[page, 'day'], [late, 'night']]) {
      await until('connected in the dialog', async () => (await said(p)).includes('Chrome 已连接'), 15000);
      await p.screenshot({ path: join(shots, `chrome-connected-${when}.png`) });
    }
    check('connected at step 4 and at step 1 alike: it says so and offers 完成', (await button(page, 'next').innerText()) === '完成' && (await focused(page)) === 'next' && (await button(late, 'next').innerText()) === '完成'
      && !(await button(late, 'back').isVisible()) && !(await dialog(late).locator('.sk').count()));
    await button(page, 'next').click();
    await dialog(page).waitFor({ state: 'detached' });
    await sites(page).waitFor();
    check('完成 closes it, the dialog says 已连接 and offers it no more', (await rows()) === 'Chrome 已连接; Edge 没连上 装扩展' && (await focused(page)) === 'web:close' && (await up(page)) === 1, `${await rows()}; ${await focused(page)}`);
    const brief = (await page.locator('li.web .web-state .br').allInnerTexts()).map((t) => t.replace(/\s+/g, ' ')).join('; ');
    check('and the row behind it says so too', brief === 'Chrome 已连接; Edge 没连上', brief);
    await button(late, 'next').click();
    // Leaving the page takes the dialog with it.
    await open(late, 'edge');
    await late.evaluate(() => history.back());
    await dialog(late).waitFor({ state: 'detached' });
    check('leaving 设置 closes it, and the pages have no errors', (await up(late)) === 0 && errors.length === 0, errors.join(' '));
    // ---------- closed by something else than the person ----------
    // Last: what closes one page's dialog here closes every page's.
    const cut = await settings();
    const back = (want) => until(`the focus on ${want}`, async () => (await focused(cut)) === want, 15000).then(() => true, () => false);
    await open(cut, 'edge');
    await cut.evaluate(() => fetch('/bridge/drop', { method: 'POST' }));
    await dialog(cut).waitFor({ state: 'detached' });
    check('a lost connection closes it, and the focus is on the row again once it is back', (await back('web:open')) && (await up(cut)) === 0, await focused(cut));
    await open(cut, 'edge');
    await call('websites.update', { enabled: false });
    await dialog(cut).waitFor({ state: 'detached' });
    check('the switch turned off elsewhere closes it, and the focus is on the switch', (await back('web:switch')) && (await up(cut)) === 0, await focused(cut));
    await call('websites.update', { enabled: true });
    await show(cut);
    await call('websites.update', { enabled: false });
    await sites(cut).waitFor({ state: 'detached' });
    check('and likewise the dialog of 网站 itself', await back('web:switch'), await focused(cut));
    await call('websites.update', { enabled: true });
    check('and the pages have still no errors', errors.length === 0, errors.join(' '));
    await cut.context().close();
  } finally {
    await browser.close();
  }
}
