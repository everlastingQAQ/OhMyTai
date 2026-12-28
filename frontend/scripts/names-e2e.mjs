// Names of the history and merged names: sorting many at once, merging, taking
// back and apart, and that no page merges or sorts on its own. The real
// background of desktop/cmd/devbridge answers, over a database seeded with
// records under plain names, as an import from an earlier tool leaves them.
//   npm run build && node scripts/names-e2e.mjs --bridge <devbridge binary> --out <dir> [--dist <dir>] [--only <text>]
import assert from 'node:assert/strict';
import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { noOverflow, readable, suite, until } from './lab.mjs';

const { scene, run } = suite('names-e2e');

const DAY = 86400;
/**
 * One record per app and stretch, `minutes` long, laid one after the other into
 * days that all lie before today. The first given is the most used. Most were
 * imported as 其他, which is what an app nobody sorted is stored with.
 */
function history(apps) {
  const records = [];
  let ago = 2 * DAY;
  for (const [app, minutes, category = 'other'] of apps) {
    for (let left = minutes; left > 0; left -= 50) {
      const seconds = Math.min(left, 50) * 60;
      records.push({ app, category, ago: ago + seconds, seconds });
      ago += seconds + 60;
    }
  }
  return records;
}

/** Old names: two of them like Editor, two one another. */
const OLD = history([['Google Chrome', 300, 'study'], ['editor 2', 200], ['chrome', 120], ['Editor x64', 90, 'work'], ['微信旧版', 60], ['PotPlayer64', 40, 'entertainment'], ['记事本', 20], ['画图', 10]]);
const HOST = { consentDays: 3, history: OLD };

/** What the tools of a scene do not know yet. */
function hands({ p, host, ...t }) {
  const names = () => p.locator('#list li .name').allTextContents();
  const file = () => (existsSync(join(host.data, 'names.json')) ? readFileSync(join(host.data, 'names.json'), 'utf8') : null);
  const row = (name) => p.locator(`#list li:has(.open[data-app="${name}"])`);
  const tab = (id) => p.click(`[data-fk="tab:${id}"]`);
  const pick = (name) => p.locator(`dialog [data-fk="pick:${name}"]`);
  const gone = () => p.locator('dialog').waitFor({ state: 'detached' });
  const listed = (want, why) => until(async () => JSON.stringify(await names()) === JSON.stringify(want), why).catch(async (e) => { throw new Error(`${e.message}: ${JSON.stringify(await names())}`); });
  const menu = async (name, what) => { await row(name).locator('.dots').click(); await row(name).locator('.menu button', { hasText: what }).click(); };
  const undo = () => p.locator('.toast.show button', { hasText: '撤销' }).click();
  /** The question before a merged app is recorded again: what it asks, of which names, and with which word. */
  const asked = async () => {
    await p.locator('dialog.ask .members').waitFor();
    return [await p.locator('dialog h2').textContent(), await p.locator('dialog .members li').allTextContents(), await p.locator('dialog [data-fk=resume]').textContent()];
  };
  const policies = () => host.disk().apps.map((a) => a.policy);
  return { names, file, row, tab, pick, gone, listed, menu, undo, asked, policies };
}

const ALL = ['Google Chrome', 'editor 2', 'chrome', 'Editor x64', '微信旧版', 'PotPlayer64', '记事本', '画图'];

scene('names of the history, sorted many at once', { host: HOST }, async (w) => {
  const { p, host, check, go, said, sent, shot } = w, { file, row, tab, pick, gone, listed, undo, names } = hands(w);
  await check('each is listed, the most used first, with the time of all of it', async () => {
    await go('apps');
    await until(async () => (await names()).length === 10, 'all of them');
    assert.deepEqual((await names()).filter((n) => ALL.includes(n)), ALL);
    assert.deepEqual(await w.texts('#list li:first-child .used'), ['5小时']);
    assert.equal(await row('Google Chrome').locator('select').inputValue(), 'Study', 'as it was stored');
    assert.equal(file(), null, 'looking writes nothing');
    await shot('names-apps');
  });

  await check('a single one, as any app; 撤销 takes it out of the file again', async () => {
    await row('画图').locator('select').selectOption('Work');
    await said('画图放进工作了');
    assert.match(file(), /"画图": "Work"/);
    await undo();
    await until(async () => file() === null, 'no file again');
    await until(async () => (await row('画图').locator('select').inputValue()) === 'Other', 'as before');
  });

  await check('整理: tick with the mouse, a range with Shift, say where, and on to the next', async () => {
    await tab('Other');
    await p.click('[data-fk=sort]');
    await p.locator('dialog.sort').waitFor();
    const inside = () => p.locator('dialog li .name').allTextContents();
    assert.deepEqual(await inside(), ['editor 2', 'chrome', '微信旧版', '记事本', '画图']);
    assert.ok(await p.locator('dialog [data-fk="to:Work"]').isDisabled());
    await pick('微信旧版').click();
    await pick('画图').click({ modifiers: ['Shift'] });
    await shot('names-sort');
    await p.click('dialog [data-fk="to:Communication"]');
    await until(async () => (await inside()).length === 2, 'they left the list');
    assert.equal(await p.locator('dialog .said').textContent(), '3 个应用放进沟通了撤销');
    assert.deepEqual(Object.keys(JSON.parse(file()).names).length, 3);
    await p.click('[data-fk=unsort]');
    await until(async () => (await inside()).length === 5, 'back in the list');
    assert.equal(file(), null);
  });

  await check('整理 by keyboard: arrows and space in the list, Tab to say where', async () => {
    const focus = () => w.focus();
    await p.locator('dialog [data-fk=find-put]').focus();
    await p.keyboard.press('ArrowDown');
    assert.equal(await focus(), 'pick:editor 2');
    await p.keyboard.press('Space');
    await p.keyboard.press('ArrowDown');
    await p.keyboard.press('Space');
    // A short list is passed row by row.
    for (let i = 0; i < 4; i++) await p.keyboard.press('Tab');
    assert.equal(await focus(), 'to:Work');
    await p.keyboard.press('Enter');
    await until(async () => (await p.locator('dialog li').count()) === 3, 'two are sorted');
    assert.equal(await focus(), 'pick:微信旧版', 'on to the next');
    await p.keyboard.press('Space');
    for (let i = 0; i < 4; i++) await p.keyboard.press('Tab');
    assert.equal(await focus(), 'to:Study');
    await p.keyboard.press('Space');
    await until(async () => (await p.locator('dialog li').count()) === 2, 'one more');
    await p.keyboard.press('Escape');
    await gone();
    await tab('all');
    assert.equal(await row('chrome').locator('select').inputValue(), 'Work');
  });

  await check('放进… takes them too, and can be taken back', async () => {
    await tab('Entertainment');
    await p.click('[data-fk=fill]');
    await pick('记事本').click();
    await pick('Editor').click();
    await p.click('[data-fk=put]');
    await said('2 个应用放进娱乐了');
    await listed(['PotPlayer64', 'Editor', '记事本'].sort((a, b) => ['PotPlayer64', '记事本', 'Editor'].indexOf(a) - ['PotPlayer64', '记事本', 'Editor'].indexOf(b)), 'in 娱乐');
    assert.equal(host.disk().apps[0].category, 'Entertainment');
    await undo();
    // Rows and names are saved as two files, the old one moved aside first: it is read once that is done.
    await said('撤销了');
    assert.equal(host.disk().apps[0].category, 'Work', 'the row is back');
    await listed(['PotPlayer64'], 'and the name');
  });

  await check('概览 counts them where they were put, and the page only reads what the background made', async () => {
    await go('time');
    await p.click('[data-fk="by:month"]');
    await until(async () => (await p.locator('#total strong').count()) > 0, 'a month');
    await until(async () => (await w.texts('#app'))[0].includes('学习'), 'categories are there');
    assert.ok(sent.every((c) => c.method !== 'names.update' || Object.keys(c.params).sort().join() === 'namesRev,patch,rev'));
  });
});

scene('the page of an old app, reached from 概览', { host: HOST }, async (w) => {
  const { p, check, said } = w, { file } = hands(w);
  await check('it can be sorted and merged there, without 应用 having been seen', async () => {
    await p.click('[data-fk="by:month"]');
    await p.locator('.rank .row', { hasText: 'Google Chrome' }).click();
    await p.locator('main.app').waitFor();
    await p.locator('.self select').selectOption('Work');
    await said('Google Chrome放进工作了');
    assert.match(file(), /"Google Chrome": "Work"/);
    await w.more('合并…');
    await p.locator('dialog.merge [data-fk="pick:chrome"]').click();
    await p.click('[data-fk=merge]');
    await said('合并成Google Chrome了');
    await until(async () => (await p.locator('.self .includes').count()) === 1, 'it says what is in it');
    assert.equal(await p.locator('.self .includes').textContent(), '包含 chrome');
    await w.total('7小时');
  });
});

scene('one software under several names', { host: HOST }, async (w) => {
  const { p, host, check, go, said, shot } = w, { file, row, tab, pick, gone, listed, menu, undo, names, asked, policies } = hands(w);
  const settings = () => readFileSync(join(host.data, 'settings.json'), 'utf8');
  let before;
  await check('合并: what looks alike comes first; nothing is merged by itself', async () => {
    await go('apps');
    await until(async () => (await names()).length === 10, 'all of them');
    assert.equal(file(), null);
    before = settings();
    await menu('Editor', '合并…');
    assert.deepEqual((await p.locator('dialog li .name').allTextContents()).slice(0, 2), ['editor 2', 'Editor x64']);
    assert.equal(await p.locator('dialog li .like').count(), 2);
    assert.ok(await p.locator('[data-fk=merge]').isDisabled());
    await pick('editor 2').click();
    await pick('Editor x64').click();
    assert.equal(await p.locator('dialog .becomes').textContent(), '合并后叫 Editor');
    await shot('names-merge');
    await p.click('[data-fk=merge]');
    await said('合并成Editor了');
    await until(async () => (await names()).length === 8, 'one app now');
    assert.match(await row('Editor').locator('.who small').textContent(), /^3 个名字$/);
    assert.deepEqual(await w.texts('#list li:has(.open[data-app="Editor"]) .used'), ['4小时50分']);
    assert.equal(settings(), before, 'the rows and their rules are as they were');
  });

  await check('撤销 right after: the file and the list as before', async () => {
    await undo();
    await until(async () => file() === null, 'no file');
    await until(async () => (await names()).length === 10, 'apart again');
  });

  await check('two old names become one, under one of theirs; a member is found by its name', async () => {
    await menu('chrome', '合并…');
    assert.equal(await p.locator('dialog li .name').first().textContent(), 'Google Chrome');
    await p.keyboard.press('ArrowDown');
    await p.keyboard.press('Space');
    await p.locator('[data-fk=merge]').focus();
    await p.keyboard.press('Enter');
    await said('合并成chrome了');
    await until(async () => (await names()).length === 9, 'one app now');
    await p.locator('[data-fk=search]').fill('google');
    await listed(['chrome'], 'found by what it was called');
    await p.locator('[data-fk=search]').fill('');
  });

  await check('the page of a merged app: its names, its time, 拆开 and back', async () => {
    const merged = file();
    await row('chrome').locator('.open').click();
    await p.locator('main.app').waitFor();
    assert.equal(await p.locator('.self .includes').textContent(), '包含 Google Chrome');
    await p.click('[data-fk="by:month"]');
    await w.total('7小时');
    await shot('names-app');
    await w.more('拆开');
    await p.click('[data-fk=split]');
    await said('chrome拆开了');
    await w.total('2小时');
    assert.equal(file(), null);
    await undo();
    await w.total('7小时');
    assert.equal(file(), merged, 'byte for byte');
    await p.click('[data-act=back]');
    await w.shown('apps');
  });

  await check('拆开 later, after other changes', async () => {
    await row('画图').locator('select').selectOption('Work');
    await said('画图放进工作了');
    await menu('chrome', '拆开');
    await p.click('[data-fk=split]');
    await until(async () => (await names()).length === 10, 'apart');
    assert.deepEqual(JSON.parse(file()), { version: 1, names: { 画图: 'Work' }, merges: [] });
  });

  await check('a merged app that is partly excluded says so, and 不再记录 stops every one', async () => {
    await menu('Editor', '合并…');
    await pick('Chat').click();
    await p.click('[data-fk=merge]');
    await said('合并成Editor了');
    await until(async () => (await row('Editor').locator('.who small').count()) === 1, 'merged');
    await menu('Editor', '不再记录');
    await said('不再记录Editor了');
    assert.deepEqual(host.disk().apps.map((a) => a.policy), ['Exclude', 'Exclude']);
    await tab('off');
    await row('Editor').locator('[data-act=restore]').click();
    assert.deepEqual(await asked(), ['恢复记录Editor？', ['Editor', 'Chat'], '恢复记录']);
    await p.click('[data-fk=resume]');
    await until(async () => policies().every((x) => x !== 'Exclude'), 'both are recorded again');
    await tab('all');
    // One of them excluded before they are merged.
    await menu('Editor', '拆开');
    await p.click('[data-fk=split]');
    await until(async () => (await row('Chat').count()) === 1, 'apart');
    await menu('Chat', '不再记录');
    await said('不再记录Chat了');
    await menu('Editor', '合并…');
    assert.match(await p.locator('dialog li[data-name=Chat]').textContent(), /不记录/);
    await pick('Chat').click();
    await p.click('[data-fk=merge]');
    await until(async () => (await row('Editor').locator('.who small').count()) === 1, 'merged');
    assert.equal(await row('Editor').locator('.who small').textContent(), '2 个名字 · 部分不记录');
    await shot('names-partly');
  });

  await check('its page says so too, and names them; 恢复记录 names them again and can be left', async () => {
    await row('Editor').locator('.open').click();
    await p.locator('main.app').waitFor();
    assert.equal(await p.locator('.self .partly').textContent(), '部分不记录：Chat');
    await shot('names-partly-app');
    await w.more('恢复记录');
    assert.deepEqual(await asked(), ['恢复记录Editor？', ['Chat'], '恢复记录']);
    assert.equal(await w.focus(), 'cancel-resume', 'a key pressed by chance changes nothing');
    await shot('names-resume');
    await p.keyboard.press('Enter');
    await gone();
    assert.deepEqual(policies(), ['Standard', 'Exclude']);
    await p.click('[data-act=back]');
    await w.shown('apps');
    await menu('Editor', '恢复记录');
    assert.deepEqual(await asked(), ['恢复记录Editor？', ['Chat'], '恢复记录']);
    await p.click('[data-fk=resume]');
    await until(async () => (await row('Editor').locator('.who small').textContent()) === '2 个名字', 'both again');
    assert.deepEqual(policies(), ['Standard', 'Standard']);
  });
});

scene('merged apps merged once more, then taken apart', { host: HOST }, async (w) => {
  const { p, check, go, said, shot } = w, { file, row, pick, menu, names } = hands(w);
  await check('拆开 gives back the earlier ones as they were, with their category', async () => {
    await go('apps');
    await until(async () => (await names()).length === 10, 'all of them');
    await menu('Google Chrome', '合并…');
    await pick('chrome').click();
    await p.click('[data-fk=merge]');
    await said('合并成Google Chrome了');
    await row('Google Chrome').locator('select').selectOption('Communication');
    await said('Google Chrome放进沟通了');
    const before = JSON.parse(file());
    await menu('微信旧版', '合并…');
    await pick('Google Chrome').click();
    await p.click('[data-fk=merge]');
    await said('合并成微信旧版了');
    await until(async () => (await names()).length === 8, 'one app of three names');
    await menu('微信旧版', '拆开');
    assert.deepEqual(await p.locator('dialog .members li').allTextContents(), ['微信旧版', 'Google Chrome、chrome仍是一个']);
    await shot('names-split');
    await p.click('[data-fk=split]');
    await until(async () => (await names()).length === 9, 'two apps');
    assert.deepEqual(JSON.parse(file()), before);
    assert.equal(await row('Google Chrome').locator('.who small').textContent(), '2 个名字');
    assert.equal(await row('Google Chrome').locator('select').inputValue(), 'Communication');
  });
});

scene('the list after names were merged or taken apart', { host: HOST, window: { width: 1280, height: 420 } }, async (w) => {
  const { p, check, go, said, shot } = w, { row, pick, menu, names } = hands(w);
  /** The app has the focus and is inside the window. */
  const atHand = async (name) => {
    await until(async () => row(name).evaluate((li) => li.contains(document.activeElement)).catch(() => false), `${name} has the focus`);
    await until(async () => { const b = await row(name).boundingBox(); return b && b.y >= 0 && b.y + b.height <= 421; }, `${name} is in view`);
  };
  await check('sorted by time again, with the app in view and under the keys', async () => {
    await go('apps');
    await until(async () => (await names()).length === 10, 'all of them');
    assert.equal((await names())[7], '画图');
    await menu('画图', '合并…');
    await pick('Google Chrome').click();
    await p.click('[data-fk=merge]');
    await said('合并成画图了');
    await until(async () => (await names())[0] === '画图', 'the most used now');
    await atHand('画图');
    await shot('names-merged-list');
    await menu('画图', '拆开');
    await p.click('[data-fk=split]');
    await said('画图拆开了');
    await until(async () => (await names())[0] === 'Google Chrome' && (await names())[7] === '画图', 'each in its place');
    await atHand('画图');
  });

  await check('撤销, and one merged from its own page', async () => {
    await p.locator('.toast.show button', { hasText: '撤销' }).click();
    await until(async () => (await names())[0] === '画图', 'one again, and first');
    await atHand('画图');
    await row('记事本').locator('.open').click();
    await p.locator('main.app').waitFor();
    await w.more('合并…');
    await p.locator('dialog.merge [data-fk="pick:editor 2"]').click();
    await p.click('[data-fk=merge]');
    await said('合并成记事本了');
    await p.click('[data-act=back]');
    await w.shown('apps');
    await until(async () => (await names())[1] === '记事本', 'second now');
    await atHand('记事本');
  });
});

/** Enough of them that the list is long. */
const SOME = history(Array.from({ length: 40 }, (_, i) => [`工具 ${String(i).padStart(2, '0')}`, 80 - i]));

scene('excluding, restoring and renaming while the history is listed', { host: { consentDays: 3, history: SOME }, window: { width: 1280, height: 560 } }, async (w) => {
  const { p, check, go, said } = w, { row, tab, menu, names } = hands(w);
  /** The fewest rows the list has had from now on, and the highest it stood. */
  const watch = () => p.evaluate(() => {
    const root = document.querySelector('#root'), seen = window.listed = { fewest: Infinity, top: root.scrollTop };
    const look = () => { seen.fewest = Math.min(seen.fewest, document.querySelectorAll('#list li').length); seen.top = Math.min(seen.top, root.scrollTop); };
    look();
    window.watcher?.disconnect();
    (window.watcher = new MutationObserver(look)).observe(root, { childList: true, subtree: true });
    root.onscroll = look;
  });
  const held = () => p.evaluate(() => window.listed);
  await check('the list is not emptied and does not jump', async () => {
    await go('apps');
    await p.click('[data-fk=more]');
    await until(async () => (await names()).length === 42, 'all of them');
    for (const [what, say] of [['不再记录', '不再记录Editor了'], ['撤销', /会记录Editor/]]) {
      await row('Chat').scrollIntoViewIfNeeded();
      const at = await w.scrolled(), count = await p.locator('#list li').count();
      assert.ok(at > 500, 'scrolled far down');
      await watch();
      if (what === '撤销') await p.locator('.toast.show button', { hasText: what }).click();
      else await menu('Editor', what);
      await said(say);
      await p.waitForTimeout(1500);
      const { fewest, top } = await held();
      assert.ok(fewest >= count - 1, `${what}: ${fewest} of ${count} rows were left`);
      assert.ok(top >= at - 80, `${what}: it stood at ${top}, from ${at}`);
    }
  });

  await check('nor by 改名', async () => {
    await row('Chat').scrollIntoViewIfNeeded();
    const at = await w.scrolled(), count = await p.locator('#list li').count();
    await watch();
    await menu('Chat', '改名');
    await p.locator('dialog [data-fk=name]').fill('聊天');
    await p.keyboard.press('Enter');
    await said('改叫聊天了');
    await p.waitForTimeout(1500);
    const { fewest, top } = await held();
    assert.equal(fewest, count, `${fewest} of ${count} rows were left`);
    assert.ok(top >= at - 80, `it stood at ${top}, from ${at}`);
    await tab('all');
  });
});

scene('one sort right after another', { host: HOST }, async (w) => {
  const { p, check, go } = w, { row, file, names } = hands(w);
  await check('both are kept, though the first had not been answered', async () => {
    await go('apps');
    await until(async () => (await names()).length === 10, 'all of them');
    // Two hands could not be quicker: the second is chosen before the first is even sent.
    await p.evaluate(() => {
      for (const [name, to] of [['画图', 'Work'], ['记事本', 'Study']]) {
        const el = document.querySelector(`#list li:has(.open[data-app="${name}"]) select`);
        el.value = to;
        el.dispatchEvent(new Event('change', { bubbles: true }));
      }
    });
    await until(async () => /"画图": "Work"/.test(file()) && /"记事本": "Study"/.test(file()), 'both are written');
    assert.equal(await row('记事本').locator('select').inputValue(), 'Study');
  });
});

/** Earlier tools knew the editor under two spellings of the name it has now, on different days. */
const SPELLED = [['EDITOR', 2, 50], ['editor', 1, 30], ['画图', 1, 10]].map(([app, days, minutes], i) => ({ app, category: 'other', ago: days * DAY + i * 3600, seconds: minutes * 60 }));

scene('two old spellings beside a current app of that name', { host: { consentDays: 3, history: SPELLED } }, async (w) => {
  const { p, host, check, go, said } = w, { row, file, names } = hands(w);
  const sorted = () => JSON.parse(file() ?? '{"names":{}}').names;
  await check('each keeps its name on every page, and what is done on one is done to it alone', async () => {
    await go('apps');
    await until(async () => (await names()).length === 5, 'all of them');
    const before = host.disk().apps[0].category;
    // The day that only one of the two was used.
    await go('time');
    await p.click('[data-fk=prev]');
    // The other one, used only the day before, is not listed.
    const day = p.locator('.rank .row', { hasText: '历史' });
    await day.waitFor();
    await day.click();
    await p.locator('main.app').waitFor();
    assert.equal(await p.locator('.self strong').textContent(), 'editor 历史');
    await p.locator('.self select').selectOption('Communication');
    await said('editor 历史放进沟通了');
    assert.deepEqual(sorted(), { editor: 'Communication' });
    await go('apps');
    await until(async () => (await names()).includes('EDITOR 历史'), 'the other one');
    assert.ok((await names()).includes('editor 历史'), 'under the same name as on its page');
    await row('EDITOR 历史').locator('select').selectOption('Entertainment');
    await said('EDITOR 历史放进娱乐了');
    assert.deepEqual(sorted(), { EDITOR: 'Entertainment', editor: 'Communication' });
    assert.equal(host.disk().apps[0].category, before, 'the current one is as it was');
    assert.equal(await row('editor 历史').locator('select').inputValue(), 'Communication');
  });
});

const chosen = (n, name, source) => ({ id: `v${String(n).repeat(32)}`, exe: `${name}.exe`, name, category: 'Work', policy: 'Standard', source });
const PICKY = { mode: 'selected', apps: [chosen(1, 'Editor', 'user'), chosen(2, 'Chat', 'catalog'), chosen(3, 'Browser', 'catalog'), chosen(4, 'Preview', 'catalog')] };

scene('a merged app where only the chosen are recorded', { host: { settings: PICKY, history: history([['画图', 10]]) } }, async (w) => {
  const { p, host, check, go, said, shot } = w, { row, pick, menu, names, asked } = hands(w);
  await check('what was never chosen is named, and is not said to be taken up again', async () => {
    await go('apps');
    await until(async () => (await names()).includes('画图'), 'listed');
    await menu('Editor', '合并…');
    await pick('Chat').click();
    await p.click('[data-fk=merge]');
    await said('合并成Editor了');
    await until(async () => (await row('Editor').locator('.who small').count()) === 1, 'merged');
    assert.equal(await row('Editor').locator('.who small').textContent(), '2 个名字 · 部分不记录');
    await row('Editor').locator('.open').click();
    await p.locator('main.app').waitFor();
    assert.equal(await p.locator('.self .partly').textContent(), '部分不记录：Chat');
    await w.more(/^记录$/);
    assert.deepEqual(await asked(), ['记录Editor？', ['Chat'], '记录']);
    await shot('names-record-selected');
    await p.click('[data-fk=resume]');
    await until(async () => host.disk().apps[1].source === 'user', 'chosen now');
    await until(async () => (await p.locator('.self .partly').count()) === 0, 'all of it is recorded');
  });

  await check('none of it chosen yet: the button says 记录, with no arrow back', async () => {
    await p.click('[data-act=back]');
    await w.shown('apps');
    // Where only the chosen are recorded, what was not chosen stands in the other list.
    await p.click('[data-fk="tab:off"]');
    await menu('Browser', '合并…');
    await pick('Preview').click();
    await p.click('[data-fk=merge]');
    await said('合并成Browser了');
    await row('Browser').locator('.open').click();
    await p.locator('main.app').waitFor();
    const button = p.locator('.self [data-fk=restore]');
    assert.equal(await button.textContent(), '记录');
    assert.equal(await button.locator('path').getAttribute('d'), 'M12 5v14M5 12h14', 'a plus, as in the list');
    await button.click();
    assert.deepEqual(await asked(), ['记录Browser？', ['Browser', 'Preview'], '记录']);
    await p.click('[data-fk=resume]');
    await until(async () => host.disk().apps.slice(2).every((a) => a.source === 'user'), 'both chosen');
  });
});

scene('two names that differ by case only', { host: { consentDays: 3, history: history([['PotPlayer', 90], ['potplayer', 40], ['画图', 10]]) } }, async (w) => {
  const { p, check, go, said } = w, { row, names, menu } = hands(w);
  await check('each is its own row and page until merged', async () => {
    await go('apps');
    await until(async () => (await names()).length === 5, 'all of them');
    assert.deepEqual((await names()).slice(0, 3), ['PotPlayer', 'potplayer', '画图']);
    await row('potplayer').locator('.open').click();
    await p.locator('main.app').waitFor();
    await p.click('[data-fk="by:month"]');
    await w.total('40分');
    await p.locator('.self select').selectOption('Entertainment');
    await said('potplayer放进娱乐了');
    await p.click('[data-act=back]');
    await w.shown('apps');
    assert.deepEqual([await row('PotPlayer').locator('select').inputValue(), await row('potplayer').locator('select').inputValue()], ['Other', 'Entertainment']);
    await menu('potplayer', '合并…');
    assert.equal(await p.locator('dialog li .name').first().textContent(), 'PotPlayer');
    await p.locator('dialog [data-fk="pick:PotPlayer"]').click();
    await p.click('[data-fk=merge]');
    await said('合并成potplayer了');
    await until(async () => (await names()).length === 4, 'one app');
    assert.deepEqual(await w.texts('#list li:has(.open[data-app="potplayer"]) .used'), ['2小时10分']);
    assert.equal(await row('potplayer').locator('select').inputValue(), 'Entertainment');
  });
});

/** As the owner's: many names, hardly any with a row, some long. */
const MANY = history(Array.from({ length: 150 }, (_, i) => [i % 17 === 0 ? `A-Program-With-A-Name-Nobody-Would-Ever-Choose-Number-${i}` : `工具 ${String(i).padStart(3, '0')}`, Math.max(1, 90 - Math.floor(i / 2)), i % 10 === 0 ? 'work' : 'other']));

scene('a hundred and fifty names, narrow and by every light', { host: { consentDays: 3, history: MANY }, window: { width: 720, height: 560 } }, async (w) => {
  const { p, check, go, said, shot } = w, { row, tab, gone, names } = hands(w);
  await check('720 wide: the list, 整理 and 合并 stay inside the window', async () => {
    await go('apps');
    await until(async () => (await p.locator('[data-fk=more]').count()) === 1, 'the list is folded');
    await noOverflow(p);
    await shot('many-apps-720');
    await tab('Other');
    await p.click('[data-fk=sort]');
    await p.locator('dialog.sort li').first().waitFor();
    await noOverflow(p);
    const list = p.locator('dialog li');
    const count = await list.count();
    // A long list is one stop: Tab leaves it for where to put them.
    await p.keyboard.press('ArrowDown');
    await p.keyboard.press('Space');
    await p.keyboard.press('ArrowDown');
    await p.keyboard.press('Tab');
    assert.match(await w.focus(), /^to:/);
    await list.first().locator('input').click();
    assert.ok(!(await list.first().locator('input').isChecked()), 'and not after all');
    await list.first().locator('input').click();
    await list.nth(29).locator('input').click({ modifiers: ['Shift'] });
    await p.click('dialog [data-fk="to:Work"]');
    await until(async () => (await list.count()) === count - 30, '30 at once');
    await shot('many-sort-720');
    await p.click('[data-fk=sorted]');
    await gone();
  });

  await check('everything on show can be read, by day, by night and at dusk', async () => {
    await tab('all');
    await w.readable('应用');
    await tab('Other');
    await p.click('[data-fk=sort]');
    await p.locator('dialog.sort li').first().waitFor();
    await p.locator('dialog li input').first().click();
    await w.readable('整理');
    await p.keyboard.press('Escape');
    await gone();
    await tab('all');
    const first = (await names())[0];
    await row(first).locator('.dots').click();
    await row(first).locator('.menu button', { hasText: '合并…' }).click();
    await p.locator('dialog.merge li').first().waitFor();
    await p.locator('dialog li input').first().click();
    await noOverflow(p);
    await w.readable('合并');
    await shot('many-merge-720');
    await p.click('[data-fk=merge]');
    await said(/合并成.*了/);
    // It lies over the rows while it is shown.
    await p.locator('.toast.show').waitFor({ state: 'detached', timeout: 10000 });
    await w.readable('合并以后');
    await go('settings');
    await p.click('[data-fk="look:dusk"]');
    await go('apps');
    await readable(p, '应用 in the dusk');
    await noOverflow(p);
    await shot('many-apps-dusk-720');
    await tab('Other');
    await p.click('[data-fk=sort]');
    await p.locator('dialog.sort li').first().waitFor();
    await p.locator('dialog li input').first().click();
    await readable(p, '整理 in the dusk');
  });
});

await run();
