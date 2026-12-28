// Suggested categories on 应用, against the real background composition
// (desktop/cmd/devbridge, synthetic rows and records only), in Chromium.
//   npm run build && node scripts/suggest-e2e.mjs --bridge <devbridge binary> --out <dir> [--dist <dir>] [--only <text>]
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { noOverflow, readable, suite, until } from './lab.mjs';

const { scene, run } = suite('suggest-e2e');
const DAY = 86400;

const row = (name, exe, category = 'Uncategorized') => ({ id: `x${createHash('sha256').update(exe).digest('hex').slice(0, 32)}`, name, exe, category, policy: 'Standard', source: 'catalog' });
/** What the records and the changes call an app. */
const keys = Object.fromEntries(['wemeetapp.exe', 'sumatrapdf.exe', 'potplayermini64.exe', 'blender.exe', 'unheard.exe'].map((exe) => [exe.split('.')[0], `OMT-${row('', exe).id}`]));
const WEMEET = keys.wemeetapp, SUMATRA = keys.sumatrapdf, PLAYER = keys.potplayermini64, BLENDER = keys.blender, UNHEARD = keys.unheard;
/** Three in no category that the table knows, one in a category, one it does not know. */
const APPS = [row('腾讯会议', 'wemeetapp.exe'), row('SumatraPDF', 'sumatrapdf.exe'), row('PotPlayer', 'potplayermini64.exe'), row('Blender', 'blender.exe', 'Work'), row('unheard', 'unheard.exe')];
/** Minutes of each, on days before today. */
function history(apps) {
  let ago = 2 * DAY;
  return apps.map(([app, minutes, category = 'other']) => {
    const seconds = minutes * 60;
    ago += seconds + 60;
    return { app, category, ago, seconds };
  });
}
/** And enough others that the list is one to search in. */
const MORE = ['one', 'two', 'three', 'four'].map((n) => row(`tool ${n}`, `tool-${n}.exe`));
const HOST = { settings: { apps: [...APPS, ...MORE] }, history: history([[BLENDER, 60, 'work'], [WEMEET, 40], [SUMATRA, 25], [PLAYER, 12], [UNHEARD, 5]]) };
const NONE = { settings: { apps: [APPS[3], APPS[4]] }, history: history([[BLENDER, 60, 'work'], [UNHEARD, 5]]) };

/** What the tests do with the line and the list. */
function hands(p, host, t) {
  const line = p.locator('#list header .offer');
  const says = async (n) => {
    if (!n) return line.waitFor({ state: 'detached' });
    await until(async () => (await line.count()) === 1 && (await line.locator('span').innerText()) === `${n} 个应用有建议的分类`, `the line says ${n}`);
  };
  const box = p.locator('dialog.suggest[open]');
  const see = async () => { await line.locator('button').click(); await box.waitFor(); };
  const listed = () => p.evaluate(() => [...document.querySelectorAll('dialog.suggest li label')].map((l) => [l.querySelector('input').checked, l.querySelector('.name').textContent, l.querySelector('small')?.textContent.replace(/\s/g, ''), l.querySelector('.kind').textContent]));
  const tick = (name) => box.locator('li', { hasText: name }).locator('input');
  const button = (fk) => box.locator(`[data-fk=${fk}]`);
  const categories = () => Object.fromEntries(host.disk().apps.map((a) => [a.name, a.category]));
  const declined = () => (existsSync(join(host.data, 'suggestions.json')) ? JSON.parse(readFileSync(join(host.data, 'suggestions.json'), 'utf8')).declined : []);
  const undo = () => p.locator('.toast.show button', { hasText: '撤销' }).click();
  const first = () => p.locator('#list li').first().evaluate((e) => Math.round(e.getBoundingClientRect().top));
  const both = async (name) => {
    for (const look of ['light', 'dark']) {
      await t.turn(look);
      await readable(p, `${name}, ${look}`);
      await t.shot(`${name}-${look}`);
    }
  };
  return { line, says, box, see, listed, tick, button, categories, declined, undo, first, both };
}

const AS_WAS = Object.fromEntries([...APPS, ...MORE].map((a) => [a.name, a.category]));
const OFFERED = [[true, '腾讯会议', '40分钟', '沟通'], [true, 'SumatraPDF', '25分钟', '学习'], [true, 'PotPlayer', '12分钟', '娱乐']];

scene('the line, the list, and what is said to it', { host: HOST }, async ({ p, host, check, ...t }) => {
  const h = hands(p, host, t), { go, said, sent } = t;

  await check('an answer that comes late moves no row', async () => {
    await t.hold('suggestions.read');
    await go('apps');
    await p.locator('#list li').first().waitFor();
    await t.held('suggestions.read');
    assert.equal(await h.line.count(), 0);
    const before = await h.first();
    await t.free();
    await h.says(3);
    assert.equal(await h.first(), before);
    await h.both('line');
  });

  await check('only in 全部 and 未分类, and not while searching', async () => {
    await p.click('[data-fk="tab:Work"]');
    await h.says(0);
    await p.click('[data-fk="tab:off"]');
    await h.says(0);
    await p.click('[data-fk="tab:Uncategorized"]');
    await h.says(3);
    // The button of this list stays where it was, at the right.
    const [sort, list] = await Promise.all([p.locator('[data-fk=sort]').boundingBox(), p.locator('#list').boundingBox()]);
    assert.ok(Math.abs(sort.x + sort.width - (list.x + list.width)) <= 2, '整理 at the right');
    await p.click('[data-fk="tab:all"]');
    await p.fill('[data-fk=search]', 'pot');
    await h.says(0);
    await p.fill('[data-fk=search]', '');
    await h.says(3);
  });

  await check('asked once: not again for another list, another page or time going by', async () => {
    const before = t.calls('suggestions.read');
    assert.equal(before, 1);
    await go('time');
    await go('settings');
    await go('apps');
    await h.says(3);
    await p.waitForTimeout(1200);
    assert.equal(t.calls('suggestions.read'), 1);
  });

  await check('看看: each with its time and category, all ticked; 以后再说 and Escape change nothing', async () => {
    await h.see();
    assert.deepEqual(await h.listed(), OFFERED);
    assert.equal(await h.box.locator('h2').innerText(), '建议的分类');
    assert.deepEqual(await h.box.locator('.acts button').allInnerTexts(), ['分好这 3 个', '以后再说', '不用建议']);
    assert.equal(await t.focus(), 'take');
    await h.both('list');
    await h.button('later').click();
    await h.box.waitFor({ state: 'detached' });
    await h.says(3);
    assert.equal(await t.focus(), 'offer');
    await p.keyboard.press('Enter');
    await h.box.waitFor();
    await p.keyboard.press('Escape');
    await h.box.waitFor({ state: 'detached' });
    assert.equal(await t.focus(), 'offer');
    assert.equal(t.calls('names.update'), 0);
    assert.deepEqual([h.categories(), h.declined()], [AS_WAS, []]);
  });

  await check('by the keys: a tick off, and the button counts what is left; none ticked, nothing to do', async () => {
    await h.see();
    await h.tick('PotPlayer').focus();
    await p.keyboard.press('Space');
    assert.equal(await h.button('take').innerText(), '分好这 2 个');
    await h.both('unticked');
    for (const name of ['腾讯会议', 'SumatraPDF']) await h.tick(name).click();
    assert.deepEqual([await h.button('take').innerText(), await h.button('take').isDisabled()], ['分好', true]);
    for (const name of ['腾讯会议', 'SumatraPDF']) await h.tick(name).click();
  });

  await check('分好: the ticked get their category, the other is not asked about again, as one change', async () => {
    await t.keepOffers();
    await h.button('take').click();
    await said('2 个应用分好了');
    await h.box.waitFor({ state: 'detached' });
    await h.says(0);
    assert.deepEqual(h.categories(), { ...AS_WAS, 腾讯会议: 'Communication', SumatraPDF: 'Study' });
    assert.equal(h.declined().length, 1);
    const changes = sent.filter((c) => c.method === 'names.update');
    assert.equal(changes.length, 1);
    assert.deepEqual(changes[0].params.patch, { suggest: { keys: [WEMEET, SUMATRA] }, decline: { keys: [PLAYER] } });
    await h.both('message');
  });

  await check('one 撤销 brings back exactly what was', async () => {
    await h.undo();
    await said('撤销了');
    await h.says(3);
    assert.deepEqual([h.categories(), h.declined()], [AS_WAS, []]);
    assert.equal(t.calls('names.update'), 2);
  });

  await check('不用建议: all turned down, the apps untouched, and back with 撤销', async () => {
    await h.see();
    await h.tick('SumatraPDF').click();
    await h.button('never').click();
    await said('这些应用不再建议');
    await h.says(0);
    assert.deepEqual([h.categories(), h.declined().length], [AS_WAS, 3]);
    await h.undo();
    await said('撤销了');
    await h.says(3);
    assert.deepEqual(h.declined(), []);
  });

  await check('by day, at dusk and by night; narrow and low windows, no motion', async () => {
    await go('settings');
    await p.click('[data-fk="look:dusk"]');
    await go('apps');
    await h.says(3);
    await readable(p, 'the line, dusk');
    await t.shot('line-dusk');
    await h.see();
    await readable(p, 'the list, dusk');
    await t.shot('list-dusk');
    await p.keyboard.press('Escape');
    await go('settings');
    await p.click('[data-fk="look:sky"]');
    await go('apps');
    await p.emulateMedia({ reducedMotion: 'reduce' });
    for (const [width, height] of [[360, 700], [390, 720], [600, 720], [720, 560], [1280, 860]]) {
      await t.size(width, height);
      for (const tab of ['all', 'Uncategorized']) {
        await p.click(`[data-fk="tab:${tab}"]`);
        await h.line.waitFor();
        await noOverflow(p);
        const [head, line] = await Promise.all([p.locator('#list header').boundingBox(), h.line.boundingBox()]);
        assert.ok(head.height <= 41 && line.height <= 40, `the line takes no row of its own at ${width}: ${head.height}, ${line.height}`);
        assert.equal(await h.line.locator('span').evaluate((e) => e.scrollWidth > e.clientWidth), false, `not cut off at ${width}, ${tab}`);
        // Where the head is narrow the line says less, by the same words.
        assert.equal(await h.line.locator('span').innerText(), head.width <= 430 ? '3 个有建议' : '3 个应用有建议的分类', `what it says at ${width}`);
        await t.shot(`line-${tab}-${width}x${height}`);
      }
      await h.see();
      const at = await h.box.boundingBox();
      assert.ok(at.x >= 0 && at.x + at.width <= width && at.y >= 0 && at.y + at.height <= height, `the list is on the screen at ${width}×${height}`);
      await noOverflow(p);
      await t.shot(`list-${width}x${height}`);
      await p.keyboard.press('Escape');
    }
    await t.size(1280, 860);
    await p.emulateMedia({ reducedMotion: null });
    await p.click('[data-fk="tab:all"]');
  });
});

scene('when it changes under the list, or cannot be asked', { host: HOST }, async ({ p, host, check, ...t }) => {
  const h = hands(p, host, t), { go, said } = t;
  const call = async (method, params) => {
    const { epoch, generation } = await host.api('conn');
    const r = await host.api('call', { method, params, ref: { epoch, generation } });
    assert.equal(r.error, null);
    return r.result;
  };

  await check('refused by the background: nothing at all, and asked again on the next visit', async () => {
    await p.evaluate(() => { window.gate.spoil['suggestions.read'] = (a) => { delete a.result; a.error = { code: 'unavailable', retry: true }; }; });
    await go('apps');
    await until(() => t.calls('suggestions.read') === 1, 'asked');
    await p.waitForTimeout(600);
    assert.equal(await h.line.count(), 0);
    assert.equal(t.calls('suggestions.read'), 1, 'and not over and over');
    await go('time');
    await go('apps');
    await h.says(3);
  });

  await check('changed by another window: not done, said, read again, and the ticks stay', async () => {
    await h.see();
    await h.tick('PotPlayer').click();
    const { namesRev } = await host.status();
    await call('names.update', { rev: host.disk().rev, namesRev: namesRev ?? 0, patch: { categorize: { keys: [SUMATRA], category: 'Work' } } });
    await h.button('take').click();
    await h.box.locator('.said', { hasText: '这次没分好' }).waitFor();
    assert.deepEqual((await h.listed()).map((x) => x.slice(0, 2)), [[true, '腾讯会议'], [false, 'PotPlayer']]);
    assert.deepEqual([h.categories(), h.declined()], [{ ...AS_WAS, SumatraPDF: 'Work' }, []]);
    // As it is now, it goes through.
    await h.button('take').click();
    await said('1 个应用分好了');
    assert.deepEqual([h.categories().腾讯会议, h.declined()], ['Communication', [PLAYER]]);
    await h.says(0);
  });

  await check('a category changed by hand is no longer offered, without a new visit', async () => {
    await p.locator('.toast.show button').click();
    await said('撤销了');
    await h.says(2);
    const select = p.locator('#list li', { hasText: 'PotPlayer' }).locator('select');
    if (await select.count()) await select.selectOption('Work');
    else {
      await p.locator('#list li', { hasText: 'PotPlayer' }).locator('.cat > button').click();
      await p.locator('#list li', { hasText: 'PotPlayer' }).locator('.cat [popover] button', { hasText: '工作' }).click();
    }
    await h.says(1);
  });

  await check('a new connection puts the list away and asks anew', async () => {
    await h.see();
    const before = t.calls('suggestions.read'), old = await t.drop();
    await until(async () => (await host.api('conn')).generation > old.generation && t.calls('suggestions.read') > before, 'asked anew', 15000);
    await until(async () => (await p.locator('dialog.suggest').count()) === 0, 'put away');
    await h.says(1);
  });
});

scene('nothing to suggest', { host: NONE }, async ({ p, host, check, ...t }) => {
  const h = hands(p, host, t);
  await check('nothing is added to the page', async () => {
    await t.go('apps');
    await until(() => t.calls('suggestions.read') === 1, 'asked');
    await p.waitForTimeout(600);
    assert.equal(await h.line.count(), 0);
  });
});

await run();
