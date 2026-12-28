// Correcting recorded time in 时间轴, against the real background composition
// (desktop/cmd/devbridge, synthetic samples only), in Chromium.
//   npm run build && node scripts/edits-e2e.mjs --bridge <devbridge binary> --out <dir> [--dist <dir>] [--only <text>]
import assert from 'node:assert/strict';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { parseSnapshot } from '../src/data/contract.ts';
import { clip, pieces, secondsIn, takenParts, usesOf } from '../src/data/edits.ts';
import { buildDay } from '../src/data/model.ts';
import { stretches } from '../src/data/stretch.ts';
import { noOverflow, readable, suite, until } from './lab.mjs';

const { scene, run } = suite('edits-e2e');
const DAY = 86400;
/** The counted seconds that `yesterday` leaves. Where one app takes over from
 * another, the second in between is neither's: two of them here. */
const EDITOR = 68 * 60 - 1, CHAT = 22 * 60 - 1;

/** The host's present day: its first second, and the second of a time of yesterday, "09:00". */
function clockOf(host) {
  const now = Math.floor(Date.now() / 1000), today = Math.floor((now + host.zone.off) / DAY) * DAY - host.zone.off;
  const at = (hhmm) => today - DAY + Number(hhmm.slice(0, 2)) * 3600 + Number(hhmm.slice(3, 5)) * 60;
  return { now, today, at, yesterday: new Date((today - DAY + host.zone.off) * 1000).toISOString().slice(0, 10) };
}

/**
 * `seconds` of `app` from `from` on, to the second. The host counts back from
 * its own present, so the call is made just after a second begins.
 */
async function fed(host, app, from, seconds) {
  await new Promise((done) => setTimeout(done, 1020 - (Date.now() % 1000)));
  assert.notEqual(await host.feed(app, seconds, Math.floor(Date.now() / 1000) - from - seconds), false, `${app} ${from}`);
}

/**
 * Yesterday, so that nothing about it depends on the hour of the run: Editor
 * from 09:00 with two minutes of Chat inside, Chat from 10:00, Editor from
 * 11:00. Latest first that is: 40 分, 20 分, 30 分 (of which Chat 2), 1 小时 30 分.
 */
async function yesterday(p, host) {
  const { at } = clockOf(host);
  const use = [['Editor', '09:00', 14], ['Chat', '09:14', 2], ['Editor', '09:16', 14], ['Chat', '10:00', 20], ['Editor', '11:00', 40]];
  for (const [app, from, minutes] of use) await fed(host, app, at(from), minutes * 60);
  // What is left of a lot of writes waits for what comes next, which in real use never stops.
  await fed(host, 'Private', at('11:40'), 30);
  await p.locator('[data-fk=prev]').click();
  await p.waitForFunction(() => document.querySelector('#total strong')?.textContent.replace(/\s/g, '') === '1小时30分' && document.querySelectorAll('.it').length === 3);
}

/** What the tests do with 时间轴. */
function hands(p, host, t) {
  /** The rows, without spaces and the letters that stand for pictures. */
  const rows = () => p.evaluate(() => [...document.querySelectorAll('.line .it')].map((e) => {
    const c = e.cloneNode(true);
    for (const x of c.querySelectorAll('[aria-hidden=true]')) x.remove();
    return c.textContent.replace(/\s/g, '');
  }));
  const shows = async (want) => {
    await until(async () => (await rows()).join('|') === want.join('|'), 'rows').catch(async (e) => { throw new Error(`${e.message}: ${(await rows()).join('|')} instead of ${want.join('|')}`); });
  };
  const li = (time) => p.locator('.line li', { has: p.locator('time', { hasText: time }) });
  const menu = async (time) => { await li(time).locator('.dots').click(); await li(time).locator('.menu:popover-open').waitFor(); };
  const act = async (time, say) => { await menu(time); await li(time).locator('.menu button', { hasText: say }).click(); };
  const toast = (words) => p.locator('.toast.show', { hasText: words }).waitFor();
  const undoToast = () => p.locator('.toast.show .link').click();
  const line = p.locator('.line .edits');
  const lined = async (n) => { if (!n) await line.waitFor({ state: 'detached' }); else await until(async () => (await line.count()) === 1 && (await line.innerText()).includes(`改过 ${n} 处`), `改过 ${n} 处`); };
  const box = p.locator('dialog[open]');
  const openList = async () => { await line.click(); await box.waitFor(); };
  const changes = () => p.evaluate(() => [...document.querySelectorAll('dialog[open] .changes li')].map((li) => `${li.querySelector('.when').textContent} ${li.querySelector('.what').textContent}`.replace(/\s/g, '')));
  const pick = async (name) => { await box.locator('li', { hasText: name }).locator('button').click(); };
  const ask = async (method, params) => {
    const { epoch, generation } = await host.api('conn');
    return host.api('call', { method, params, ref: { epoch, generation } });
  };
  const listed = async () => (await ask('corrections.read', {})).result;
  /** The counted seconds of a day, yesterday unless told, as the background has them, by app. */
  const counted = async (date = clockOf(host).yesterday) => {
    const zoneRev = (await ask('zone.get', {})).result.zoneRev;
    const report = (await ask('day.read', { date, zoneRev })).result.day.Snapshot.Unified;
    return Object.fromEntries(report.Ranking.map((u) => [u.Name, u.Seconds]));
  };
  /** By day and by night, as pictures, with every word readable. */
  const both = async (name) => {
    for (const look of ['light', 'dark']) {
      await t.turn(look);
      await readable(p, `${name}, ${look}`);
      await t.shot(`${name}-${look}`);
    }
  };
  const counts = async (want) => assert.deepEqual(await counted(), want);
  const recorded = (app, seconds) => until(async () => (await counted())[app] === seconds, `${app} recorded`);
  return { rows, shows, li, menu, act, toast, undoToast, line, lined, box, openList, changes, pick, ask, listed, counted, counts, recorded, both };
}

const ALL = ['11:00Editor40分', '10:00Chat20分', '09:00Editor等2个30分'];

scene('each change from the menu of a row, and taking it back', { host: { consentDays: 3 } }, async ({ p, host, check, ...t }) => {
  const h = hands(p, host, t), { total, go } = t;

  await check('every row has the three dots, and by them: another app, a part, away', async () => {
    await yesterday(p, host);
    await h.shows(ALL);
    assert.equal(await p.locator('.line li .dots').count(), 3);
    assert.equal(await h.line.count(), 0, 'nothing was changed yet');
    // With the keyboard: to the button after the row, open, the first item, away again.
    await p.locator('.line .it').nth(1).focus();
    await p.keyboard.press('Tab');
    assert.match(await t.focus(), /^edit:\d+$/);
    assert.match(await p.evaluate(() => document.activeElement.getAttribute('aria-label')), /^改记录：10:00–10:20 Chat$/);
    await p.keyboard.press('Enter');
    await h.li('10:00').locator('.menu:popover-open').waitFor();
    assert.deepEqual(await h.li('10:00').locator('.menu button').allInnerTexts(), ['改成别的应用', '只改一部分', '删掉']);
    assert.equal(await p.evaluate(() => document.activeElement.textContent), '改成别的应用');
    await h.both('menu');
    await p.keyboard.press('Escape');
    assert.equal(await p.locator('[popover]:popover-open').count(), 0);
    assert.match(await t.focus(), /^edit:\d+$/, 'back on the dots');
    // The row itself still leads to the page of its app.
    await p.locator('.line .it', { hasText: 'Chat' }).click();
    await p.locator('main.app').waitFor();
    await p.click('[data-act=back]');
    await h.shows(ALL);
  });

  await check('给别的应用: the others, longest used first; the time stays, is the other’s, is marked, and comes back', async () => {
    await h.act('10:00', '改成别的应用');
    await h.box.waitFor();
    assert.equal(await h.box.locator('h2').innerText(), '改成哪个应用？');
    assert.deepEqual((await h.box.locator('.found li .name').allInnerTexts()), ['Editor'], 'not the one it is already');
    await h.both('picker');
    await p.keyboard.press('Escape');
    await h.box.waitFor({ state: 'detached' });
    assert.equal((await h.listed()).corrections.length, 0, 'leaving the question changes nothing');

    await h.act('10:00', '改成别的应用');
    await h.pick('Editor');
    await h.toast('20 分钟改成了 Editor');
    await h.shows(['11:00Editor40分', '10:00Editor改过20分', '09:00Editor等2个30分']);
    await total('1小时30分');
    await h.lined(1);
    await h.counts({ Editor: EDITOR + 20 * 60, Chat: CHAT - 20 * 60 });
    assert.deepEqual(await t.texts('.rank .row :is(.name, .len)'), ['Editor', '1小时28分', 'Chat', '2分']);
    await h.both('message');
    // The focus is on the row that was changed.
    assert.match(await t.focus(), /^edit:\d+$/);
    await h.undoToast();
    await h.toast('撤销了');
    await h.shows(ALL);
    await h.lined(0);
    await h.counts({ Editor: EDITOR, Chat: CHAT });
  });

  await check('删掉: the time is gone everywhere at once, on 应用 too', async () => {
    await go('apps');
    await until(async () => (await t.text('#app li[data-exe="editor.exe"] .used')) === '1小时8分', 'the time of all');
    await go('time');
    await h.shows(ALL);
    await h.act('11:00', '删掉');
    await h.toast('删掉了 40 分钟');
    await total('50分');
    await h.shows(ALL.slice(1));
    await h.lined(1);
    await h.counts({ Editor: EDITOR - 40 * 60, Chat: CHAT });
    await go('apps');
    await until(async () => (await t.text('#app li[data-exe="editor.exe"] .used')) === '28分', 'the time without it').catch(async () => assert.equal(await t.text('#app li[data-exe="editor.exe"] .used'), '28分'));
    await go('time');
    await h.shows(ALL.slice(1));
    // The week and what it is summed up from have it too.
    await p.click('[data-by=week]');
    await t.total('50分');
    await p.click('[data-by=day]');
    await h.shows(ALL.slice(1));
  });

  await check('改过 1 处 leads to the day’s changes, the deleted ones too, each with its way back', async () => {
    await h.openList();
    assert.match(await h.box.locator('h2').innerText(), /^\d+月\d+日改过的$/);
    assert.deepEqual(await h.changes(), ['11:00–11:40删掉了Editor']);
    await h.both('list');
    await h.box.locator('.changes button').click();
    await h.box.waitFor({ state: 'detached' });
    await h.toast('撤销了');
    await h.shows(ALL);
    await total('1小时30分');
    await h.lined(0);
  });

  await check('只改一部分: two ends that do not cross or leave the row, by the keys', async () => {
    await h.act('10:00', '只改一部分');
    const editor = p.locator('.part-edit'), from = editor.locator('[data-end=from]'), to = editor.locator('[data-end=to]');
    await editor.waitFor();
    const says = async () => [await editor.locator('p span').innerText(), await editor.locator('p b').innerText()];
    assert.deepEqual(await says(), ['10:00 到 10:20', '20 分钟']);
    assert.equal(await t.focus(), 'end:from');
    for (const el of [from, to]) assert.deepEqual(await el.evaluate((e) => [e.offsetWidth, e.offsetHeight]), [16, 24], 'two handles alike');
    for (const [el, name] of [[from, '开始'], [to, '结束']]) assert.deepEqual([await el.getAttribute('role'), await el.getAttribute('aria-label')], ['slider', name]);
    await p.keyboard.press('ArrowLeft');
    assert.deepEqual(await says(), ['10:00 到 10:20', '20 分钟'], 'not out of the row');
    for (let i = 0; i < 3; i++) await p.keyboard.press('ArrowRight');
    assert.deepEqual(await says(), ['10:03 到 10:20', '17 分钟']);
    assert.equal(await from.getAttribute('aria-valuetext'), '10:03');
    await p.keyboard.press('PageUp');
    assert.deepEqual(await says(), ['10:13 到 10:20', '7 分钟']);
    await p.keyboard.press('End');
    assert.equal(await from.getAttribute('aria-valuenow'), String(20 * 60 - 1), 'a second before the other end');
    await p.keyboard.press('Home');
    await p.keyboard.press('Tab');
    assert.equal(await t.focus(), 'end:to');
    await p.keyboard.press('ArrowRight');
    assert.deepEqual(await says(), ['10:00 到 10:20', '20 分钟']);
    await p.keyboard.press('Home');
    assert.equal(await to.getAttribute('aria-valuenow'), '1', 'a second after the other end');
    await p.keyboard.press('End');
    // Keys of the page do nothing while the ends are up: the day is not turned.
    await p.locator('[data-fk="part:cancel"]').focus();
    await p.keyboard.press('ArrowLeft');
    assert.equal(await editor.count(), 1);
    await p.keyboard.press('Escape');
    await editor.waitFor({ state: 'detached' });
    assert.match(await t.focus(), /^edit:\d+$/);
  });

  await check('a part by the mouse, taken out: exactly it, and the rest of the row stays', async () => {
    await h.act('11:00', '只改一部分');
    const editor = p.locator('.part-edit'), rail = await editor.locator('.rail').boundingBox();
    const drag = async (end, share) => {
      const at = await editor.locator(`[data-end=${end}]`).boundingBox(), x = at.x + at.width / 2, y = at.y + at.height / 2;
      await p.mouse.move(x, y);
      await p.mouse.down();
      // Taken at its middle, it goes where the pointer goes by as much.
      await p.mouse.move(x + (share - (end === 'from' ? 0 : 1)) * rail.width, y, { steps: 8 });
      await p.mouse.up();
    };
    await drag('from', 0.25);
    await drag('to', 0.5);
    assert.deepEqual([await editor.locator('p span').innerText(), await editor.locator('p b').innerText()], ['11:10 到 11:20', '10 分钟']);
    // Past the other one and out of the row, they stop.
    await drag('to', -1);
    assert.equal(await editor.locator('[data-end=to]').getAttribute('aria-valuenow'), String(10 * 60 + 1));
    await drag('to', 2);
    assert.equal(await editor.locator('[data-end=to]').getAttribute('aria-valuenow'), String(40 * 60));
    await drag('to', 0.5);
    await h.both('part');
    await editor.locator('[data-fk="part:remove"]').click();
    await h.toast('删掉了 10 分钟');
    await editor.waitFor({ state: 'detached' });
    await total('1小时20分');
    // Ten minutes are longer than a pause a row goes over: two rows, both cut.
    await h.shows(['11:20Editor改过20分', '11:00Editor改过10分', ...ALL.slice(1)]);
    await h.both('mark');
    assert.deepEqual((await h.listed()).corrections.map((c) => [c.end - c.start, c.app]), [[600, '']]);
  });

  await check('a part given to another app, from the ends', async () => {
    await h.act('10:00', '只改一部分');
    await p.locator('.part-edit [data-end=to]').focus();
    for (let i = 0; i < 15; i++) await p.keyboard.press('ArrowLeft');
    await p.locator('[data-fk="part:to"]').click();
    await h.pick('Editor');
    await h.toast('5 分钟改成了 Editor');
    await p.locator('.part-edit').waitFor({ state: 'detached' });
    await total('1小时20分');
    await h.counts({ Editor: EDITOR - 5 * 60, Chat: CHAT - 5 * 60 });
    await h.lined(2);
  });

  await check('undone in any order, the first one first', async () => {
    await h.openList();
    assert.deepEqual(await h.changes(), ['11:10–11:20删掉了Editor', '10:00–10:05改成Editor']);
    await h.box.locator('.changes button').first().click();
    await h.box.locator('.said', { hasText: '撤销了' }).waitFor();
    assert.deepEqual(await h.changes(), ['10:00–10:05改成Editor']);
    await until(async () => /^undo:/.test(await t.focus()), 'the focus stays in the list');
    await total('1小时30分');
    await h.box.locator('.changes button').click();
    await h.box.waitFor({ state: 'detached' });
    await h.shows(ALL);
    await h.counts({ Editor: EDITOR, Chat: CHAT });
  });

  await check('a day with all of its time taken out keeps the line that leads back', async () => {
    for (const [time, n] of [['11:00', 1], ['10:00', 2], ['09:00', 3]]) {
      await h.act(time, '删掉');
      await h.lined(n);
    }
    await total('没有记录');
    await h.shows([]);
    assert.equal(await p.locator('.line h2').innerText(), '时间轴');
    assert.equal(await p.locator('.rank').count(), 0);
    await h.both('all-gone');
    await h.openList();
    for (let n = 3; n; n--) {
      await until(async () => (await h.changes()).length === n, `${n} left`);
      await h.box.locator('.changes button').last().click();
    }
    await h.box.waitFor({ state: 'detached' });
    await h.shows(ALL);
    await total('1小时30分');
  });

  await check('under a picked category a row holds only what is shown, and only that is changed, as one', async () => {
    await p.click('[data-cat=Work]');
    await h.shows(['11:00Editor40分', '09:00Editor28分']);
    await h.act('09:00', '删掉');
    await h.toast('删掉了 28 分钟');
    await h.shows(['11:00Editor40分']);
    // The two minutes of Chat between them were not on the row, and stay.
    await h.counts({ Editor: 40 * 60, Chat: CHAT });
    await h.lined(1);
    const made = (await h.listed()).corrections;
    assert.deepEqual([made.length, new Set(made.map((c) => c.made)).size], [2, 1]);
    await h.openList();
    assert.deepEqual(await h.changes(), ['09:00–09:302段删掉了Editor']);
    await h.both('list-together');
    await h.box.locator('.changes button').click();
    await h.box.waitFor({ state: 'detached' });
    await h.shows(['11:00Editor40分', '09:00Editor28分']);
    assert.equal((await h.listed()).corrections.length, 0, 'both at once');
    await h.act('09:00', '删掉');
    await h.toast('删掉了 28 分钟');
    await h.undoToast();
    await h.toast('撤销了');
    assert.equal((await h.listed()).corrections.length, 0, 'from the message too');
    await p.click('[data-cat=Work]');
    await h.shows(ALL);
  });

  await check('at dusk: the menu, the ends, the message, the mark and the list read too', async () => {
    await go('settings');
    await p.click('[data-fk="look:dusk"]');
    await go('time');
    await h.shows(ALL);
    const dusk = async (name) => { await readable(p, `${name}, dusk`); await t.shot(`${name}-dusk`); };
    await h.menu('10:00');
    await dusk('menu');
    await p.keyboard.press('Escape');
    await h.act('11:00', '只改一部分');
    for (let i = 0; i < 10; i++) await p.keyboard.press('ArrowRight');
    await dusk('part');
    await p.locator('[data-fk="part:remove"]').click();
    await h.toast('删掉了 30 分钟');
    await h.shows(['11:00Editor改过10分', ...ALL.slice(1)]);
    await dusk('message');
    await h.openList();
    await dusk('list');
    await h.box.locator('.changes button').click();
    await h.shows(ALL);
    await go('settings');
    await p.click('[data-fk="look:sky"]');
    await go('time');
    await h.shows(ALL);
  });

  await check('narrow and low windows, and no motion: all of it in reach', async () => {
    await p.emulateMedia({ reducedMotion: 'reduce' });
    for (const [width, height] of [[390, 720], [720, 720], [720, 560]]) {
      await t.size(width, height);
      await noOverflow(p);
      await h.act('09:00', '只改一部分');
      const editor = p.locator('.part-edit');
      await editor.waitFor();
      await noOverflow(p);
      const at = await editor.boundingBox();
      assert.ok(at.y >= 0 && at.y + at.height <= height, `the editor is on the screen at ${width}×${height}: ${at.y}..${at.y + at.height}`);
      await t.shot(`part-${width}x${height}`);
      await p.keyboard.press('Escape');
      await h.menu('09:00');
      const items = await h.li('09:00').locator('.menu').boundingBox();
      assert.ok(items.x >= 0 && items.x + items.width <= width && items.y >= 0 && items.y + items.height <= height, `the menu is on the screen at ${width}×${height}`);
      await p.keyboard.press('Escape');
      await h.act('10:00', '改成别的应用');
      await h.box.waitFor();
      const dialog = await h.box.boundingBox();
      assert.ok(dialog.y >= 0 && dialog.y + dialog.height <= height, 'the question fits');
      await p.keyboard.press('Escape');
    }
    await t.size(390, 720);
    await h.act('09:00', '删掉');
    await h.lined(1);
    await h.openList();
    await noOverflow(p);
    await t.shot('list-390');
    await h.box.locator('.changes button').click();
    await h.shows(ALL);
    await t.size(1280, 860);
    await p.emulateMedia({ reducedMotion: null });
  });
});

scene('while new time comes in, and when the change is not made', { host: { consentDays: 3 } }, async ({ p, host, check, ...t }) => {
  const h = hands(p, host, t), { total } = t;

  await check('an open menu and open ends stay as they are, and stand for what they did', async () => {
    await yesterday(p, host);
    await h.shows(ALL);
    await h.menu('11:00');
    const menu = await h.li('11:00').locator('.menu').elementHandle(), row = await h.li('11:00').elementHandle();
    const { at } = clockOf(host);
    await fed(host, 'Chat', at('12:00'), 600);
    await fed(host, 'Private', at('12:10'), 30);
    await h.recorded('Chat', CHAT + 600);
    await p.waitForTimeout(600);
    assert.ok(await menu.evaluate((e) => e.matches(':popover-open')) && await row.evaluate((e) => e.isConnected), 'nothing moved');
    await p.keyboard.press('Escape');
    await h.shows(['12:00Chat10分', ...ALL]);

    await h.act('10:00', '只改一部分');
    const editor = await p.locator('.part-edit').elementHandle();
    await p.keyboard.press('ArrowRight');
    await fed(host, 'Chat', at('12:20'), 600);
    await fed(host, 'Private', at('12:30'), 30);
    await h.recorded('Chat', CHAT + 1200);
    await p.waitForTimeout(600);
    assert.ok(await editor.evaluate((e) => e.isConnected), 'the ends stand');
    assert.deepEqual([await p.locator('.part-edit p span').innerText(), await t.focus()], ['10:01 到 10:20', 'end:from']);
    await p.locator('[data-fk="part:remove"]').click();
    await h.toast('删掉了 19 分钟');
    await h.shows(['12:20Chat10分', '12:00Chat10分', '11:00Editor40分', '10:00Chat改过1分', '09:00Editor等2个30分']);
    await total('1小时31分');
    await h.undoToast();
    await h.toast('撤销了');
    await total('1小时50分');
  });

  await check('changed by another window meanwhile: nothing is done, and what holds is read and said', async () => {
    const elsewhere = async (from, to) => {
      const { rev } = await h.listed(), { at } = clockOf(host);
      const { error } = await h.ask('corrections.update', { rev, add: { start: at(from), end: at(to) } });
      assert.equal(error, null);
    };
    await h.menu('11:00');
    await elsewhere('10:00', '10:20');
    await h.li('11:00').locator('.menu button', { hasText: '删掉' }).click();
    await h.toast('记录刚刚变了，没改成');
    await total('1小时30分');
    await h.lined(1);
    assert.equal((await h.listed()).corrections.length, 1);
    // The next one, on what was read anew, goes through.
    await h.act('11:00', '删掉');
    await h.toast('删掉了 40 分钟');
    await total('50分');

    // The message's way back still undoes its own change after another one.
    await t.keepOffers();
    await h.act('12:00', '删掉');
    await h.toast('删掉了 10 分钟');
    await elsewhere('09:00', '09:05');
    await total('35分');
    await h.undoToast();
    await h.toast('撤销了');
    await total('45分');

    // In the list, too: what was undone elsewhere is gone from it.
    await h.openList();
    await until(async () => (await h.changes()).length === 3, 'three');
    const { rev, corrections } = await h.listed();
    await h.ask('corrections.update', { rev, undo: corrections[0].id });
    await h.box.locator('.changes li', { hasText: '10:00–10:20' }).locator('button').click();
    await h.box.locator('.said', { hasText: '记录刚刚变了' }).waitFor();
    assert.deepEqual(await h.changes(), ['11:00–11:40删掉了Editor', '09:00–09:05删掉了Editor']);
    await p.keyboard.press('Escape');
  });

  await check('after a new connection the list is read again, and nothing open is left standing', async () => {
    const reads = () => t.calls('corrections.read');
    for (const open of [() => h.act('12:00', '只改一部分'), () => h.line.click(), () => h.act('12:00', '改成别的应用')]) {
      await open();
      await p.locator('.part-edit, dialog[open]').waitFor();
      const before = reads(), old = await t.drop();
      await until(async () => (await host.api('conn')).generation > old.generation && reads() > before, 'read again');
      await p.locator('main.time .it').first().waitFor();
      await until(async () => (await p.locator('.part-edit, dialog').count()) === 0, 'put away');
    }
    // Where the address leads is still yesterday.
    await h.lined(2);
    await h.openList();
    await h.box.locator('.changes button').first().click();
    await h.box.locator('.said', { hasText: '撤销了' }).waitFor();
    await p.keyboard.press('Escape');
    await h.lined(1);
  });

  await check('a restore brings the list of that time; a way back that is from before says so', async () => {
    const mine = mkdtempSync(join(tmpdir(), 'ohmytai-e2e-mine-')), file = join(mine, 'edits.otbak');
    try {
      const job = async (method, params) => {
        const { epoch, generation } = await host.api('conn');
        return method === 'data.restore' ? h.ask(method, params) : host.api('data', { method, ref: { epoch, generation } });
      };
      const settled = () => until(async () => { const s = (await h.ask('data.status', {})).result; return s && !['running', 'busy'].includes(s.state) && s; }, 'the job is done', 15000);
      await host.api('choose', file);
      await job('data.backup');
      await settled();
      await t.keepOffers();
      await h.act('12:00', '删掉');
      await h.toast('删掉了 10 分钟');
      const storeGen = (await host.status()).storeGen;
      await host.api('choose', file);
      await job('data.inspect');
      const { token } = await until(async () => { const s = (await h.ask('data.status', {})).result; return s?.token && s; }, 'looked into', 15000);
      await job('data.restore', { token });
      await until(async () => (await host.status()).storeGen > storeGen, 'restored', 15000);
      await host.phase('recording');
      await h.lined(1);
      await h.shows(['12:20Chat10分', '12:00Chat10分', '11:00Editor40分', '10:00Chat20分', '09:05Editor等2个改过25分']);
      await h.undoToast();
      await h.toast('记录刚刚变了，没撤销成');
      assert.equal((await h.listed()).corrections.length, 1);
    } finally { rmSync(mine, { recursive: true, force: true }); }
  });

  await check('today, while it is being recorded: as far as the row goes, and what comes after is untouched', async () => {
    const { today: start } = clockOf(host), today = new Date((start + host.zone.off) * 1000).toISOString().slice(0, 10);
    await p.locator('[data-fk=now]').click();
    await host.feed('Editor', 600, 0);
    await host.feed('Private', 30);
    await until(async () => (await h.rows()).length === 1 && /Editor10分|Editor(9|10)分/.test((await h.rows())[0]), 'the running row');
    const before = Math.floor(Date.now() / 1000);
    await h.act((await p.locator('.line time').first().innerText()), '删掉');
    await h.toast('删掉了');
    const { corrections } = await h.listed(), made = corrections.at(-1);
    assert.ok(made.end <= made.made && made.made >= before, 'not beyond the present');
    await until(async () => (await h.rows()).length === 0, 'gone');
    assert.deepEqual(await h.counted(today), {});
    // Later time: after what was taken out, and written once more has come after it.
    await p.waitForTimeout(35000);
    await host.feed('Editor', 10, 22);
    await host.feed('Private', 20, 0);
    await until(async () => (await h.counted(today)).Editor >= 9, 'what came after is counted');
    assert.ok((await h.counted(today)).Editor <= 13, 'and no more than that');
    assert.equal((await h.listed()).corrections.at(-1).end, made.end);
  });
});

const DAMAGED = 'not a list';
for (const [state, content, words] of [
  ['newer', '{"version":99,"corrections":[]}', '改过的记录是新版本存的，先按原来的算，也改不了。'],
  ['reset', DAMAGED, '改过的记录读不出来，时间按原来的算。原来的文件改了名，还留着。'],
]) {
  scene(`a corrections file that is ${state}`, { host: { consentDays: 3, files: { 'corrections.json': content } } }, async ({ p, host, check, ...t }) => {
    const h = hands(p, host, t);
    await check('told once; where nothing can be written, nothing is offered', async () => {
      await t.banner('corrections').waitFor();
      assert.equal(await t.banner('corrections').locator('span').innerText(), words);
      await yesterday(p, host);
      assert.equal(await p.locator('.line li .dots').count(), state === 'newer' ? 0 : 3);
      await h.both(`banner-${state}`);
      await t.banner('corrections').locator('[data-dismiss]').click();
      await t.banner('corrections').waitFor({ state: 'detached' });
      assert.equal(await p.locator('.line li .dots').count(), state === 'newer' ? 0 : 3);
      await p.reload();
      await p.locator('main.time .it').first().waitFor();
      assert.equal(await t.banner('corrections').count(), 0);
    });
  });
}

const full = JSON.stringify({ version: 1, corrections: Array.from({ length: 10000 }, (_, i) => ({ id: i + 1, start: 1000 + i * 2, end: 1001 + i * 2, made: 2000000 })) });
scene('as many corrections as there can be', { host: { consentDays: 3, files: { 'corrections.json': full } } }, async ({ p, host, check, ...t }) => {
  const h = hands(p, host, t);
  await check('one more is refused and said so', async () => {
    await yesterday(p, host);
    await h.act('11:00', '删掉');
    await h.toast('最多改 10000 处，先撤销几处');
    await h.shows(ALL);
    await t.total('1小时30分');
  });
});

scene('a past day whose new read failed', { host: { consentDays: 3 } }, async ({ p, host, check, ...t }) => {
  const h = hands(p, host, t), { total } = t;

  await check('the change it refuses has it read again, and the next try is made', async () => {
    await yesterday(p, host);
    await h.shows(ALL);
    await p.evaluate(() => {
      window.failed = 0;
      // Every answer of a day, until told otherwise: the gate forgets what it spoils once, this one stays.
      const fail = (answer) => { answer.result = null; answer.error = { code: 'internal' }; window.failed++; };
      window.gate.spoil = new Proxy({ 'day.read': fail }, { deleteProperty: () => true });
    });
    const { rev } = await h.listed(), { at } = clockOf(host);
    assert.equal((await h.ask('corrections.update', { rev, add: { start: at('10:00'), end: at('10:02') } })).error, null);
    await until(() => p.evaluate(() => window.failed > 0), 'a read that failed');
    await p.waitForTimeout(800);
    await p.evaluate(() => { window.gate.spoil = {}; });
    await h.shows(ALL);
    await h.act('11:00', '删掉');
    await h.toast('记录刚刚变了，没改成');
    // Nothing else reads a past day again: the refusal did.
    await h.shows([ALL[0], '10:02Chat改过18分', ALL[2]]);
    await h.act('11:00', '删掉');
    await h.toast('删掉了 40 分钟');
    await total('48分');
  });
});

scene('time deleted from inside a row stays deleted when the row is given to another app', { host: { consentDays: 3 } }, async ({ p, host, check, ...t }) => {
  const h = hands(p, host, t), { total } = t;
  let deleted;

  await check('09:02–09:06 out of the 09:00 row, then the whole row to Chat: 26 minutes move, and no more', async () => {
    await yesterday(p, host);
    await h.act('09:00', '只改一部分');
    await p.locator('[data-end=from]').focus();
    for (let i = 0; i < 2; i++) await p.keyboard.press('ArrowRight');
    await p.locator('[data-end=to]').focus();
    for (let i = 30; i > 6; i--) await p.keyboard.press('ArrowLeft');
    await p.locator('[data-fk="part:remove"]').click();
    await h.toast('删掉了 4 分钟');
    await h.shows([...ALL.slice(0, 2), '09:00Editor等2个改过26分']);
    await total('1小时26分');
    deleted = await h.counted();

    await h.act('09:00', '改成别的应用');
    await h.pick('Chat');
    await h.toast('26 分钟改成了 Chat');
    await h.shows([...ALL.slice(0, 2), '09:00Chat改过26分']);
    await total('1小时26分');
    await h.lined(2);
    const now = await h.counted(), sum = (c) => Object.values(c).reduce((a, b) => a + b, 0);
    assert.equal(sum(now), sum(deleted), 'nothing that was deleted came back');
    await h.undoToast();
    await h.toast('撤销了');
    await h.counts(deleted);
  });
});

/** Hours of switching between three apps, two days ago; the same every run. */
let seed = 11;
const random = () => (seed = (seed * 48271) % 2147483647) / 2147483647;
const int = (a, b) => a + Math.floor(random() * (b - a + 1));
const history = [];
for (let ago = 2 * DAY, i = 0; i < 90; i++) {
  const seconds = random() < 0.6 ? int(1, 90) : int(90, 500), app = ['Editor', 'Chat', 'Mail'][int(0, 2)];
  if (random() > 0.1) history.push({ app, category: app === 'Chat' ? 'entertainment' : 'work', ago, seconds });
  ago -= seconds;
}

scene('chains of changes made as the rows make them, over the real background', { host: { consentDays: 3, history } }, async ({ p, host, check, ...t }) => {
  const h = hands(p, host, t);
  const zoneRev = (await h.ask('zone.get', {})).result.zoneRev;
  const dateOf = (t) => new Date((t + host.zone.off) * 1000).toISOString().slice(0, 10);
  const first = Math.floor(Date.now() / 1000) - history[0].ago;
  const dates = [...new Set([-3600, 0, 3600, 7 * 3600].map((d) => dateOf(first + d)))];
  /** The days as the page holds them, and every counted second of them. */
  const read = async () => {
    const days = [], seconds = new Map();
    for (const date of dates) {
      const answer = (await h.ask('day.read', { date, zoneRev })).result;
      const day = buildDay(parseSnapshot(answer.day, date, { v2: true }), Math.floor(Date.now() / 1000));
      day.snapshot.corrections = { rev: 0, taken: takenParts(answer.corrected) };
      for (const x of day.snapshot.timeline) for (let s = x.start.t; s < x.end.t; s++) seconds.set(s, x.own.app.name);
      days.push(day);
    }
    return { days, seconds };
  };
  const differing = (a, b) => [...new Set([...a.keys(), ...b.keys()])].filter((s) => a.get(s) !== b.get(s)).length;
  const update = async (patch) => {
    const answer = await h.ask('corrections.update', { rev: (await h.listed()).rev, ...patch });
    assert.ok(answer.result, JSON.stringify(answer));
    return answer.result;
  };

  await check('forty changes: each alters exactly the seconds its row showed; undone in any order, all is as it was', async () => {
    const start = await read(), made = [];
    // Records that were only imported have no row: the name they are stored under is their key.
    const apps = [...new Set(start.seconds.values())];
    assert.ok(start.seconds.size > 3600 && apps.length === 3, `${start.seconds.size} seconds of ${apps}`);
    let now = start;
    for (let i = 0; made.length < 40 && i < 80; i++) {
      const withRows = now.days.filter((d) => d.snapshot.timeline.length);
      if (!withRows.length) break;
      const day = withRows[int(0, withRows.length - 1)], own = day.snapshot.timeline, rows = stretches(own), row = rows[int(0, rows.length - 1)];
      let uses = usesOf(own, row).map((x) => [x.start.t, x.end.t]);
      if (random() < 0.6) {
        const from = uses[0][0], to = uses.at(-1)[1], a = int(from, to - 1);
        uses = clip(uses, a, Math.min(to, a + int(1, 280)));
        if (!uses.length) continue;
      }
      const app = random() < 0.5 ? '' : apps[int(0, 2)];
      const [[from, to], ...more] = pieces(day, uses);
      const want = new Map(now.seconds);
      for (const [a, b] of uses) for (let s = a; s < b; s++) if (app) want.set(s, app); else want.delete(s);
      // Given to the app all of it already is, a change shows nothing.
      const r = await update({ add: { start: from, end: to, ...(app ? { app } : {}), ...(more.length ? { more: more.map(([start, end]) => ({ start, end })) } : {}) } });
      made.push([r.id, ...(r.more ?? [])]);
      now = await read();
      assert.equal(differing(want, now.seconds), 0, `change ${made.length}: ${secondsIn(uses)} seconds to ${app || 'nothing'}`);
    }
    assert.equal(made.length, 40);
    while (made.length) {
      const [[id, ...more]] = made.splice(int(0, made.length - 1), 1);
      await update({ undo: id, ...(more.length ? { undoMore: more } : {}) });
    }
    assert.equal(differing(start.seconds, (await read()).seconds), 0, 'as it was');
  });
});

await run();
