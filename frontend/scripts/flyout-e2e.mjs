// The tray panel, flyout.html, beside the main window on the same background:
// the same figures at the same moment, its states, the keys, the pause and the
// three lights. The real background of desktop/cmd/devbridge answers, which
// also stands in for the panel's window.
//   npm run build && node scripts/flyout-e2e.mjs --bridge <devbridge binary> --out <dir> [--dist <dir>] [--only <scene>]
import assert from 'node:assert/strict';
import { join } from 'node:path';
import { PLAIN, styleText } from '../src/ui/light.ts';
import { readable, suite, until } from './lab.mjs';

const { scene, run, out } = suite('flyout-e2e');
const HOUR = 3600;
const flat = (s) => s.replace(/\s/g, '');

/** flyout.html beside a window already open; what goes wrong in it counts for the scene. */
async function panel({ p, host, errors, foreign }, look = 'day', { reducedMotion = 'no-preference', route } = {}) {
  const f = await p.context().newPage();
  f.setDefaultTimeout(6000);
  f.on('pageerror', (e) => errors.push(e.message));
  f.on('console', (m) => { if (m.type() === 'error' && !/net::ERR_/.test(m.text())) errors.push(m.text()); });
  f.on('request', (r) => { const u = r.url(); if (!u.startsWith(host.origin) && !u.startsWith('data:')) foreign.push(u); });
  await f.emulateMedia({ reducedMotion });
  await route?.(f);
  await f.setViewportSize({ width: 300, height: 420 });
  // What is sent to the panel before it listens would be lost.
  const listens = f.waitForResponse('**/bridge/events');
  await f.goto(`${host.origin}/flyout.html?look=${styleText({ ...PLAIN, mode: look })}`);
  await f.locator('.fly .foot button').first().waitFor();
  await listens;
  return f;
}
/** As the window process does: the window becomes as high as the page said. */
async function fit(f, host) {
  const { heights } = await host.api('panel');
  await f.setViewportSize({ width: 300, height: heights.at(-1) });
}
const settled = (f) => f.evaluate(() => Promise.all(document.getAnimations().map((a) => a.finished.catch(() => {}))));
const shot = async (f, host, name) => { await fit(f, host); await f.mouse.move(0, 0); await settled(f); await f.screenshot({ path: join(out, `${name}.png`) }); };
const view = (host, open, keyboard = false) => host.api('panel-view', { open, keyboard });

/** What the panel says, without spaces. */
const says = (f) => f.evaluate(() => {
  const t = (s) => { const e = document.querySelector(s); return e && !e.closest('[hidden]') ? e.textContent.replace(/\s/g, '') : null; };
  return {
    state: t('.fly .st b'), date: t('.fly .st > span'), word: t('.fly .word'), total: t('.fly .sum'),
    apps: document.querySelector('.fly .apps').hidden ? [] : [...document.querySelectorAll('.fly .apps li')].map((li) => [li.dataset.name, li.querySelector('em').textContent.replace(/\s/g, '')]),
    buttons: [...document.querySelectorAll('.fly .foot button')].map((b) => b.textContent),
  };
});
/** The same of the main window: its headline and the first four of its ranking. */
const main = (p) => p.evaluate(() => ({
  total: document.querySelector('#total strong')?.textContent.replace(/\s/g, '') ?? null,
  apps: [...document.querySelectorAll('.rank .row')].slice(0, 4).map((r) => [r.querySelector('.name').textContent, r.querySelector('.len').textContent.replace(/\s/g, '')]),
}));
/** Both say the same; what that is. */
async function same(f, p, what, changed) {
  let a, b;
  await until(async () => {
    [a, b] = [await says(f), await main(p)];
    return a.total === b.total && JSON.stringify(a.apps) === JSON.stringify(b.apps) && (!changed || changed(a));
  }, what, 10000).catch((e) => { throw new Error(`${e.message}: panel ${JSON.stringify(a)}, window ${JSON.stringify(b)}`); });
  return a;
}
const change = async (host, method, params) => {
  const { epoch, generation } = await host.api('conn');
  const r = await host.api('call', { method, ref: { epoch, generation }, params });
  assert.equal(r.error, null, `${method}: ${JSON.stringify(r.error)}`);
  return r.result;
};

/** Stretches of earlier today; the zone is at 13:00 now. */
const HISTORY = [['Code Studio', 'work', 7, 100], ['chrome', 'study', 5.2, 40], ['Google Chrome', 'study', 4.4, 25], ['Player', 'entertainment', 3.8, 20], ['Notes', 'work', 3.2, 9], ['画图', 'other', 2.9, 4]]
  .map(([app, category, ago, minutes]) => ({ app, category, ago: Math.round(ago * HOUR), seconds: minutes * 60 }));

scene('figures', { host: { consentDays: 2, history: HISTORY } }, async (w) => {
  const { p, host, check } = w;
  await host.feed('Editor', 50 * 60, 1800);
  await host.feed('Chat', 12 * 60, 300);
  await p.locator('#total strong').waitFor();
  const f = await panel(w);
  await view(host, true);

  await check('state, date, total and the four most used, as the window has them', async () => {
    const a = await same(f, p, 'at first', (x) => x.apps.length === 4);
    assert.equal(a.state, '正在记录');
    const today = new Intl.DateTimeFormat('en-CA', { timeZone: host.zone.name }).format(new Date()).split('-').map(Number);
    assert.equal(a.date, `${today[1]}月${today[2]}日`);
    assert.equal(a.word, null);
    assert.deepEqual(a.apps.map(([name]) => name), ['Code Studio', 'Editor', 'chrome', 'Google Chrome']);
    assert.deepEqual(a.buttons, ['暂停', '打开 OhMyTai']);
    // A picture comes after its row, and goes onto it.
    await f.locator('.fly .apps li[data-name="Editor"] .tile.real img').waitFor();
  });
  await check('the curve is the day so far, with its mark at the present', async () => {
    const c = await f.evaluate(() => {
      const plot = document.querySelector('.fly .plot'), box = plot.querySelector('svg').getBoundingClientRect(), here = plot.querySelector('.here').getBoundingClientRect();
      return { till: Number(plot.querySelector('clipPath rect').getAttribute('width')), x: (here.x + here.width / 2 - box.x) / box.width, lines: plot.querySelectorAll('path.line').length, clipped: [...plot.querySelectorAll('path')].every((e) => e.getAttribute('clip-path') === 'url(#till)') };
    });
    assert.ok(c.till > 12.9 && c.till < 14.1, `till ${c.till}`);
    assert.ok(Math.abs(c.x - c.till / 24) < 0.01, `mark at ${c.x}`);
    assert.ok(c.lines > 0 && c.clipped);
  });
  await check('the window is told how high the page is', async () => {
    const { heights } = await host.api('panel');
    assert.ok(heights.length > 0);
    assert.equal(heights.at(-1), await f.evaluate(() => Math.ceil(document.querySelector('.fly').getBoundingClientRect().height)));
    await fit(f, host);
    // It may still be rising into place.
    await settled(f);
    assert.deepEqual(await f.evaluate(() => [document.documentElement.scrollHeight - innerHeight, document.documentElement.scrollWidth - innerWidth]), [0, 0]);
  });
  await check('more use changes the times in place', async () => {
    const rows = await f.evaluateHandle(() => [...document.querySelectorAll('.fly .apps li')]);
    const before = (await says(f)).total;
    // The book of pictures speaks up once more after a moment; that draws nothing anew either.
    await f.waitForTimeout(1500);
    await host.feed('Editor', 6 * 60, 60);
    await same(f, p, 'after more use', (x) => x.total !== before);
    assert.equal(await rows.evaluate((l) => l.every((li) => li.isConnected)), true, 'the rows are the same ones');
  });
  await check('merged names and names of one’s own hold in the panel as in the window', async () => {
    const s = await change(host, 'status.get', {});
    const names = await change(host, 'names.read', { count: false });
    const studio = await f.locator('.fly .apps li[data-name="Code Studio"]').elementHandle(), editors = await f.locator('.fly .apps li[data-name="Editor"]').elementHandle();
    await change(host, 'names.update', { rev: host.disk().rev, namesRev: names.namesRev, patch: { merge: { head: 'Google Chrome', names: ['chrome'] } } });
    await same(f, p, 'merged', (x) => x.apps.some(([n, d]) => n === 'Google Chrome' && d === '1小时5分') && !x.apps.some(([n]) => n === 'chrome'));
    // The merge changed the order: the rows that stay were moved.
    assert.deepEqual([await studio.evaluate((li) => li.isConnected), await editors.evaluate((li) => [li.isConnected, [...li.parentElement.children].indexOf(li)])], [true, [true, 2]]);
    const editor = host.disk().apps.find((a) => a.name === 'Editor');
    await change(host, 'settings.update', { rev: host.disk().rev, patch: { change: { action: 'edit', id: editor.id ?? '', exe: editor.exe, name: '写字', category: editor.category } } });
    await same(f, p, 'renamed', (x) => x.apps.some(([n]) => n === '写字'));
    assert.ok(s);
  });
  await check('an app left out is shown as the window shows it', async () => {
    const chat = host.disk().apps.find((a) => a.name === 'Chat');
    await change(host, 'settings.update', { rev: host.disk().rev, patch: { change: { action: 'exclude', id: chat.id ?? '', exe: chat.exe } } });
    await host.feed('Chat', 120, 0);
    await same(f, p, 'left out');
  });
  await check('every word reads by day, at dusk and by night', async () => {
    for (const look of ['day', 'dusk', 'night']) {
      const g = await panel(w, look, { reducedMotion: 'reduce' });
      await view(host, true);
      await g.locator('.fly .apps li').nth(3).waitFor();
      await fit(g, host);
      await readable(g, `the panel by ${look}`);
      assert.equal(await g.evaluate(() => document.documentElement.classList.contains('dark')), look === 'night');
      await shot(g, host, `panel-${look}`);
      await g.close();
    }
  });
  await check('opening moves briefly, and not at all where animations are off', async () => {
    await view(host, false);
    await view(host, true);
    await until(() => f.evaluate(() => document.querySelector('.fly.opening') !== null), 'opening');
    assert.deepEqual(await f.evaluate(() => { const c = getComputedStyle(document.querySelector('.fly')); return [c.animationName, c.animationDuration]; }), ['rise', '0.14s']);
    await f.emulateMedia({ reducedMotion: 'reduce' });
    assert.equal(await f.evaluate(() => getComputedStyle(document.querySelector('.fly')).animationName), 'none');
  });
});

scene('keys and pause', { host: { consentDays: 2, history: HISTORY } }, async (w) => {
  const { p, host, check, turn } = w;
  await p.locator('#rec[data-state=recording]').waitFor();
  const f = await panel(w);
  const focus = () => f.evaluate(() => document.activeElement?.textContent ?? null);
  const open = () => f.evaluate(() => document.querySelector('#pause-for').matches(':popover-open'));
  const state = (want) => until(async () => (await says(f)).state === want, want);
  const both = async (want) => {
    await state(want);
    await until(async () => (await p.locator('#rec [role=status]').innerText()).trim() === want, `the window says ${want}`);
  };
  /** 暂停, then a choice, by keys. */
  const pauseBy = async (downs) => {
    await f.locator('[data-act=pause]').focus();
    await f.keyboard.press('Enter');
    await until(open, 'the choices');
    for (let i = 0; i < downs; i++) await f.keyboard.press('ArrowDown');
    await f.keyboard.press('Enter');
  };
  const resume = async () => { await f.locator('[data-act=resume]').click(); await both('正在记录'); };

  await f.locator('[data-act=pause]').waitFor();
  await check('opened by keys it has the focus, and Tab, Enter and Esc do what they say', async () => {
    await view(host, true, true);
    await until(async () => (await focus()) === '暂停', 'the focus is on 暂停');
    await f.keyboard.press('Tab');
    assert.equal(await focus(), '打开 OhMyTai');
    await f.keyboard.press('Enter');
    await until(async () => (await host.api('panel')).mains === 1, 'the window is asked for');
    await f.keyboard.press('Escape');
    await until(async () => (await host.api('panel')).closes === 1, 'closed');
  });
  await check('opened by the mouse nothing is marked', async () => {
    await view(host, false);
    await view(host, true, false);
    await until(async () => (await f.evaluate(() => document.activeElement?.tagName)) === 'BODY', 'no focus');
  });
  await check('the choices open within the panel; arrows move, Esc closes them and only them', async () => {
    await fit(f, host);
    await f.locator('[data-act=pause]').focus();
    await f.keyboard.press('Enter');
    await until(open, 'the choices');
    assert.deepEqual(await f.locator('#pause-for button').allInnerTexts(), ['30 分钟', '1 小时', '到明天', '一直暂停']);
    assert.equal(await focus(), '30 分钟');
    await f.keyboard.press('ArrowUp');
    assert.equal(await focus(), '一直暂停');
    await f.keyboard.press('ArrowDown');
    const box = await f.locator('#pause-for').boundingBox(), size = f.viewportSize();
    assert.ok(box.x >= 0 && box.y >= 0 && box.x + box.width <= size.width && box.y + box.height <= size.height, `the choices at ${JSON.stringify(box)} of ${JSON.stringify(size)}`);
    await f.screenshot({ path: join(out, 'panel-choices.png') });
    await f.keyboard.press('Escape');
    await until(async () => !(await open()), 'the choices closed');
    assert.equal((await host.api('panel')).closes, 1, 'the panel stays');
  });
  await check('30 分钟 and 1 小时 say when it goes on, here and in the window', async () => {
    for (const [downs, minutes] of [[0, 30], [1, 60]]) {
      const from = Date.now();
      await pauseBy(downs);
      // The minute may turn while it is asked for.
      const at = (ms) => new Intl.DateTimeFormat('en-GB', { timeZone: host.zone.name, hour: '2-digit', minute: '2-digit' }).format(new Date(ms + minutes * 60000));
      let said = '';
      await until(async () => { said = (await says(f)).state; return [at(from), at(Date.now()), at(from + 60000)].some((t) => said === `已暂停，${t}继续`); }, `paused ${minutes} minutes`).catch((e) => { throw new Error(`${e.message}: ${said}, ${at(from)}`); });
      await until(async () => (await p.locator('#rec [role=status]').innerText()).replace(/\s/g, '') === said, `the window says ${said}`);
      if (!downs) await shot(f, host, 'panel-paused');
      await resume();
    }
  });
  await check('到明天 and 一直暂停', async () => {
    await pauseBy(2);
    await both('已暂停，明天继续');
    assert.deepEqual((await says(f)).buttons, ['继续记录', '打开 OhMyTai']);
    await resume();
    await pauseBy(3);
    await both('已暂停');
    assert.equal((await host.status()).resumes, undefined);
    assert.equal(host.disk().paused, true);
    await resume();
  });
  await check('a pause from the tray shows while the panel is open', async () => {
    await host.api('tray-pause', 'tomorrow');
    await both('已暂停，明天继续');
    await host.api('tray-pause', '');
    await both('正在记录');
  });
  await check('the pause button of the window offers the same four', async () => {
    await turn('light');
    await p.locator('#rec [data-act=pause]').click();
    await p.locator('#pause-for:popover-open').waitFor();
    assert.deepEqual(await p.locator('#pause-for button').allInnerTexts(), ['30 分钟', '1 小时', '到明天', '一直暂停']);
    await p.screenshot({ path: join(out, 'window-pause-menu.png') });
    await p.locator('#pause-for button', { hasText: '到明天' }).click();
    await both('已暂停，明天继续');
    await p.screenshot({ path: join(out, 'window-paused.png') });
    await p.locator('#rec [data-act=pause]').click();
    await both('正在记录');
  });
});

scene('first use', { host: {} }, async (w) => {
  const { host, check } = w;
  await check('before consent it says so and leads to the window', async () => {
    const f = await panel(w);
    await view(host, true, true);
    await until(async () => (await says(f)).word === '还没开始记录', 'first use');
    const a = await says(f);
    assert.deepEqual([a.state, a.total, a.apps, a.buttons], [null, null, [], ['打开 OhMyTai']]);
    await shot(f, host, 'panel-first-use');
    await f.getByRole('button', { name: '打开 OhMyTai' }).click();
    await until(async () => (await host.api('panel')).mains === 1, 'the window is asked for');
  });
});

scene('nothing yet', { host: { consentDays: 1 } }, async (w) => {
  const { host, check } = w;
  await check('a day with nothing recorded says so, and can be paused', async () => {
    const f = await panel(w, 'night');
    await view(host, true);
    await until(async () => (await says(f)).word === '今天还没有记录', 'nothing yet');
    const a = await says(f);
    assert.deepEqual([a.state, a.total, a.apps, a.buttons], ['正在记录', null, [], ['暂停', '打开 OhMyTai']]);
    await shot(f, host, 'panel-nothing-yet');
    await host.feed('Editor', 90, 0);
    let total = null;
    await until(async () => (total = (await says(f)).total) === '1分', 'the first use shows').catch((e) => { throw new Error(`${e.message}: ${total}`); });
  });
  await check('with the background gone it says so and leads to the window', async () => {
    const lost = await panel(w, 'day', { route: (g) => g.route('**/bridge/conn', (r) => r.fulfill({ json: { state: 'disconnected', generation: 0, epoch: 0 } })) });
    await view(host, true);
    await until(async () => (await says(lost)).word === '还没连上后台', 'lost');
    const a = await says(lost);
    assert.deepEqual([a.state, a.total, a.buttons], [null, null, ['打开 OhMyTai']]);
    await shot(lost, host, 'panel-no-background');
  });
  await check('a day that cannot be read says so', async () => {
    const bad = await panel(w, 'day', { route: (g) => g.route('**/bridge/call', (r) => (JSON.parse(r.request().postData()).method === 'day.read' ? r.fulfill({ json: { error: { code: 'internal', retryable: false } } }) : r.continue())) });
    await view(host, true);
    await until(async () => (await says(bad)).word === '没读出来', 'not read');
    assert.deepEqual((await says(bad)).buttons, ['暂停', '打开 OhMyTai']);
    await shot(bad, host, 'panel-not-read');
  });
  await check('each error state is said in a few words and leads to the window', async () => {
    for (const [phase, word] of [['storage_error', '存不了数据，记录停了'], ['source_error', '记录停了'], ['config_error', '应用名单有问题，记录停了'], ['recovery_needed', '数据库需要恢复'], ['standby', '这边先不记录'], ['opening', '正在读取']]) {
      const g = await panel(w, 'day', { route: (g) => g.route('**/bridge/call', async (r) => {
        if (JSON.parse(r.request().postData()).method !== 'status.get') return r.continue();
        const answer = await (await r.fetch()).json();
        answer.result.phase = phase;
        return r.fulfill({ json: answer });
      }) });
      await view(host, true);
      await until(async () => (await says(g)).word === word, `${phase} says ${word}`).catch(async (e) => { throw new Error(`${e.message}: ${(await says(g)).word}`); });
      const a = await says(g);
      assert.deepEqual([a.state, a.total, a.buttons], [null, null, ['打开 OhMyTai']], phase);
      assert.equal(await g.locator('.fly .st').isVisible(), false, 'no state line over it');
      if (phase === 'storage_error') await shot(g, host, 'panel-error');
      await g.close();
    }
  });
});

await run();
