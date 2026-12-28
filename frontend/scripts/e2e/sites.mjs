// A browser's sites in the list of what the time went to: one row for the
// browser with all of its time, which opens to the sites inside it.
import { noOverflow } from '../lab.mjs';
import { move, past, still } from './host.mjs';
import { assert, at, check, focusKey, mins, press, scrolled, shot, sum, view } from './lab.mjs';

const TODAY = '2026-12-25', NOW = `${TODAY}T16:00:00+08:00`;
const clock = (m) => `${String(Math.floor(m / 60)).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`;
/** One after the other from 07:00: what, and for how many minutes. */
const day = (...uses) => { let t = 7 * 60; return uses.map(([what, n]) => `${clock(t)}-${clock(t += n)} ${what}`); };
const chrome = (site) => `Chrome study${site ? ` ${site}` : ''}`;
/** Today: an app, a browser with three sites and some time without one, and another with one site the first has too. */
const DAY = [['Editor work', 90], [chrome('video.example.net'), 52], [chrome('code.example.org'), 41], [chrome('news.example.org'), 18], [chrome(), 12], ['Edge entertainment video.example.net', 25], ['Player entertainment', 20]];
const BEFORE = { '2026-12-23': day(['Editor work', 60]), '2026-12-24': day(['Editor work', 60], [chrome(), 40]) };
const MANY = Array.from({ length: 14 }, (_, i) => [chrome(`site-${String.fromCharCode(97 + i)}.example.com`), 20 - i]);

const open = (days = day(...DAY), look = {}, hash = '') => past(hash, { iso: NOW, first: '2026-12-23', days: { ...BEFORE, [TODAY]: days } }, look);
const browser = (p, name) => p.locator(`.rank [data-sites="app:${name}"]`);
const inside = async (p, name) => (await p.locator(`.rank [data-sites="app:${name}"] + .sites .row`).allInnerTexts()).map((x) => x.replace(/\s/g, '').replace(/^[A-Z](?=[a-z])/, ''));
const told = async (p) => (await view(p)).rows;
/** The day has gone on. */
const goOn = async (p, days, iso) => { await move(p, { iso, days: { [TODAY]: days } }); await still(p); };

check('a browser is one row with all of its time, closed, and nothing else has changed', async () => {
  const p = await open();
  assert.deepEqual(await told(p), ['Chrome2小时3分', 'Editor1小时30分', 'Edge25分', 'Player20分']);
  assert.deepEqual(await p.locator('.rank ol > li > .row').evaluateAll((xs) => xs.map((x) => x.getAttribute('aria-expanded'))), ['false', null, 'false', null]);
  assert.equal(await p.locator('.rank .sites').count(), 0);
  assert.doesNotMatch(await p.locator('.rank ol').innerText(), /example/);
  await noOverflow(p);
  await shot(p, 'sites-closed.png');
});

check('opened by the keyboard and closed again; the sites are longest first, and what has none is last and leads to the browser', async () => {
  const p = await open();
  await browser(p, 'Chrome').focus();
  await p.keyboard.press('Enter');
  assert.equal(await browser(p, 'Chrome').getAttribute('aria-expanded'), 'true');
  assert.equal(await focusKey(p), 'app:app:Chrome');
  assert.deepEqual(await inside(p, 'Chrome'), ['video.example.net52分', 'code.example.org41分', 'news.example.org18分', '其他12分']);
  assert.equal(sum(await inside(p, 'Chrome')), 123, 'they add up to the row');
  assert.equal(await p.getByRole('list', { name: 'Chrome 里的网站' }).count(), 1);
  assert.equal(await p.getByRole('button', { name: /^Chrome\s*2\s*小时\s*3\s*分/, expanded: true }).count(), 1);
  // The browser's row keeps the whole.
  assert.deepEqual(await told(p), ['Chrome2小时3分', 'Editor1小时30分', 'Edge25分', 'Player20分']);
  await shot(p, 'sites-open.png');
  await p.keyboard.press('Space');
  assert.equal(await browser(p, 'Chrome').getAttribute('aria-expanded'), 'false');
  assert.equal(await p.locator('.rank .sites').count(), 0);
  await p.keyboard.press('Space');
  await p.keyboard.press('Tab');
  assert.equal(await focusKey(p), 'site:app:Chrome:site:video.example.net');
  await p.keyboard.press('Enter');
  await at(p, 'app');
  await still(p);
  // A site's page holds the site, from whichever browser.
  assert.deepEqual([(await view(p)).self, (await view(p)).head], ['video.example.net', '1小时17分']);
  await p.keyboard.press('Escape');
  await at(p, 'time');
  assert.equal(await focusKey(p), 'site:app:Chrome:site:video.example.net');
  await p.locator('.sites [data-fk="other:app:Chrome"]').click();
  await at(p, 'app');
  await still(p);
  assert.deepEqual([(await view(p)).self, (await view(p)).head], ['Chrome', '2小时3分']);
  await p.goBack();
  await at(p, 'time');
  assert.equal(await focusKey(p), 'other:app:Chrome');
});

check('a browser whose time all has a site still has the line that leads to it', async () => {
  const p = await open();
  await browser(p, 'Edge').click();
  assert.deepEqual(await inside(p, 'Edge'), ['video.example.net25分', '其他—']);
  await p.locator('.sites [data-fk="other:app:Edge"]').click();
  await at(p, 'app');
  assert.equal((await view(p)).self, 'Edge');
});

check('open stays open while the figures move and from one period to another, and nothing jumps; it is not kept', async () => {
  const p = await open(day(...DAY), { height: 420 });
  await browser(p, 'Chrome').click();
  await p.locator('.sites [data-fk="site:app:Chrome:site:code.example.org"]').focus();
  await p.locator('#root').evaluate((r) => { r.scrollTop = r.scrollHeight - r.clientHeight - 40; });
  const where = await scrolled(p), place = () => p.locator('.sites [data-fk="site:app:Chrome:site:code.example.org"]').evaluate((e) => Math.round(e.getBoundingClientRect().top));
  const top = await place();
  assert.ok(where > 0);
  await goOn(p, day(...DAY, [chrome('news.example.org'), 2]), `${TODAY}T16:05:00+08:00`);
  assert.deepEqual(await inside(p, 'Chrome'), ['video.example.net52分', 'code.example.org41分', 'news.example.org20分', '其他12分']);
  assert.deepEqual([await scrolled(p), await place(), await focusKey(p)], [where, top, 'site:app:Chrome:site:code.example.org']);
  for (const by of ['week', 'month', 'day']) {
    await press(p, `by:${by}`);
    await still(p);
    assert.equal(await browser(p, 'Chrome').getAttribute('aria-expanded'), 'true', by);
    assert.equal(await browser(p, 'Edge').getAttribute('aria-expanded'), 'false', by);
  }
  assert.deepEqual(await p.evaluate(() => [localStorage.length, sessionStorage.length]), [0, 0], 'nothing of it is kept');
});

check('of many sites the first are shown, and the rest when asked', async () => {
  const p = await open(day(...MANY, [chrome(), 9], ['Editor work', 30]));
  await browser(p, 'Chrome').click();
  let rows = await inside(p, 'Chrome');
  assert.deepEqual([rows.length, rows.at(-1)], [6, '其他9分']);
  const rest = p.locator('[data-every="app:Chrome"]');
  assert.deepEqual([(await rest.innerText()).trim(), await rest.getAttribute('aria-expanded')], ['另外 9 个网站', 'false']);
  await shot(p, 'sites-many.png');
  await rest.focus();
  await p.keyboard.press('Enter');
  rows = await inside(p, 'Chrome');
  assert.deepEqual([rows.length, (await rest.innerText()).trim(), await rest.getAttribute('aria-expanded'), await focusKey(p)], [15, '收起', 'true', 'every:app:Chrome']);
  assert.equal(sum(rows), mins((await told(p))[0]), 'all of them add up to the row');
  await goOn(p, day(...MANY, [chrome(), 9], ['Editor work', 35]), `${TODAY}T16:05:00+08:00`);
  assert.equal((await inside(p, 'Chrome')).length, 15);
  await rest.click();
  assert.equal((await inside(p, 'Chrome')).length, 6);
});

check('a category counts the sites with their browser, and the bars and their words take a browser whole', async () => {
  const p = await open();
  await browser(p, 'Chrome').click();
  await press(p, 'cat:Study');
  assert.deepEqual(await told(p), ['Chrome2小时3分']);
  assert.equal((await inside(p, 'Chrome')).length, 4);
  await press(p, 'cat:Study');
  const words = await p.locator('.bars .bar').evaluateAll((xs) => xs.map((x) => x.dataset.tip).join('\n'));
  assert.match(words, /Chrome/);
  assert.doesNotMatch(words, /example/);
});

for (const [w, h] of [[1280, 720], [720, 720], [390, 780], [360, 700], [320, 700]]) {
  check(`open sites keep inside the window, with every time to be seen: ${w}×${h}`, async () => {
    const p = await open(day(...MANY.slice(0, 7), [chrome('a-name-of-a-site-that-goes-on-and-on-and-on.example.com'), 33], [chrome(), 9], ['Editor work', 30]), { width: w, height: h });
    await browser(p, 'Chrome').click();
    await noOverflow(p);
    const cut = await p.locator('.sites .row').evaluateAll((xs, w) => xs.filter((x) => { const r = x.querySelector('.len').getBoundingClientRect(); return !(r.width > 0 && r.right <= w && x.querySelector('.name').getBoundingClientRect().width > 20); }).length, w);
    assert.equal(cut, 0);
    await shot(p, `sites-${w}.png`);
  });
}

check('reduced motion: opening moves nothing', async () => {
  const p = await open();
  await browser(p, 'Chrome').click();
  assert.equal(await p.evaluate(() => document.getAnimations().length), 0);
});

check('open sites by night and at dusk', async () => {
  const p = await open(day(...DAY), { height: 900 });
  await browser(p, 'Chrome').click();
  for (const [name, hour] of [['night', 23], ['dusk', 18.5]]) {
    await p.evaluate(async (hour) => { const { lightAt, shine } = await import('/ui/light.js'); shine(lightAt(hour, Date.now() / 1000)); }, hour);
    await shot(p, `sites-open-${name}.png`);
  }
});
