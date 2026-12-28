// The apps used for less than a minute, gathered into the last row of what the
// time went to; and a day that goes on while that list is looked at.
import { v2Day } from '../../src/demo/v2.ts';
import { noOverflow } from '../lab.mjs';
import { assert, check, files, focusKey, page, press, settled, shot, view } from './lab.mjs';

const DATE = '2026-12-17';

/** One use after the other from 08:00, a minute apart: [app, seconds, category, site]. */
function record(uses) {
  let at = 8 * 60;
  const segs = uses.map(([app, sec, cat = 'work', domain]) => {
    const s = at;
    at = Math.ceil(s + sec / 60) + 1;
    return { s, e: s + sec / 60, r: 6, t: { app, cat, ...(domain ? { domain } : {}) } };
  });
  return v2Day('Asia/Shanghai', DATE, segs, Number.MAX_SAFE_INTEGER);
}

/** A page on that day; `goOn` has it be another by the next look, as when the window comes to the front. */
async function open(uses, { width = 1280, more = '', ...extra } = {}) {
  let day = record(uses);
  const p = await page(width, 800, { reducedMotion: 'reduce', ...extra });
  await p.route('**/fixtures/brief/*.json', (r) => {
    if (!r.request().url().endsWith(`${DATE}.json`)) return r.fulfill({ status: 404 });
    return r.fulfill({ contentType: 'application/json', body: JSON.stringify(day) });
  });
  await p.goto(files('brief', `${DATE}T20:43`, `&first=${DATE}${more}`));
  await settled(p);
  const goOn = async (next) => {
    day = record(next);
    const read = p.waitForResponse((r) => r.url().endsWith(`${DATE}.json`));
    await p.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await (await read).finished();
    await p.waitForTimeout(200);
  };
  return { p, goOn };
}

/** Name and time of every row that is shown, those opened under another too. */
const told = (p) => p.evaluate(() => [...document.querySelectorAll('.rank .row')].map((r) => [r.querySelector('.name').textContent, r.querySelector('.len').textContent].join(' ').replace(/\s/g, '')));
const gathered = (p) => p.locator('.rank [data-fk=brief]');
const expanded = (p, fk) => p.locator(`.rank [data-fk="${fk}"]`).getAttribute('aria-expanded');
const focused = async (p, fk) => { await p.locator(`.rank [data-fk="${fk}"]`).focus(); assert.equal(await focusKey(p), fk); };
const rest = (p) => p.evaluate(() => document.querySelector('.rank [data-fk=all]')?.textContent.replace(/\s/g, '') ?? null);

const DAY = [['Editor', 1800], ['Chat', 300, 'communication'], ['Reader', 60, 'study'], ['Mail', 59, 'communication'], ['Notes', 45, 'study'], ['Clock', 20, 'study']];
const LONG = ['Editor1800', 'Chat300', 'Reader60'];
const SHORT = ['Editor30分钟', 'Chat5分钟', 'Reader1分'];
const members = ['Mail59秒', 'Notes45秒', 'Clock20秒'];

check('brief: the apps under a minute are one last row with their sum, closed at first, and 60 seconds are not under it', async () => {
  const { p } = await open(DAY), before = await view(p);
  assert.deepEqual(await told(p), ['Editor30分', 'Chat5分', 'Reader1分', '不到1分钟的3个应用2分']);
  assert.equal(await expanded(p, 'brief'), 'false');
  assert.equal(await p.locator('.rank [data-fk=brief] .fold').count(), 1, 'the arrow of a browser');
  assert.equal(await p.locator('.rank [data-fk=brief] .len i:not(.dur i)').count(), 0, 'a sum has no bar beside those of one app');
  assert.equal(await p.locator('.rank .change, .rank li.gone').count(), 0);
  assert.equal(before.head, '38分');
  await noOverflow(p);
  await shot(p, 'brief-closed.png');
  await gathered(p).click();
  assert.equal(await expanded(p, 'brief'), 'true');
  assert.deepEqual(await told(p), ['Editor30分', 'Chat5分', 'Reader1分', '不到1分钟的3个应用2分', ...members]);
  assert.equal(await p.getByRole('list', { name: '不到 1 分钟的 3 个应用' }).count(), 1);
  // Nothing else is told differently for it.
  const after = await view(p);
  for (const k of ['head', 'delta', 'bars', 'cats', 'line']) assert.deepEqual(after[k], before[k], k);
  // The names, bars and times of the rows under it stand in the columns of the others.
  const columns = await p.evaluate(() => [...document.querySelectorAll('.rank .row:not([data-fk=brief])')].map((r) => [r.querySelector('.tile'), r.querySelector('.name'), r.querySelector('.len')].map((e) => Math.round(e.getBoundingClientRect().left)).join()));
  assert.equal(new Set(columns).size, 1, columns.join(' '));
  await noOverflow(p);
  await shot(p, 'brief-open.png');
  await gathered(p).click();
  assert.deepEqual(await told(p), ['Editor30分', 'Chat5分', 'Reader1分', '不到1分钟的3个应用2分']);
});

check('brief: what their row says does not push the bars further right, and is told whole', async () => {
  const uses = [['Visual Studio Code', 1800], ...DAY.slice(1)], barsAt = (p) => p.locator('.rank .len').first().evaluate((e) => Math.round(e.getBoundingClientRect().left));
  const { p } = await open(uses), bare = await open(uses.slice(0, 3));
  assert.equal(await barsAt(p), await barsAt(bare.p));
  assert.ok(await gathered(p).locator('.name').evaluate((e) => e.scrollHeight <= e.clientHeight + 1 && e.scrollWidth <= e.clientWidth), 'told whole');
});

check('brief: opened by Enter and by Space, closed again, the focus stays and Tab goes into it', async () => {
  const { p } = await open(DAY);
  await focused(p, 'brief');
  for (const [key, is] of [['Enter', 'true'], ['Enter', 'false'], ['Space', 'true']]) {
    await p.keyboard.press(key);
    assert.deepEqual([await expanded(p, 'brief'), await focusKey(p)], [is, 'brief'], key);
  }
  await p.keyboard.press('Tab');
  assert.equal(await focusKey(p), 'app:app:Mail');
  // One of them leads to its page like any app, and the row is still open on the way back.
  await p.keyboard.press('Enter');
  await p.locator('main.app').waitFor();
  await press(p, 'back');
  await p.locator('main.time').waitFor();
  assert.equal(await expanded(p, 'brief'), 'true');
});

check('brief: none, one alone, and every app under a minute are listed as they are', async () => {
  for (const [uses, rows] of [
    [DAY.slice(0, 3), ['Editor30分', 'Chat5分', 'Reader1分']],
    [DAY.slice(0, 4), ['Editor30分', 'Chat5分', 'Reader1分', 'Mail59秒']],
    [DAY.slice(3), members],
  ]) {
    const { p } = await open(uses);
    assert.deepEqual(await told(p), rows);
    assert.equal(await gathered(p).count(), 0);
  }
});

check('brief: a picked category gathers its own', async () => {
  const { p } = await open([...DAY, ['Cards', 600, 'study']]);
  await press(p, 'cat:Study');
  assert.deepEqual(await told(p), ['Cards10分', 'Reader1分', '不到1分钟的2个应用1分']);
  assert.equal((await view(p)).head, '12分', 'the total of the category is the big number');
  // One alone of this one.
  await press(p, 'cat:Communication');
  assert.deepEqual(await told(p), ['Chat5分', 'Mail59秒']);
});

check('brief: a browser under a minute opens to its sites there; the sites of a browser are never gathered', async () => {
  const uses = [['Editor', 600], ['Chrome', 300, 'study', 'a.example.net'], ['Chrome', 20, 'study', 'b.example.net'], ['Chrome', 10, 'study', 'c.example.net'],
    ['Edge', 30, 'study', 'd.example.net'], ['Edge', 10, 'study'], ['Clock', 20]];
  const { p } = await open(uses);
  assert.deepEqual(await told(p), ['Editor10分', 'Chrome6分', '不到1分钟的2个应用1分']);
  await press(p, 'app:app:Chrome');
  assert.equal(await p.locator('.rank .sites .row').count(), 4, 'three sites and the rest, short as they are');
  await gathered(p).click();
  await press(p, 'app:app:Edge');
  assert.deepEqual((await told(p)).slice(-5), ['不到1分钟的2个应用1分', 'Edge40秒', 'd.example.net30秒', '其他10秒', 'Clock20秒']);
  await noOverflow(p);
});

const many = (long, brief) => [...Array.from({ length: long }, (_, i) => [`Long ${String.fromCharCode(65 + i)}`, 600 - i * 30]), ...brief.map((sec, i) => [`Brief ${i}`, sec])];

check('brief: in a long list their row is the last one, folded away and counted with the rest', async () => {
  // Eight and their row are few enough to be listed whole.
  let { p } = await open(many(8, [50, 40, 30]));
  assert.deepEqual([(await told(p)).length, await rest(p)], [9, null]);
  ({ p } = await open(many(10, [50, 40, 30])));
  assert.deepEqual([(await told(p)).length, await rest(p)], [8, '另外5个']);
  assert.equal(await gathered(p).count(), 0);
  await press(p, 'all');
  assert.deepEqual([(await told(p)).slice(10), await rest(p)], [['不到1分钟的3个应用2分'], '收起']);
  await press(p, 'all');
  assert.equal((await told(p)).length, 8);
});

const grown = (uses, app, sec) => uses.map((u) => (u[0] === app ? [app, sec, ...u.slice(2)] : u));

check('brief: an app that passes a minute moves up; what is open stays open and the focus stays on it', async () => {
  const { p, goOn } = await open(DAY);
  await gathered(p).click();
  await focused(p, 'app:app:Notes');
  await goOn(grown(DAY, 'Notes', 120));
  assert.deepEqual(await told(p), ['Editor30分', 'Chat5分', 'Notes2分', 'Reader1分', '不到1分钟的2个应用1分', 'Mail59秒', 'Clock20秒']);
  assert.deepEqual([await focusKey(p), await expanded(p, 'brief')], ['app:app:Notes', 'true']);
});

check('brief: the sites of a browser stay open when it passes a minute', async () => {
  const uses = [['Editor', 600], ['Edge', 30, 'study', 'd.example.net'], ['Clock', 20], ['Mail', 10]];
  const { p, goOn } = await open(uses);
  await gathered(p).click();
  await press(p, 'app:app:Edge');
  await focused(p, 'site:app:Edge:site:d.example.net');
  await goOn(grown(uses, 'Edge', 90));
  assert.deepEqual(await told(p), ['Editor10分', 'Edge2分', 'd.example.net2分', '其他—', '不到1分钟的2个应用30秒', 'Clock20秒', 'Mail10秒']);
  assert.deepEqual([await focusKey(p), await expanded(p, 'app:app:Edge')], ['site:app:Edge:site:d.example.net', 'true']);
});

check('brief: with one left under a minute its row goes, and the focus is on the one that is left', async () => {
  const uses = [['Editor', 600], ['Clock', 20], ['Mail', 50]];
  for (const opened of [false, true]) {
    const { p, goOn } = await open(uses);
    if (opened) await gathered(p).click();
    await focused(p, 'brief');
    await goOn(grown(uses, 'Mail', 90));
    assert.deepEqual(await told(p), ['Editor10分', 'Mail2分', 'Clock20秒']);
    assert.equal(await focusKey(p), 'app:app:Clock');
  }
});

check('brief: the list is not folded over what the user has open or in focus', async () => {
  // Eight and their row: one more makes the list long enough to fold.
  const uses = many(8, [50, 40, 30]);
  const { p, goOn } = await open(uses);
  await gathered(p).click();
  await focused(p, 'app:app:Brief 0');
  await goOn(grown(uses, 'Brief 0', 70));
  assert.deepEqual([await focusKey(p), await expanded(p, 'brief'), await expanded(p, 'all')], ['app:app:Brief 0', 'true', 'true']);
  assert.equal((await told(p)).length, 12);
  // Folded by the user it stays folded, whatever is read again.
  await press(p, 'all');
  await goOn(grown(uses, 'Brief 0', 130));
  assert.deepEqual([(await told(p)).length, await expanded(p, 'all'), await focusKey(p)], [8, 'false', 'all']);
});

check('brief: a list that nothing is held of folds as ever', async () => {
  const uses = many(8, [50, 40, 30]);
  const { p, goOn } = await open(uses);
  await goOn(grown(uses, 'Brief 0', 70));
  assert.deepEqual([(await told(p)).length, await expanded(p, 'all'), await rest(p)], [8, 'false', '另外3个']);
});

check('brief: where all were under a minute, one that passes it does not take the others from under the user', async () => {
  const uses = [['Clock', 40], ['Edge', 30, 'study', 'd.example.net'], ['Mail', 20], ['Notes', 10]];
  const { p, goOn } = await open(uses);
  await press(p, 'app:app:Edge');
  await focused(p, 'app:app:Mail');
  assert.equal(await gathered(p).count(), 0);
  await goOn(grown(uses, 'Clock', 90));
  assert.deepEqual(await told(p), ['Clock2分', '不到1分钟的3个应用1分', 'Edge30秒', 'd.example.net30秒', '其他—', 'Mail20秒', 'Notes10秒']);
  assert.deepEqual([await focusKey(p), await expanded(p, 'brief'), await expanded(p, 'app:app:Edge')], ['app:app:Mail', 'true', 'true']);
});

check('brief: in the narrowest window a site under a browser is still named whole', async () => {
  const { p } = await open([['Editor', 600], ['Chrome', 300, 'study', 'code.example.org'], ['Edge', 40, 'study', 'video.example.net'], ['Clock', 20]], { width: 360, more: '&lang=en' });
  await press(p, 'app:app:Chrome');
  await gathered(p).click();
  await press(p, 'app:app:Edge');
  assert.deepEqual(await p.locator('.rank .sites .name').evaluateAll((xs) => xs.filter((x) => x.scrollWidth > x.clientWidth).map((x) => x.textContent)), []);
  await noOverflow(p);
});

check('brief: in English, in a narrow window, with less motion', async () => {
  const { p } = await open(DAY, { width: 360, more: '&lang=en' });
  assert.equal(await gathered(p).locator('.name').textContent(), '3 apps under a minute');
  await gathered(p).click();
  assert.equal(await expanded(p, 'brief'), 'true');
  assert.equal(await p.locator('.rank [data-fk=brief] .fold .i').evaluate((e) => getComputedStyle(e).rotate), '180deg');
  assert.ok(await gathered(p).locator('.name').evaluate((e) => e.scrollWidth <= e.clientWidth && e.scrollHeight <= e.clientHeight + 1), 'told whole, on two lines');
  assert.ok((await p.locator('.rank .row .len > i').evaluateAll((xs) => xs.every((x) => x.offsetWidth >= 6))), 'bars have room here too');
  await noOverflow(p);
  await shot(p, 'brief-360-en.png');
});
