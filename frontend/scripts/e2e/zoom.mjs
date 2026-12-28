// Zooming into a day: a drag or the keys pick a stretch, only that is counted,
// and every way back leads to the whole day. Looked at on Friday,
// 25 December 2026 at 16:00.
import { host, move, past, still } from './host.mjs';
import { assert, check, focusKey, shot, view } from './lab.mjs';

/** Made to be added up in the head. */
const DAY = ['09:00-09:40 Editor work', '09:42-09:50 Editor work', '09:50-09:51 Chat communication', '09:51-10:30 Browser study docs.example.com', '10:45-11:00 Chat communication', '11:00-12:00 Editor work', '15:30-16:00 Player entertainment'];
const DAYS = { '2026-12-24': ['14:00-15:00 Editor work'], '2026-12-25': DAY };
const day = (options = {}, look = {}) => past(options.hash ?? '', { days: DAYS, ...options.data }, look);

/** Where on the screen the chart reads `wall` (hours), by its own axis. */
const spot = (p, hours, up = 0.5) => p.evaluate(([wall, up]) => {
  const chart = document.querySelector('.hours[data-axis]'), box = chart.querySelector('[data-plot]').getBoundingClientRect();
  const pieces = chart.dataset.axis.split(',').map((x) => x.split('-').map(Number)), whole = pieces.reduce((n, [a, b]) => n + b - a, 0);
  let before = 0;
  for (const [a, b] of pieces) { if (wall <= b) { before += wall - a; break; } before += b - a; }
  return [box.left + (box.width * before) / whole, box.top + box.height * up];
}, [hours * 3600, up]);
async function drag(p, from, to, up) {
  const a = await spot(p, from, up), b = await spot(p, to, up);
  await p.mouse.move(...a);
  await p.mouse.down();
  await p.mouse.move(...b, { steps: 6 });
  await p.mouse.up();
  if (await p.evaluate(() => typeof z !== 'undefined')) await still(p);
}
const chip = (p) => p.evaluate(() => document.querySelector('.rank .only')?.textContent ?? null);
const pieces = (p) => p.locator('.pieces .piece').evaluateAll((xs) => xs.map((x) => x.getAttribute('aria-label').replace(/\s/g, '')));
const entries = (p) => p.evaluate(() => navigation.entries().length);
/** The history settles a moment after it is asked to go back. */
const whole = (p) => p.locator('.hours.zoomed').waitFor({ state: 'detached' });

check('a drag picks a stretch: its pieces, and only what lies in it is counted', async () => {
  const p = await day();
  const head = (await view(p)).head, had = await entries(p);
  const a = await spot(p, 9), b = await spot(p, 11);
  await p.mouse.move(...a);
  await p.mouse.down();
  await p.mouse.move(...b, { steps: 6 });
  assert.equal(await p.locator('.sel b').innerText(), '09:00 到 11:00');
  await shot(p, 'zoom-drag.png');
  await p.mouse.up();
  await still(p);
  // 40 + 8 and 1 and 39 minutes, then 15 from a quarter to eleven.
  assert.equal(await chip(p), '09:00到11:00 · 1 小时 43 分看全天');
  assert.deepEqual(await pieces(p), ['09:00–09:5048分钟，Editor工作', '09:50–09:511分钟，Chat沟通', '09:51–10:3039分钟，Browser学习', '10:45–11:0015分钟，Chat沟通']);
  const v = await view(p);
  assert.equal(v.head, head, 'the total stays the day’s');
  assert.deepEqual(v.rows, ['Editor48分', 'Browser39分', 'Chat16分']);
  assert.equal(v.line.length, 3, v.line.join(' | '));
  assert.ok(v.cats.join().includes('工作47%'), v.cats.join());
  assert.equal(await entries(p), had + 1, 'one entry holds the zoom');
  await shot(p, 'zoom-day.png');
  // A picked category stands out among the pieces and is all the lists count; the stretch stays.
  await p.click('[data-cat="Study"]');
  assert.equal(await p.locator('.piece.dulled').count(), 3);
  assert.deepEqual((await view(p)).rows, ['Browser39分']);
  assert.equal(await chip(p), '09:00到11:00 · 39 分钟看全天');
  await p.click('[data-cat=""]');
  // Esc closes a dialog first.
  await p.keyboard.press('5');
  await p.locator('dialog[open]').waitFor();
  await p.keyboard.press('Escape');
  await p.locator('dialog').waitFor({ state: 'detached' });
  assert.equal(await chip(p), '09:00到11:00 · 1 小时 43 分看全天');
  // Further in, to no less than five minutes; still one entry.
  await drag(p, 9.8, 9.9);
  assert.equal(await chip(p), '09:48到09:54 · 6 分钟看全天');
  await drag(p, 9.82, 9.83);
  assert.match(await chip(p), /^(\d\d:\d\d)到(\d\d:\d\d) · 5 分钟看全天$/);
  assert.equal(await entries(p), had + 1);
  await p.click('[data-fk=whole]');
  await whole(p);
  assert.equal(await chip(p), null);
  assert.equal((await view(p)).hour, null);
  assert.equal(await focusKey(p), 'chart');
});

check('Esc and the way back in history leave the zoom; so does another day, and no step of back is wasted', async () => {
  const p = await day({ hash: '#/day/2026-12-24' });
  await p.click('[data-fk="by:week"]');
  await p.click('[data-fk="bar:2026-12-25"]');
  await still(p);
  // Now one step over the week.
  await drag(p, 9, 11);
  await p.keyboard.press('Escape');
  await whole(p);
  assert.equal(await chip(p), null);
  await drag(p, 9, 11);
  await p.goBack();
  await whole(p);
  assert.equal(await p.evaluate(() => location.hash), '');
  await p.goForward();
  await p.locator('.hours.zoomed').waitFor();
  assert.equal(await chip(p), '09:00到11:00 · 1 小时 43 分看全天');
  // Another day: whole, and one step back leads to the week.
  await p.click('[data-fk=prev]');
  await whole(p);
  await p.waitForFunction(() => location.hash === '#/day/2026-12-24');
  assert.equal(await chip(p), null);
  await p.goBack();
  await p.waitForFunction(() => location.hash === '#/week/2026-12-24');
  // Another period too.
  await p.click('[data-fk="bar:2026-12-25"]');
  await still(p);
  await drag(p, 9, 11);
  await p.keyboard.press('3');
  await p.waitForFunction(() => location.hash.startsWith('#/month') && !document.querySelector('.hours.zoomed'));
  await p.goBack();
  await p.waitForFunction(() => location.hash === '#/week/2026-12-24');
});

check('a click picks the hour as before, also from a hand that moves a little', async () => {
  const p = await day();
  const a = await spot(p, 9.5, 0.7);
  await p.mouse.move(...a);
  await p.mouse.down();
  await p.mouse.move(a[0] + 4, a[1] + 2);
  await p.mouse.up();
  await still(p);
  assert.equal(await p.locator('.hours.zoomed').count(), 0);
  assert.equal((await view(p)).hour, '9点');
  assert.equal(await p.locator('.bar.dulled').count() > 0, true);
  // A drag from a column zooms and does not pick its hour as well.
  await drag(p, 9.5, 11.5, 0.7);
  assert.equal(await chip(p), '09:30到11:30 · 1 小时 43 分看全天');
  await p.keyboard.press('Escape');
  await whole(p);
  assert.equal(await chip(p), null);
});

check('the keys of the chart zoom around the middle or the picked hour, and move what is zoomed', async () => {
  const p = await day({ hash: '#/day' });
  await p.locator('.hours[data-axis]').focus();
  // Six to midnight, then half of it each time.
  await p.keyboard.press('+');
  assert.match(await chip(p), /^10:30到19:30/);
  await p.keyboard.press('=');
  assert.match(await chip(p), /^12:45到17:15/);
  await p.keyboard.press('ArrowLeft');
  assert.match(await chip(p), /^11:37到16:07|^11:38到16:08/);
  await p.keyboard.press('ArrowRight');
  assert.match(await chip(p), /^12:45到17:15/);
  assert.equal(await p.evaluate(() => location.hash), '', 'the day is not turned');
  assert.equal(await focusKey(p), 'chart');
  await p.keyboard.press('-');
  assert.match(await chip(p), /^10:30到19:30/);
  await p.keyboard.press('-');
  await whole(p);
  // From a piece the arrows move along too.
  await p.keyboard.press('+');
  await p.locator('.piece').last().focus();
  await p.keyboard.press('ArrowLeft');
  assert.match(await chip(p), /^08:15到17:15/);
  await p.keyboard.press('Escape');
  await whole(p);
  // Around a picked hour.
  await p.click('[data-fk="bar:9"]');
  await p.keyboard.press('+');
  assert.match(await chip(p), /^06:00到15:00/);
  await p.keyboard.press('+');
  await p.keyboard.press('+');
  assert.match(await chip(p), /^09:23到11:38|^09:22到11:37/);
  // With Ctrl they are the browser's.
  const is = await chip(p);
  await p.keyboard.press('Control+=');
  await p.keyboard.press('Control+-');
  assert.equal(await chip(p), is);
  // Unzoomed, the arrows turn the day as everywhere.
  await p.keyboard.press('Escape');
  await whole(p);
  await p.keyboard.press('ArrowLeft');
  await p.waitForFunction(() => location.hash === '#/day/2026-12-24');
});

check('a block leads to its app; back returns to the zoom; the app’s page zooms likewise', async () => {
  const p = await day();
  await drag(p, 9, 11);
  await p.locator('.pieces .piece', { hasText: 'Editor' }).click();
  await p.locator('main.app').waitFor();
  assert.equal(await p.locator('.hours.zoomed').count(), 0);
  await p.goBack();
  await p.locator('.hours.zoomed').waitFor();
  assert.equal(await chip(p), '09:00到11:00 · 1 小时 43 分看全天');
  await p.locator('.pieces .piece', { hasText: 'Editor' }).click();
  await p.click('[data-fk="by:day"]');
  await still(p);
  await drag(p, 9, 11);
  assert.equal(await chip(p), '09:00到11:00 · 48 分钟看全天');
  assert.deepEqual(await pieces(p), ['09:00–09:5048分钟，Editor工作']);
  assert.equal(await p.locator('button.piece').count(), 0, 'there is nowhere to go from here');
  await drag(p, 10, 10.5);
  assert.equal(await chip(p), '10:00到10:30 · 没用过看全天');
  await p.keyboard.press('Escape');
  await whole(p);
  assert.equal(await p.locator('main.app').count(), 1, 'Esc leaves the zoom before the page');
});

check('new data keeps the stretch, and a stretch that runs past now fills as it goes', async () => {
  const p = await day();
  await drag(p, 15, 17);
  assert.equal(await chip(p), '15:00到17:00 · 30 分钟看全天');
  await move(p, { iso: '2026-12-25T16:20:00+08:00', days: { '2026-12-25': [...DAY, '16:00-16:20 Player entertainment'] } });
  await p.waitForFunction(() => document.querySelector('.rank .only').textContent.includes('50 分钟'));
  assert.equal(await chip(p), '15:00到17:00 · 50 分钟看全天');
  assert.deepEqual(await pieces(p), ['15:30–16:2050分钟，Player娱乐']);
  // Held while the button is down, it is shown when it is let go.
  const a = await spot(p, 15.5);
  await p.mouse.move(...a);
  await p.mouse.down();
  await p.mouse.move(a[0] + 80, a[1], { steps: 3 });
  await p.evaluate(() => window.refresh());
  await p.waitForTimeout(400);
  assert.equal(await p.locator('.sel').count(), 1);
  await p.keyboard.press('Escape');
  await p.mouse.up();
  assert.equal(await p.locator('.sel').count(), 0);
  assert.equal(await chip(p), '15:00到17:00 · 50 分钟看全天', 'Esc only let go of the stretch');
  // At midnight today is another day.
  await move(p, { iso: '2026-12-26T00:00:10+08:00' });
  await whole(p);
  assert.equal(await chip(p), null);
});

check('the word about dragging is said once', async () => {
  const p = await day();
  const hint = () => p.evaluate(() => { const x = document.querySelector('.hint'); return x.classList.contains('show') ? x.textContent : null; });
  assert.equal(await hint(), null);
  await p.mouse.move(...await spot(p, 9.5));
  assert.equal(await hint(), '按住拖一段可以放大');
  await shot(p, 'zoom-hint.png');
  await p.mouse.down();
  await p.mouse.up();
  assert.equal(await hint(), null);
  await p.click('[data-fk="by:week"]');
  await p.click('[data-fk="by:day"]');
  await still(p);
  await p.mouse.move(...await spot(p, 11));
  assert.equal(await hint(), null);
});

check('on the night the clocks go back, a stretch holds the hour twice and adds up to the second', async () => {
  // Three hours of work from half past midnight, which the clock reads as 00:30 to 02:30.
  const p = await host('v2', { zone: 'America/New_York', wall: '2026-11-01T20:00:00' }, { reducedMotion: 'reduce' });
  await p.locator('.hours[data-axis]').waitFor();
  await drag(p, 1, 2.5);
  const spans = await p.locator('.hours.zoomed').getAttribute('data-axis');
  assert.equal(spans, '3600-7200,3600-9000', 'the hour from one twice, then half past two');
  assert.equal(await chip(p), '01:00到02:30 · 2 小时 30 分看全天');
  assert.deepEqual(await pieces(p), ['01:00UTC−4–02:30UTC−52小时30分，InkbirdLab工作']);
  assert.deepEqual(await p.locator('.zoomed > .tick').allInnerTexts(), ['01:00', '01:30', '01:00', '01:30', '02:00', '02:30']);
  await shot(p, 'zoom-clocks-back.png');
});

check('the zoom moves in a fifth of a second, and not where less motion is asked for', async () => {
  for (const reducedMotion of ['no-preference', 'reduce']) {
    const p = await day({}, { reducedMotion });
    await p.waitForFunction(() => !document.getAnimations().length);
    await p.locator('.hours[data-axis]').focus();
    const moved = () => p.evaluate(() => document.getAnimations().filter((a) => a.effect?.target?.matches('.pieces')).map((a) => [a.effect.getTiming().duration, a.effect.getKeyframes()[0].transform]));
    await p.keyboard.press('+');
    const first = await moved();
    if (reducedMotion === 'reduce') assert.deepEqual(first, []);
    // Six to midnight, of which the middle half: a quarter in, half as wide.
    else assert.deepEqual(first, [[200, 'translateX(25%) scaleX(0.5)']]);
    if (reducedMotion === 'no-preference') {
      await p.waitForTimeout(260);
      await p.evaluate(() => window.refresh());
      assert.deepEqual(await moved(), [], 'newer data never moves');
    }
  }
});

const nav = (p) => p.evaluate(() => navigation.currentEntry.index);
/** Real input that waits behind a busy page, in the order given: what a person gets who does not wait for a slow machine. */
async function queued(p, ...inputs) {
  const cdp = await p.context().newCDPSession(p);
  const key = ([key, code, vk, text]) => [{ type: text ? 'keyDown' : 'rawKeyDown', key, code, windowsVirtualKeyCode: vk, ...(text ? { text } : {}) }, { type: 'keyUp', key, code, windowsVirtualKeyCode: vk }].map((e) => ['Input.dispatchKeyEvent', e]);
  const click = ([x, y]) => ['mousePressed', 'mouseReleased'].map((type) => ['Input.dispatchMouseEvent', { type, x, y, button: 'left', clickCount: 1 }]);
  const busy = p.evaluate(() => { const end = performance.now() + 300; while (performance.now() < end); });
  await new Promise((r) => setTimeout(r, 50));
  await Promise.all([busy, ...inputs.flatMap((x) => (x.length === 2 ? click(x) : key(x))).map(([method, params]) => cdp.send(method, params))]);
  await cdp.detach();
}
const ESC = ['Escape', 'Escape', 27], PLUS = ['+', 'Equal', 187, '+'];
const middle = async (p, sel) => { const b = await p.locator(sel).first().boundingBox(); return [b.x + b.width / 2, b.y + b.height / 2]; };

check('what is done before the step out of a zoom has arrived waits for it: nothing is lost and history stays whole', async () => {
  const p = await day({ hash: '#/day/2026-12-24' });
  await p.click('[data-fk="by:week"]');
  await p.click('[data-fk="bar:2026-12-25"]');
  await still(p);
  const had = await nav(p), row = await middle(p, '.rank .row');
  // Esc and then +: the new zoom is one entry over the whole day, not written on it.
  await drag(p, 9, 11);
  await queued(p, ESC, PLUS);
  await p.waitForFunction((n) => navigation.currentEntry.index === n && document.querySelector('.hours.zoomed'), had + 1);
  await p.goBack();
  await whole(p);
  assert.equal(await nav(p), had);
  assert.equal(await p.evaluate(() => location.hash), '');
  // 看全天 and then a row: the app's page, and back leads to the whole day.
  await drag(p, 9, 11);
  // The click right after a drag is queued too: the drag may swallow its own click and no other.
  await queued(p, await middle(p, '[data-fk=whole]'), row);
  await p.locator('main.app').waitFor();
  assert.equal(await nav(p), had + 1);
  await p.goBack();
  await p.locator('main.time').waitFor();
  await whole(p);
  assert.equal(await p.evaluate(() => location.hash), '');
  // And the step before that is the week, with none in between.
  await p.goBack();
  await p.waitForFunction(() => location.hash === '#/week/2026-12-24');
});

check('behind another page a change of day leaves history alone, and the page is drawn when it is shown again', async () => {
  const p = await day();
  await drag(p, 9, 11);
  const at = await nav(p), url = p.url();
  // As the desktop does for its own pages.
  await p.evaluate(() => { window.app.sleep(); move({ iso: '2026-12-26T00:00:10+08:00' }, true); announce('all'); });
  await p.waitForTimeout(200);
  assert.deepEqual([await nav(p), p.url()], [at, url]);
  await p.evaluate(() => window.app.show());
  await still(p);
  // The zoom was of yesterday: the whole of today, one entry down.
  await whole(p);
  await p.waitForFunction((n) => navigation.currentEntry.index === n, at - 1);
  assert.equal(await chip(p), null);
  assert.match(await p.locator('.date .which').innerText(), /^今天/);
});

check('the hour the clocks skip has nothing to zoom into, and no number goes wrong over it', async () => {
  const p = await host('v2', { zone: 'America/New_York', wall: '2026-03-08T20:00:00' }, { reducedMotion: 'reduce' });
  await p.locator('.hours[data-axis]').waitFor();
  const had = await nav(p);
  for (let i = 0; i < 2; i++) await drag(p, 2.15, 2.85);
  await p.locator('.hours[data-axis]').focus();
  assert.equal(await p.locator('.hours.zoomed').count(), 0);
  assert.equal(await chip(p), null);
  assert.equal(await nav(p), had);
  assert.doesNotMatch(await p.locator('#app').innerText(), /NaN|Infinity/);
  // Around it there is something.
  await drag(p, 1.5, 3.5);
  assert.equal(await p.locator('.hours.zoomed').count(), 1);
  assert.doesNotMatch(await p.locator('#app').innerText(), /NaN|Infinity/);
});

check('with a category picked a stretch without it says so, and one with nothing says that', async () => {
  const p = await day();
  await p.click('[data-cat="Study"]');
  await drag(p, 9, 9.5);
  assert.equal(await chip(p), '09:00到09:30 · 没用过看全天');
  await p.keyboard.press('Escape');
  await whole(p);
  await drag(p, 13, 14);
  assert.equal(await chip(p), '13:00到14:00 · 没有记录看全天');
});

check('new data between the press and the first movement does not lose the drag', async () => {
  const p = await day();
  const a = await spot(p, 13);
  await p.mouse.move(...a);
  await p.mouse.down();
  await move(p, { iso: '2026-12-25T16:20:00+08:00', days: { '2026-12-25': [...DAY, '16:00-16:20 Player entertainment'] } });
  await p.waitForTimeout(400);
  await p.mouse.move(a[0] + 100, a[1], { steps: 4 });
  assert.equal(await p.locator('.sel').count(), 1);
  await p.mouse.up();
  await p.locator('.hours.zoomed').waitFor();
  // A press let go elsewhere holds nothing back.
  await p.keyboard.press('Escape');
  await whole(p);
  await p.mouse.move(...await spot(p, 13));
  await p.mouse.down();
  await p.mouse.move(5, 5);
  await p.mouse.up();
  assert.equal(await p.locator('[data-held]').count(), 0);
});

check('midnight drops a drag that is held', async () => {
  const p = await day();
  const a = await spot(p, 9);
  await p.mouse.move(...a);
  await p.mouse.down();
  await p.mouse.move(a[0] + 100, a[1], { steps: 4 });
  assert.equal(await p.locator('.sel').count(), 1);
  await move(p, { iso: '2026-12-26T00:00:10+08:00' });
  await p.locator('.sel').waitFor({ state: 'detached' });
  await p.mouse.up();
  await still(p);
  assert.equal(await p.locator('.hours.zoomed').count(), 0);
  assert.equal(await chip(p), null);
});

check('after midnight on a part column 自选 still comes back to the range that was picked', async () => {
  const p = await day({ hash: '#/range/2026-10-10_2026-12-24', data: { first: '2026-01-01' } });
  await p.locator('[data-open^="range:"]').first().click();
  await still(p);
  assert.notEqual(await p.evaluate(() => location.hash), '#/range/2026-10-10_2026-12-24');
  await move(p, { iso: '2026-12-26T00:00:10+08:00' });
  await still(p);
  await p.click('[data-fk="by:week"]');
  await still(p);
  await p.click('[data-fk="by:range"]');
  await still(p);
  assert.equal(await p.evaluate(() => location.hash), '#/range/2026-10-10_2026-12-24');
});
