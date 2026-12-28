// 概览 and the pages of single apps on the sample data and on day files: what
// they say, where a click leads, and how they fit the window.
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { noOverflow } from '../lab.mjs';
import { v2Day } from '../../src/demo/v2.ts';
import { assert, at, atScroll, check, DEMO, files, focusKey, mins, origin, page, press, samples, says, scrolled, settled, shot, sum, text, unfold, view } from './lab.mjs';

const open = async (url = DEMO, ...size) => { const p = await page(...size); await p.goto(url); await settled(p); return p; };
const CODE = '[data-app="site:code.example.org"]';
/** The site both browsers of the sample were on, as a row of the one that was on it longest. */
const openSite = async (p) => { await unfold(p, 'Navigator'); await p.click(`.rank .sites ${CODE}`); };
const CODE_ROW = 'site:app:Navigator:site:code.example.org';

check('sample day: it says so, and nothing claims to record', async () => {
  const p = await open();
  assert.deepEqual(await says(p, 'page', 'name', 'head', 'delta', 'entries'), ['time', '今天12月17日周四', '6小时36分', '比昨天这时候少52分钟', 1]);
  assert.equal(await text(p, '#rec .lbt'), '示例数据');
  assert.ok(!(await p.content()).includes('正在记录'));
  await shot(p, 'day-1280.png');
  // aria-disabled keeps these discoverable; Playwright treats them as disabled, so force.
  for (const [what, said] of [['[data-page=settings]', '设置要在桌面端里打开'], ['[data-page=apps]', '应用要在桌面端里打开'], ['[data-act=pause]', '这是示例数据，没有在记录']]) {
    await p.click(what, { force: true });
    await p.locator('.toast', { hasText: said }).waitFor();
  }
  await noOverflow(p);
});

check('the bars, the list, the shares and the timeline of a day all add up to its total', async () => {
  const p = await open();
  await press(p, 'more');
  const v = await view(p);
  assert.deepEqual([v.rows.length, v.line.length, v.rest, v.more], [7, 13, null, null]);
  for (const [what, xs] of Object.entries({ bars: v.bars.map((b) => b.split('，')[0]), rows: v.rows, line: v.line.map((x) => x.slice(5)) })) assert.equal(sum(xs), 396, what);
  assert.equal(v.cats.slice(1).reduce((n, c) => n + parseInt(c.match(/\d+(?=%)/)[0], 10), 0), 100);
  assert.equal(v.bars[9], '9点到10点 1小时，CodeStudio 46分钟，Chatter 14分钟');
  assert.deepEqual(v.line.slice(0, 3), ['20:30Browser13分', '15:39CodeStudio等2个28分', '15:05Navigator34分']);
  // A browser opens to its sites and what has none; they add up to its own row.
  for (const [browser, told, inside] of [['Browser', 'Browser1小时24分', ['video.example.net34分', 'code.example.org30分', 'forum.example.com11分', '其他9分']], ['Navigator', 'Navigator50分', ['code.example.org34分', 'docs.example.com16分', '其他—']]]) {
    assert.ok(v.rows.includes(told), told);
    await unfold(p, browser);
    assert.deepEqual(await p.locator(`.rank [data-sites="app:${browser}"] + .sites .row`).evaluateAll((xs) => xs.map((x) => x.textContent.replace(/\s/g, '').replace(/^[A-Z](?=[a-z]+\.)/, ''))), inside);
    assert.equal(sum(inside.map((x) => x.replace('—', '0分'))), mins(told.slice(browser.length)), browser);
  }
});

check('from day to day: one entry in the history, the address, the first day, and back to today', async () => {
  const p = await open();
  await press(p, 'prev');
  assert.deepEqual(await says(p, 'name', 'hash', 'entries', 'focus'), ['昨天12月16日周三', '#/day/2026-12-16', 1, 'prev']);
  await p.keyboard.press('Enter');
  await settled(p);
  assert.deepEqual(await says(p, 'name', 'focus', 'orb', 'here'), ['12月15日周二', 'prev', false, null]);
  await p.reload();
  await settled(p);
  assert.deepEqual(await says(p, 'name', 'hash'), ['12月15日周二', '#/day/2026-12-15']);
  for (let i = 0; i < 2; i++) await press(p, 'prev');
  assert.deepEqual(await says(p, 'name', 'head', 'rows', 'line'), ['12月13日周日', '没有记录', [], []]);
  for (let i = 0; i < 9; i++) await press(p, 'prev');
  // Nothing lies before the first day, so the focus goes to the other arrow.
  assert.deepEqual(await says(p, 'name', 'can', 'focus'), ['12月4日周五', [false, true], 'next']);
  await press(p, 'now');
  assert.deepEqual(await says(p, 'name', 'hash', 'entries', 'focus', 'can'), ['今天12月17日周四', '', 1, 'prev', [true, false]]);
  assert.equal(await p.locator('[data-act=now]').count(), 0);
});

check('a day, a week, a month and a year: the place stays, and so does what was picked', async () => {
  const p = await open(`${origin}/?demo&days=400&now=2026-12-17T20:43`);
  await press(p, 'cat:Work');
  for (const [by, hash, name, ticks] of [['week', '#/week', '这周12月14日到20日', 7], ['month', '#/month', '这个月2026年12月', 31], ['year', '#/year', '今年2026年', 12], ['day', '', '今天12月17日周四', 24]]) {
    await press(p, `by:${by}`);
    const v = await view(p);
    assert.deepEqual([v.hash, v.name, v.ticks.length, v.cat, v.focus, v.entries], [hash, name, ticks, 'Work', `by:${by}`, 1]);
  }
  // From a day of the past to its week, its month and its year, and back to that day.
  for (let i = 0; i < 20; i++) await press(p, 'prev');
  for (const [by, hash] of [['week', '#/week/2026-11-27'], ['month', '#/month/2026-11-27'], ['year', '#/year/2026-11-27'], ['day', '#/day/2026-11-27']]) { await press(p, `by:${by}`); assert.deepEqual(await says(p, 'hash', 'cat'), [hash, 'Work']); }
});

check('only what is shown is read: a day and the one before it', async () => {
  const p = await page(), reads = [];
  p.on('request', (r) => { if (r.url().endsWith('.json')) reads.push(r.url().slice(-15, -5)); });
  await p.goto(files('days', '2026-12-17T20:43', '&first=2026-12-14'));
  await settled(p);
  assert.deepEqual([...new Set(reads)].sort(), ['2026-12-16', '2026-12-17']);
  await press(p, 'prev');
  assert.deepEqual([...new Set(reads)].sort(), ['2026-12-15', '2026-12-16', '2026-12-17']);
});

check('a category narrows the number, the bars, the list and the timeline, and lets go again', async () => {
  const p = await open(), all = await view(p);
  await press(p, 'cat:Work');
  let v = await view(p);
  assert.deepEqual([v.head, v.rows, v.cats, v.focus], ['3小时29分', ['CodeStudio1小时58分', 'Navigator34分', 'Browser30分', 'Terminal27分'], all.cats, 'cat:Work']);
  // The bars keep their heights; the part of the category is told and stands out in them.
  assert.deepEqual([v.heights, v.bars[13], v.bars[10]], [all.heights, '13点到14点 46分钟，工作 没用过', '10点到11点 52分钟，工作 52分钟']);
  const lit = await p.locator('.bars li').evaluateAll((xs) => xs.map((x) => { const f = x.querySelector('.fill'); return f && f.querySelector('i').offsetHeight / f.offsetHeight; }));
  for (const [hour, want] of [[9, 46 / 60], [11, 44 / 60], [13, 0], [15, 1]]) assert.ok(Math.abs(lit[hour] - want) < 0.02, `${hour}: ${lit[hour]}`);
  assert.equal(sum(v.line.map((x) => x.slice(5))), 209);
  await shot(p, 'day-work-1280.png');
  await press(p, 'cat:Study');
  assert.deepEqual(await says(p, 'head', 'rows', 'cat'), ['1小时14分', ['Notebook58分', 'Navigator16分'], 'Study']);
  await press(p, 'cat:Study');
  assert.deepEqual(await view(p), { ...all, focus: 'cat:Study' });
  await press(p, 'cat:Study');
  await p.keyboard.press('Escape');
  assert.deepEqual(await view(p), { ...all, focus: 'cat:' });
  // Another day without any of it says so and keeps the choice in sight.
  await press(p, 'cat:Entertainment');
  await press(p, 'prev');
  const q = await open(files('backend', '2026-12-02T18:00'));
  await press(q, 'prev');
  await press(q, 'cat:Other');
  await press(q, 'next');
  assert.deepEqual(await says(q, 'head', 'cat', 'rows'), ['还没有记录', null, []]);
  await press(q, 'prev');
  assert.deepEqual(await says(q, 'head', 'cat'), ['7分', 'Other']);
});

check('an hour is picked out of the day and let go: by its bar, its button and Escape', async () => {
  const p = await open(), all = await view(p);
  await press(p, 'bar:13');
  let v = await view(p);
  assert.deepEqual([v.hour, v.rows, v.line, v.cats, v.head, v.focus], ['13点', ['Mailbox37分', 'Notebook9分'], ['13:51Notebook9分', '13:10Mailbox37分'], ['全部', '学习20%', '沟通80%'], all.head, 'bar:13']);
  assert.equal(await p.locator('.bar.dulled').count(), all.bars.filter((b) => b !== '-').length - 1);
  await shot(p, 'day-hour-1280.png');
  await press(p, 'bar:9');
  assert.deepEqual(await says(p, 'hour', 'rows'), ['9点', ['CodeStudio46分', 'Chatter14分']]);
  await press(p, 'hour');
  assert.deepEqual(await view(p), { ...all, focus: 'bar:9' }, 'its button');
  await press(p, 'bar:9');
  await press(p, 'bar:9');
  assert.deepEqual(await view(p), { ...all, focus: 'bar:9' }, 'its bar again');
  await press(p, 'cat:Work');
  await press(p, 'bar:11');
  assert.deepEqual(await says(p, 'hour', 'rows'), ['11点', ['CodeStudio24分', 'Terminal20分']]);
  await p.keyboard.press('Escape');
  assert.deepEqual(await says(p, 'hour', 'cat', 'focus'), [null, 'Work', 'bar:11']);
  await p.keyboard.press('Escape');
  assert.deepEqual(await says(p, 'cat', 'focus', 'entries'), ['', 'cat:', 1]);
});

check('long lists fold and say how much more there is', async () => {
  // Twelve apps, each a few minutes shorter than the one before.
  const DATE = '2026-12-17', names = Array.from({ length: 12 }, (_, i) => `App ${String.fromCharCode(65 + i)}`);
  let at = 8 * 60;
  const day = v2Day('Asia/Shanghai', DATE, names.map((app, i) => ({ s: at, e: (at += 40 - i), r: 6, t: { app, cat: 'work' } })), Number.MAX_SAFE_INTEGER);
  const q = await page(), all = q.locator('[data-act=all]');
  await q.route('**/fixtures/many/*.json', (r) => r.fulfill(r.request().url().endsWith(`${DATE}.json`) ? { contentType: 'application/json', body: JSON.stringify(day) } : { status: 404 }));
  await q.goto(files('many', `${DATE}T20:43`, `&first=${DATE}`));
  await settled(q);
  assert.deepEqual([(await view(q)).rows.length, (await view(q)).rest, await all.getAttribute('aria-expanded')], [8, '另外4个', 'false']);
  await all.click();
  assert.deepEqual([(await view(q)).rows.slice(8), (await view(q)).rest, await all.getAttribute('aria-expanded'), await focusKey(q)], [['AppI32分', 'AppJ31分', 'AppK30分', 'AppL29分'], '收起', 'true', 'all']);
  await all.click();
  assert.equal((await view(q)).rows.length, 8);
  const p = await open();
  assert.deepEqual(await says(p, 'more'), ['更早4段']);
  await press(p, 'more');
  const v = await view(p);
  assert.deepEqual([v.more, v.line.length, v.line[9]], [null, 13, '10:28Browser30分']);
  assert.ok(await p.locator('.it').nth(9).evaluate((e) => e === document.activeElement), 'the focus goes on with the first of the new ones');
});

check('bars are as long and as high as the time they stand for', async () => {
  const p = await open(DEMO, 1280, 800, { reducedMotion: 'reduce' });
  const rows = await p.locator('.row').evaluateAll((xs) => xs.map((x) => ({ w: x.querySelector('.len i').offsetWidth, d: x.querySelector('.dur').textContent })));
  for (const r of rows) assert.ok(r.w > 0 && Math.abs(r.w / rows[0].w - mins(r.d) / mins(rows[0].d)) < 0.02, JSON.stringify([r, rows[0]]));
  for (const by of ['day', 'week', 'month']) {
    await press(p, `by:${by}`);
    const v = await view(p), told = v.bars.map((b) => mins(b.split('，')[0].split(' ').at(-1))), most = Math.max(...told), high = v.heights[told.indexOf(most)];
    for (const [i, n] of told.entries()) assert.ok(Math.abs(v.heights[i] / high - n / most) < 0.02, `${by} ${v.bars[i]}: ${v.heights[i]} of ${high}`);
    // The lines across tell the same scale.
    const [line, foot] = await p.evaluate(() => { const r = document.querySelector('.rule').getBoundingClientRect(), b = document.querySelector('.fill').getBoundingClientRect(); return [r.bottom, b.bottom]; });
    assert.ok(Math.abs((foot - line) / high - mins(v.rules[0]) / most) < 0.02, `${by}: ${v.rules[0]} at ${foot - line} of ${high}`);
  }
});

check('the page of an app: from the list and from the timeline, and every way back leads to where it was', async () => {
  const p = await open();
  await openSite(p);
  await at(p, 'app');
  let v = await view(p);
  assert.deepEqual([v.self, v.hash, v.entries, v.head, v.delta, v.uses, v.rows, v.focus], ['code.example.org', '#/app/day', 2, '1小时4分', '比昨天这时候多23分钟', '2次', ['15:05–15:3934分', '10:28–10:5830分'], 'back']);
  assert.deepEqual([v.bars.filter((b) => b !== '-'), v.squares, v.marked], [['10点到11点 30分钟', '15点到16点 34分钟'], 14, ['2026-12-17']]);
  assert.equal(await text(p, '.self .cat'), '工作');
  assert.ok(!/code|example/.test(await p.evaluate(() => JSON.stringify(history.state) + location.href)), 'no names in the address or the history');
  await shot(p, 'app-day-1280.png');
  await p.click('[data-act=back]');
  await at(p, 'time');
  assert.deepEqual(await says(p, 'hash', 'focus'), ['', CODE_ROW]);
  await p.goForward();
  await at(p, 'app');
  assert.deepEqual(await says(p, 'self', 'focus'), ['code.example.org', 'back']);
  await p.keyboard.press('Escape');
  await at(p, 'time');
  assert.equal(await focusKey(p), CODE_ROW);
  // In 时间轴 a browser is the browser, and its page holds what was on sites too.
  await p.locator('.line [data-app="app:Navigator"]').last().click();
  await at(p, 'app');
  assert.equal((await view(p)).self, 'Navigator');
  await p.goBack();
  await at(p, 'time');
  assert.match(await focusKey(p), /^it:\d+$/);
  // Reloaded, nobody knows any more which app it was.
  await p.goForward();
  await at(p, 'app');
  await p.reload();
  await settled(p);
  assert.deepEqual(await says(p, 'page', 'hash', 'head'), ['time', '', '6小时36分']);
});

check('Alt with an arrow goes back and forward, one page at a time and never out of our own', async () => {
  const p = await page(), alt = (way) => p.keyboard.press(`Alt+Arrow${way}`), still = () => p.waitForTimeout(250);
  await p.goto(`${origin}/harness/host.js`);
  await p.goto(DEMO);
  await settled(p);
  await alt('Left');
  await still();
  assert.deepEqual(await says(p, 'page', 'entries'), ['time', 2], 'what lies before is not ours');
  await openSite(p);
  await at(p, 'app');
  // The arrows alone walk over the squares: a day back, and Alt does not go on to the week before.
  await p.locator('.cells [tabindex="0"]').focus();
  await p.keyboard.press('ArrowUp');
  const square = await focusKey(p);
  assert.equal(square, 'sq:2026-12-16');
  await alt('Left');
  await at(p, 'time');
  assert.equal(await focusKey(p), CODE_ROW);
  await alt('Right');
  await at(p, 'app');
  assert.equal(await focusKey(p), square);
  await p.locator('.cells .sq.on').click();
  await settled(p);
  assert.deepEqual(await says(p, 'page', 'entries'), ['app', 4]);
  // Held down, it is one step all the same; with Ctrl or Shift it is none.
  for (const other of ['Control', 'Shift']) await p.keyboard.press(`${other}+Alt+ArrowLeft`);
  await still();
  assert.deepEqual(await says(p, 'page', 'focus'), ['app', 'by:day']);
  await p.keyboard.down('Alt');
  for (let i = 0; i < 3; i++) await p.keyboard.down('ArrowLeft');
  await p.keyboard.up('ArrowLeft');
  await p.keyboard.up('Alt');
  await still();
  assert.deepEqual(await says(p, 'page', 'self'), ['app', 'code.example.org']);
  assert.match(await focusKey(p), /^sq:/);
  await alt('Left');
  await at(p, 'time');
});

check('the page of an app by the week, the month and the year; a use leads to its day', async () => {
  const p = await open(`${origin}/?demo&days=400&now=2026-12-17T20:43`);
  await openSite(p);
  await at(p, 'app');
  for (const [by, hash, unit] of [['week', '#/app/week', '次'], ['month', '#/app/month', '天'], ['year', '#/app/year', '天']]) {
    await press(p, `by:${by}`);
    const v = await view(p);
    assert.deepEqual([v.self, v.hash, v.entries], ['code.example.org', hash, 2]);
    assert.ok(v.uses.endsWith(unit) && v.squares > 170 && (by === 'week' ? v.strips.length === 7 : Object.keys(v.usual).length > 5), JSON.stringify([by, v.uses, v.squares]));
    // Rounded to minutes one by one, the bars may be off by half a minute each.
    if (by !== 'year') assert.ok(Math.abs(sum(v.bars.map((b) => b.split(' ')[1] ?? '')) - mins(v.head)) <= v.bars.length / 2, by);
    await shot(p, `app-${by}-1280.png`);
  }
  await press(p, 'by:week');
  await p.locator('.uses .row').last().click();
  await settled(p);
  const v = await view(p);
  assert.deepEqual([v.page, v.self, v.hash, v.focus, v.entries], ['app', 'code.example.org', '#/app/day/2026-12-14', 'by:day', 3]);
  await p.goBack();
  assert.equal((await view(p)).hash, '#/app/week');
});

check('概览 leads home from anywhere, as it was left, and there to today', async () => {
  const p = await open();
  await press(p, 'by:week');
  await press(p, 'prev');
  await press(p, 'cat:Work');
  await p.click('.rank .row');
  await at(p, 'app');
  await p.click('[data-page=time]');
  await at(p, 'time');
  let v = await view(p);
  assert.deepEqual([v.hash, v.cat, v.entries], ['#/week/2026-12-10', 'Work', 3]);
  await p.click('[data-page=time]');
  await settled(p);
  v = await view(p);
  assert.deepEqual([v.hash, v.cat, v.name, v.entries], ['', '', '今天12月17日周四', 4]);
  await p.click('[data-page=time]');
  assert.equal((await view(p)).entries, 4, 'today is today');
  await p.goBack();
  assert.deepEqual(await says(p, 'hash', 'cat'), ['#/week/2026-12-10', 'Work']);
});

check('addresses: what is no date or no page of ours leads home, a direct link has a way back', async () => {
  for (const [hash, want, name] of [['#/week/2026-12-10', '#/week/2026-12-10', '上周12月7日到13日'], ['#/day/2026-12-17', '', '今天12月17日周四'], ['#/week/2026-02-30', '#/week', '这周12月14日到20日'], ['#/month/2031-01-01', '#/month', '这个月2026年12月'], ['#/day/2020-01-01', '#/day/2026-12-04', '12月4日周五'],
    ['#/timeline/2026-12-16', '', '今天12月17日周四'], ['#/app/week', '#/week', '这周12月14日到20日'], ['#/apps', '', '今天12月17日周四']]) {
    const p = await open(DEMO + hash);
    assert.deepEqual(await says(p, 'hash', 'name', 'page', 'entries'), [want, name, 'time', 1], hash);
  }
});

for (const [id, hash] of [['a day', ''], ['a week', '#/week'], ['an app', '']]) {
  check(`the window scrolls as a whole, the bar too, wherever the mouse is and by the keys: ${id}`, async () => {
    const p = await open(DEMO + hash, 1280, 560, { reducedMotion: 'reduce' });
    if (id === 'an app') { await openSite(p); await at(p, 'app'); await press(p, 'by:month'); await p.evaluate(() => document.activeElement.blur()); }
    const box = () => p.evaluate(() => {
      const r = document.querySelector('#root'), own = [...r.querySelectorAll('*')].filter((e) => /auto|scroll/.test(getComputedStyle(e).overflowY) && e.scrollHeight > e.clientHeight + 1);
      return { at: Math.round(r.scrollTop), end: r.scrollHeight - r.clientHeight, bar: Math.round(document.querySelector('.top').getBoundingClientRect().bottom), foot: Math.round(document.querySelector('main').getBoundingClientRect().bottom), own: own.map((e) => e.className) };
    });
    const { at: top, end, own } = await box();
    assert.deepEqual([top, own], [0, []], 'it opens at its top and nothing scrolls on its own');
    assert.ok(end > 100, String(end));
    for (const y of [20, 200, 540]) {
      await p.mouse.move(640, y);
      await p.mouse.wheel(0, 5000);
      await atScroll(p, end);
      const down = await box();
      assert.ok(down.bar < 0, `the bar went along: ${down.bar}`);
      assert.equal(down.foot, 560, 'the foot of the page is at the foot of the window');
      await p.mouse.wheel(0, -5000);
      await atScroll(p, 0);
    }
    const page = Math.round(560 * 0.85);
    for (const [key, want] of [['End', end], ['Home', 0], ['PageDown', Math.min(end, page)], ['PageUp', 0], ['Space', Math.min(end, page)], ['Shift+Space', 0], ['ArrowDown', 40], ['ArrowUp', 0]]) {
      await p.keyboard.press(key);
      await atScroll(p, want);
    }
  });
}

check('back and forward lead to where a page was left; any other page opens at its top', async () => {
  const p = await open(DEMO, 1280, 560, { reducedMotion: 'reduce' });
  await p.mouse.move(640, 300);
  await p.mouse.wheel(0, 150);
  await atScroll(p, 150);
  await p.locator('.rank .row[data-app]').nth(1).click();
  await at(p, 'app');
  assert.equal(await scrolled(p), 0);
  await p.mouse.wheel(0, 70);
  await atScroll(p, 70);
  await p.goBack();
  await at(p, 'time');
  await atScroll(p, 150);
  await p.goForward();
  await at(p, 'app');
  await atScroll(p, 70);
  await p.keyboard.press('Escape');
  await at(p, 'time');
  await atScroll(p, 150);
  // What is looked at changes under the hand, not the place; a shorter page ends sooner.
  await press(p, 'cat:Work');
  assert.equal(await scrolled(p), Math.min(150, await p.evaluate(() => { const r = document.querySelector('#root'); return r.scrollHeight - r.clientHeight; })));
  await p.click('[data-page=time]');
  await atScroll(p, 0);
});

check('what the mouse rests on is told beside it, inside the window, and no more when it leaves', async () => {
  const lines = async (p) => (await text(p, '.tip')).split(/\n+/).map((x) => x.trim()).filter(Boolean);
  const p = await open();
  await p.hover('[data-fk="bar:11"]');
  await p.locator('.tip.show').waitFor();
  assert.deepEqual(await lines(p), ['11 点到 12 点', '1 小时', 'Code Studio', '24 分钟', 'Terminal', '20 分钟', 'Navigator', '16 分钟']);
  await p.hover('.which');
  assert.equal(await p.locator('.tip.show').count(), 0);
  await p.hover('.it >> nth=1');
  await p.locator('.tip.show').waitFor();
  assert.deepEqual(await lines(p), ['15:39–16:07', '28 分钟', 'Code Studio', '26 分钟', 'Terminal', '2 分钟']);
  // A page drawn anew under the mouse goes on telling; scrolled away it does not.
  await p.mouse.wheel(0, 300);
  await p.waitForFunction(() => document.querySelector('#root').scrollTop > 0);
  await p.mouse.move(640, 4);
  await p.locator('.tip:not(.show)').waitFor({ state: 'attached' });
});

for (const [w, h] of [[1280, 769], [720, 560], [420, 800]]) check(`what is told beside the mouse stays inside the window and off what it tells of: ${w}`, async () => {
  for (const [hash, spots] of [['', ['[data-fk="bar:0"]', '[data-fk="bar:20"]', '.it']], ['#/week', ['[data-fk="bar:2026-12-14"]', '.cells .sq:first-child', '.cells .sq:last-child', '.hills li:nth-child(3)']], ['#/month', ['.usual .hits i:first-child', '.usual .hits i:last-child', '[data-fk="bar:2026-12-04"]']]]) {
    const p = await open(DEMO + hash, w, h, { reducedMotion: 'reduce' });
    for (const s of spots) {
      const spot = p.locator(s).first();
      await spot.scrollIntoViewIfNeeded();
      await spot.hover({ force: true });
      await p.locator('.tip.show').waitFor();
      const [room, apart, said] = await spot.evaluate((e) => {
        const t = document.querySelector('.tip'), r = t.getBoundingClientRect(), b = (e.querySelector('.fill') ?? e).getBoundingClientRect();
        return [Math.min(r.left, innerWidth - r.right, r.top, innerHeight - r.bottom), r.bottom <= b.top + 0.5 || b.top < r.height + 16, t.innerText.trim()];
      });
      assert.ok(room >= 0 && apart && said, `${hash} ${s}: ${room}, ${apart}, ${said}`);
    }
  }
});

for (const [w, h] of [[1280, 800], [1600, 1000], [900, 700], [420, 900], [320, 700]]) check(`the sun and the moon cover no words and no icon, at any hour: ${w}`, async () => {
  const p = await page(w, h, { reducedMotion: 'reduce' });
  for (const time of ['00:20', '00:59', '07:10', '07:59', '09:40', '12:00', '16:10', '18:10', '20:43', '23:50']) {
    await p.goto('about:blank');
    await p.goto(`${origin}/?demo&days=60&now=2026-12-17T${time}`);
    await settled(p);
    await p.evaluate(() => document.fonts.ready);
    for (const by of ['day', 'week', 'month', 'year', 'app']) {
      if (by === 'app') {
        await press(p, 'by:day');
        if (!(await p.locator('.rank .row').count())) continue;
        // Early in the day there may be a browser only, which opens to the rows that lead on.
        if (!(await p.locator('.rank .row[data-app]').count())) await p.locator('.rank [data-sites]').first().click();
        await p.locator('.rank .row[data-app]').first().click();
        await at(p, 'app');
      } else if (by !== 'day') await press(p, `by:${by}`);
      const bad = await p.evaluate(() => {
        const box = (e) => e.getBoundingClientRect(), now = document.querySelector('.now');
        if (!now) return 'no sun';
        const shown = (e) => e && getComputedStyle(e).visibility === 'visible' && box(e).width > 0, over = (m, r) => m.left < r.right && r.left < m.right && m.top < r.bottom && r.top < m.bottom;
        const mark = box(now.querySelector('.orb')), icons = [...document.querySelectorAll('.bar .tile')].filter(shown).map(box), words = [...document.querySelectorAll('.scene h1 > *, .date > *, .self > *')].filter(shown).map(box);
        if (mark.left < 0 || mark.right > document.documentElement.clientWidth) return 'outside the window';
        return words.some((r) => over(mark, r)) ? 'over words' : icons.some((r) => over(mark, r)) ? 'over an icon' : null;
      });
      assert.equal(bad, null, `${time} ${by}`);
      const night = time < '07:00' || time >= '17:00';
      assert.deepEqual([await p.locator('.orb .sun').isVisible(), await p.locator('.orb .moon').isVisible()], [!night, night], time);
    }
  }
});

check('an empty day, a refused day with retry, unsafe names', async () => {
  const p = await open(files('days', '2026-12-17T20:43', '&first=2026-12-14'));
  assert.deepEqual(await says(p, 'head', 'delta'), ['3小时11分', null]);
  assert.equal(await text(p, '#rec .lbt'), '未连接');
  await press(p, 'prev');
  assert.equal((await view(p)).head, '没有记录');
  // Markup and bidi tricks in names violate the format: refused, never shown.
  for (const name of ['12月15日周二', '12月14日周一']) {
    await press(p, 'prev');
    assert.deepEqual(await says(p, 'name', 'head', 'rows', 'line', 'bars'), [name, '没读出来', [], [], Array(18).fill('-')]);
  }
  await shot(p, 'failed-1280.png', false);
  await p.click('[data-act=retry]');
  await settled(p);
  assert.deepEqual(await says(p, 'head', 'focus'), ['没读出来', 'retry']);
  assert.equal(await p.locator('#root img').count(), 0);
  assert.ok(!/onerror|pwned|exe\.txt/.test(await p.locator('#root').innerHTML()), 'no raw error text');
  await noOverflow(p);
  for (const dir of ['url', 'mismatch']) {
    const q = await open(files(dir, '2026-12-01T18:00'));
    assert.equal((await view(q)).head, '没读出来', dir);
    assert.ok(!/MARKER|https:|Inkbird|Amber/.test(await q.locator('#root').innerHTML()), dir);
  }
});

check('while a day is being read the page says only that', async () => {
  const p = await page();
  await p.goto(`${origin}/?demo&delay=4000&now=2026-12-17T20:43`);
  await p.locator('h1[aria-busy=true]').waitFor();
  assert.equal(await p.locator('h1 strong').getAttribute('aria-label'), '正在读取');
  assert.deepEqual(await says(p, 'name', 'bars', 'rows', 'line', 'cats', 'orb'), ['今天12月17日周四', Array(18).fill('-'), [], [], [], false]);
  await shot(p, 'reading-1280.png', false);
});

check('no source: nothing claims to record, nothing can be picked', async () => {
  const p = await open(`${origin}/`);
  for (const by of ['day', 'week', 'month', 'year']) {
    await press(p, `by:${by}`);
    assert.deepEqual(await says(p, 'head', 'can', 'rows', 'line'), ['还没有连接数据', [false, false], [], []]);
    assert.equal(await p.locator('.bar, .sq').count(), 0);
  }
  assert.equal(await text(p, '#rec .lbt'), '未连接');
  assert.equal(await p.locator('[data-act=pause]').getAttribute('aria-disabled'), 'true');
  await noOverflow(p);
});

for (const [w, h] of [[860, 680], [720, 560], [420, 900], [360, 800], [320, 700]]) {
  check(`narrow ${w}px: no overflow; a day, a week, a month, a year and an app are all there`, async () => {
    const p = await open(`${origin}/?demo&days=400&now=2026-12-17T20:43`, w, h);
    const whole = async (what) => {
      await noOverflow(p);
      assert.ok(await p.locator('.top button, .date button, .self button').evaluateAll((xs) => xs.every((x) => { const r = x.getBoundingClientRect(); return r.width > 0 && r.left >= 0 && r.right <= document.documentElement.clientWidth; })), `every button on top is on screen: ${what}`);
      await shot(p, `${what}-${w}.png`);
    };
    for (const by of ['day', 'week', 'month', 'year']) { await press(p, `by:${by}`); await whole(by); }
    await press(p, 'by:day');
    await p.click('.rank .row');
    await at(p, 'app');
    await whole('app');
    await press(p, 'by:week');
    await whole('app-week');
  });
}

check('the recording state stays visible at every width', async () => {
  const p = await page();
  for (const [url, want] of [[DEMO, '示例数据'], [`${origin}/`, '未连接'], [files('backend', '2026-12-01T18:00'), '未连接']]) {
    await p.goto(url);
    await settled(p);
    for (const w of [1280, 1000, 860, 640, 420, 400, 360, 320]) {
      await p.setViewportSize({ width: w, height: 800 });
      assert.equal((await text(p, '#rec .lbt')).trim(), want, `${w}px ${url}`);
      const b = await p.locator('#rec .lbt').evaluate((e) => { const r = e.getBoundingClientRect(); return { w: r.width, h: r.height, in: r.left >= 0 && r.right <= document.documentElement.clientWidth }; });
      assert.ok(b.w > 0 && b.h > 0 && b.in, `${w}px label on screen`);
      await noOverflow(p);
    }
  }
});

check('long names keep the times and the way back on screen', async () => {
  for (const w of [320, 360, 420, 1280]) {
    const p = await open(files('long', '2026-12-01T18:00'), w, 800), inside = async (what, ...sels) => {
      for (const sel of sels) {
        const at = await p.evaluate((s) => [...document.querySelectorAll(s)].map((e) => { const r = e.getBoundingClientRect(); return [Math.round(r.left), Math.round(r.right)]; }), sel);
        assert.ok(at.length && at.every(([a, b]) => a >= 0 && b > a && b <= w), `${w}: ${what} ${sel}: ${JSON.stringify(at)}`);
      }
    };
    await noOverflow(p);
    await inside('the times', '.row .dur', '.it .dur');
    await p.locator('.rank [data-sites]').first().click();
    await inside('the times of the sites', '.sites .row .dur');
    await noOverflow(p);
    await p.click('.row[data-app^="site:wwww"]');
    await at(p, 'app');
    for (const by of ['day', 'week']) {
      await press(p, `by:${by}`);
      await noOverflow(p);
      await inside(by, '[data-act=back]', '.uses .dur');
    }
    if (w === 360) await shot(p, 'long-names-360.png');
  }
});

check('reduced motion: nothing moves', async () => {
  const p = await open(DEMO, 1280, 800, { reducedMotion: 'reduce' });
  assert.deepEqual(await p.evaluate(() => ['.fill', '.btn', '.row'].flatMap((s) => { const c = getComputedStyle(document.querySelector(s)); return [c.animationName, c.transitionDuration]; })), ['none', '0s', 'none', '0s', 'none', '0s']);
});

// ---------- what the numbers mean ----------

check('a day of the background: its own numbers, by category and by app', async () => {
  const p = await open(files('backend', '2026-12-01T18:00'));
  const v = await view(p);
  assert.deepEqual([v.head, sum(v.bars.map((b) => b.split('，')[0])), sum(v.rows), sum(v.line.map((x) => x.slice(5)))], ['4小时22分', 262, 262, 262]);
  assert.ok(!v.line.some((r) => /\d\d:\d\d:\d\d/.test(r)), 'a gap of one second is told nowhere');
  // Amber Orbit was used for one category in the morning and for two others after lunch.
  const at9 = async (cat) => { await press(p, `cat:${cat}`); return says(p, 'head', 'rows', 'line'); };
  // The list has a row for each browser, with its sites inside; 时间轴 a row for each stay in one.
  assert.deepEqual(await at9('Study'), ['40分', ['BlueOrbit30分', 'AmberOrbit10分'], ['09:35AmberOrbit10分', '09:05BlueOrbit30分']]);
  for (const browser of ['Blue Orbit', 'Amber Orbit']) await unfold(p, browser);
  assert.deepEqual((await view(p)).sites.map((x) => x.replace(/^L(?=l)/, '')), ['learn.example30分', '其他—', 'learn.example10分', '其他—']);
  assert.deepEqual(await at9('Entertainment'), ['30分', ['AmberOrbit30分'], ['13:12AmberOrbit30分']]);
  assert.deepEqual((await view(p)).sites.map((x) => x.replace(/^W(?=w)/, '')), ['watch.example30分', '其他—']);
  assert.deepEqual(await at9('Other'), ['7分', ['AmberOrbit7分'], ['13:42AmberOrbit7分']]);
});

check('clock changes: the hours are those of the day’s own clock, whoever looks', async () => {
  for (const tz of ['America/New_York', 'UTC', 'America/Panama']) {
    const p = await page(1280, 800, { timezoneId: tz });
    // The second quarter past one of 1 November lies half an hour after the first quarter to two.
    await p.goto(files('dst', '2026-11-01T17:00', '&first=2026-11-01'));
    await settled(p);
    const v = await view(p), bars = v.bars.filter((b) => b !== '-');
    assert.deepEqual([v.head, sum(bars.map((b) => b.split('，')[0])), v.line], ['30分', 30, ['01:45ClockLab30分']], tz);
    // Only there did the viewer's clock change with it, which is all that a day of the first version leaves to go by.
    if (tz === 'America/New_York') assert.deepEqual(bars, ['1点到2点 30分钟，ClockLab 30分钟']);
    await p.hover('.it');
    assert.match(await text(p, '.tip'), /01:45 UTC−4–01:15 UTC−5/, tz);
    await p.goto('about:blank');
    await p.goto(files('dst', '2026-03-08T17:00', '&first=2026-03-08'));
    await settled(p);
    assert.deepEqual((await view(p)).line, ['08:00ClockLab30分'], tz);
  }
});

check('a day that was paused throughout has no use, and is no failure', async () => {
  const p = await open(files('paused', '2026-12-03T12:00'));
  await press(p, 'prev');
  assert.deepEqual(await says(p, 'name', 'head', 'rows', 'line'), ['昨天12月2日周三', '没有记录', [], []]);
});

if (samples) {
  const own = readdirSync(samples).filter((f) => /^\d{4}-\d{2}-\d{2}\.json$/.test(f)).sort();
  check(`backend samples load and show their own numbers (${own.join(', ')})`, async () => {
    assert.ok(own.length > 0, 'no sample files');
    for (const f of own) for (const w of [1280, 360]) {
      const date = f.slice(0, 10), raw = JSON.parse(readFileSync(join(samples, f), 'utf8')), u = raw.Snapshot?.Unified ?? raw.Unified, top = u.Ranking?.[0];
      const p = await open(`${origin}/?data=/samples/&now=${date}T23:59&first=${own[0].slice(0, 10)}`, w, 800), v = await view(p);
      if (u.TotalSeconds > 0) {
        assert.equal(mins(v.head), Math.round(u.TotalSeconds / 60), f);
        assert.equal(v.rows[0], `${top.Name.replace(/\s/g, '')}${(await text(p, '.row .dur')).replace(/\s/g, '')}`, f);
        if (top.Seconds >= 60) assert.equal(mins(await text(p, '.row .dur')), Math.round(top.Seconds / 60), f);
      } else assert.deepEqual([v.head, v.rows], ['还没有记录', []], f);
      await shot(p, `backend-${date}-${w}.png`);
      await noOverflow(p);
    }
  });
}
