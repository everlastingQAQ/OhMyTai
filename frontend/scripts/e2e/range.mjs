// A range picked by its first and last day, on the history whose sums can be
// made in the head (HISTORY in host.mjs): its numbers and those of the days
// before it, picking it, going on from it and coming back to it.
import { noOverflow, readable } from '../lab.mjs';
import { filled, free, host, move, past, still } from './host.mjs';
import { assert, at, check, focusKey, origin, page, press as click, says, settled, shot, view } from './lab.mjs';

const press = async (p, key) => { await click(p, key); await still(p); };
const day = (d) => `2026-12-${String(d).padStart(2, '0')}`;
const to = (a, b, options) => past(`#/range/${day(a)}_${day(b)}`, options);
const dialog = (p) => p.locator('dialog.range-pick');
const chosen = async (p) => [await p.locator('dialog .data-range').textContent(), await p.locator('dialog .days [aria-pressed=true]').count()];

check('a range in every number, against as many days before it, cut at this moment', async () => {
  const told = [];
  for (const sums of [true, false]) {
    const p = await to(21, 25, { sums }), v = await view(p);
    told.push(v);
    assert.deepEqual([v.page, v.hash, v.by, v.name, v.head, v.delta], ['time', '#/range/2026-12-21_2026-12-25', '自选', '12月21日到25日5天', '8小时', '比前5天这时候多5小时']);
    assert.deepEqual([v.bars.length, v.bars[1], v.ticks], [5, '-', ['12/212小时20分', '12/22—', '12/233小时', '12/241小时30分', '12/251小时10分']]);
    assert.deepEqual([v.cats, v.rows], [['全部', '工作50%', '学习13%', '沟通6%', '娱乐31%'], ['Editor4小时', 'Player2小时30分', 'Browser1小时', 'Chat30分']]);
    assert.deepEqual([v.squares, v.marked], [25, [21, 22, 23, 24, 25].map(day)]);
    if (sums) await shot(p, 'range-1280.png');
  }
  assert.deepEqual(told[0], told[1]);
});

check('only the total is compared: no row or category says how it changed, and what was not used is not listed', async () => {
  // Against 22 and 23 December up to 16:00 of the 23rd: what ran that night is not counted.
  let p = await to(24, 25), v = await view(p);
  assert.match(v.delta, /^比前2天这时候/);
  assert.deepEqual(v.cats, ['全部', '工作38%', '学习37%', '沟通6%', '娱乐19%']);
  // 21 and 22 against 19 and 20: the player of the 20th was not used again.
  p = await to(21, 22);
  v = await view(p);
  assert.deepEqual([v.delta, v.rows, v.cats.map((x) => x.replace(/<?\d+%/, ''))], ['比前2天多1小时20分', ['Editor2小时', 'Chat20分'], ['全部', '工作', '沟通']]);
  assert.doesNotMatch(await p.locator('.rank').innerText(), /[↑↓]|新|持平|Player/);
  await shot(p, 'range-compared-1280.png');
});

check('nothing that began before the records is compared with, and it says why', async () => {
  const p = await to(2, 10), v = await view(p);
  assert.deepEqual([v.head, v.delta, v.can], ['4小时', '记录从12月1日开始，没法比', [true, true]]);
  // Right from the first day there is something to compare with.
  const q = await to(11, 20);
  assert.equal((await view(q)).delta, '比前10天多2小时');
});

check('with nothing at all recorded before, a range says so', async () => {
  // 6 to 8 December have no records, though recording had begun.
  const p = await to(9, 14), v = await view(p);
  assert.deepEqual([v.head, v.delta], ['3小时', '前6天没有记录']);
  const q = await to(14, 14), one = await view(q);
  assert.deepEqual([one.delta, one.rows], ['前一天没有记录', ['Editor3小时']]);
  // A day by itself says nothing of it.
  const r = await past('#/day/2026-12-14');
  assert.deepEqual(await says(r, 'delta'), [null]);
});

check('picked with the mouse: the first day, then the last; put away, nothing changes', async () => {
  const p = await past('#/week');
  await click(p, 'by:range');
  await dialog(p).waitFor();
  // What is shown is what is offered first: this week as far as it has come.
  assert.deepEqual([await p.locator('dialog h2').textContent(), await chosen(p)], ['选日期', ['12月21日到25日 · 5天', 5]]);
  assert.deepEqual(await p.locator('dialog .days button:disabled').allTextContents(), ['26', '27', '28', '29', '30', '31'], 'no day to come');
  assert.deepEqual(await p.locator('dialog header button:disabled').evaluateAll((x) => x.map((b) => b.getAttribute('aria-label'))), ['上个月', '下个月'], 'nothing was recorded before December');
  await p.click('[data-day="2026-12-14"]');
  assert.deepEqual(await chosen(p), ['12月14日 周一 · 1天', 1]);
  await p.click('[data-day="2026-12-20"]');
  assert.deepEqual(await chosen(p), ['12月14日到20日 · 7天', 7]);
  await p.click('dialog [data-fk=cancel-range]');
  await dialog(p).waitFor({ state: 'detached' });
  assert.deepEqual(await says(p, 'hash', 'by'), ['#/week', '周']);

  await click(p, 'by:range');
  // The other way round: the earlier day second.
  await p.click('[data-day="2026-12-18"]');
  await p.click('[data-day="2026-12-14"]');
  await p.click('dialog [data-fk=take-range]');
  await still(p);
  assert.deepEqual(await says(p, 'hash', 'by', 'name', 'head', 'focus'), ['#/range/2026-12-14_2026-12-18', '自选', '12月14日到18日5天', '5小时', 'by:range']);
  // The dates themselves ask again.
  await p.click('.which.of-range');
  assert.deepEqual(await chosen(p), ['12月14日到18日 · 5天', 5]);
  await p.keyboard.press('Escape');
  await dialog(p).waitFor({ state: 'detached' });
  assert.deepEqual(await says(p, 'hash', 'focus'), ['#/range/2026-12-14_2026-12-18', 'pick']);
});

check('picked and changed with the keyboard alone', async () => {
  const p = await past('#/day');
  await p.focus('[data-fk="by:range"]');
  await p.keyboard.press('Enter');
  await dialog(p).waitFor();
  const key = async (...keys) => { for (const k of keys) await p.keyboard.press(k); return focusKey(p); };
  assert.equal(await focusKey(p), 'cal:day-2026-12-25', 'on the day shown');
  assert.equal(await key('ArrowUp', 'ArrowLeft'), 'cal:day-2026-12-17');
  assert.equal(await key('ArrowDown', 'ArrowDown', 'ArrowDown'), 'cal:day-2026-12-25', 'not past today');
  assert.equal(await key('PageUp'), 'cal:day-2026-12-25', 'nothing recorded a month ago');
  await key('ArrowUp', 'ArrowUp', 'Enter', 'ArrowRight', 'ArrowRight', 'Space');
  assert.deepEqual(await chosen(p), ['12月11日到13日 · 3天', 3]);
  // One stop for all the days: Tab leaves them.
  assert.equal(await key('Tab'), 'cancel-range');
  assert.equal(await key('Tab'), 'take-range');
  await p.keyboard.press('Enter');
  await still(p);
  assert.deepEqual(await says(p, 'hash', 'focus'), ['#/range/2026-12-11_2026-12-13', 'by:range']);
  await p.focus('[data-fk=prev]');
  await p.keyboard.press('Enter');
  await still(p);
  assert.deepEqual(await says(p, 'hash', 'focus'), ['#/range/2026-12-08_2026-12-10', 'prev']);
});

check('across months and years: the year buttons only where the records reach that far', async () => {
  const p = await past('#/day', { first: '2024-02-10' });
  await click(p, 'by:range');
  for (let i = 0; i < 3; i++) await p.click('[data-fk="cal:year-before"]');
  assert.equal(await p.locator('dialog header b').textContent(), '2024年2月', 'not before the first day');
  assert.deepEqual(await p.locator('dialog .days button:disabled').allTextContents(), ['1', '2', '3', '4', '5', '6', '7', '8', '9']);
  await p.click('[data-day="2024-02-28"]');
  await p.click('[data-fk="cal:month-after"]');
  await p.click('[data-day="2024-03-01"]');
  assert.deepEqual(await chosen(p), ['2024年2月28日到3月1日 · 3天', 1], 'a leap day in between');
  await p.click('dialog [data-fk=take-range]');
  await still(p);
  assert.deepEqual(await says(p, 'name', 'head', 'delta'), ['2024年2月28日到3月1日3天', '没有记录', null]);
});

check('the arrows go on by the length of the range, as far as there is something', async () => {
  const p = await to(21, 25), where = async () => { const v = await view(p); return [v.hash.slice(8), v.can]; };
  assert.deepEqual(await where(), ['2026-12-21_2026-12-25', [true, false]]);
  await press(p, 'prev');
  assert.deepEqual(await where(), ['2026-12-16_2026-12-20', [true, true]]);
  await press(p, 'prev');
  await press(p, 'prev');
  await press(p, 'prev');
  // No further back than the first day, and as long still.
  assert.deepEqual(await where(), ['2026-12-01_2026-12-05', [false, true]]);
  for (const want of ['06_2026-12-10', '11_2026-12-15', '16_2026-12-20', '21_2026-12-25']) {
    await press(p, 'next');
    assert.equal((await where())[0], `2026-12-${want}`);
  }
  assert.deepEqual((await where())[1], [true, false]);
  // 现在: as long, ending today.
  await press(p, 'prev');
  await press(p, 'prev');
  await press(p, 'now');
  assert.deepEqual(await where(), ['2026-12-21_2026-12-25', [true, false]]);
});

check('a range is kept while the window is open: a day out of it and back, other lengths and back', async () => {
  const p = await to(21, 24);
  await p.click('[data-fk="bar:2026-12-23"]');
  await still(p);
  assert.deepEqual(await says(p, 'hash', 'by', 'head'), ['#/day/2026-12-23', '日', '3小时']);
  await p.evaluate(() => history.back());
  await p.waitForFunction(() => location.hash.startsWith('#/range/'));
  await still(p);
  assert.deepEqual(await says(p, 'hash', 'head'), ['#/range/2026-12-21_2026-12-24', '6小时50分']);
  await p.evaluate(() => history.forward());
  await p.waitForFunction(() => location.hash === '#/day/2026-12-23');
  await still(p);
  // From a day, or a week, the same range comes back without asking.
  await press(p, 'by:week');
  await press(p, 'by:range');
  assert.equal(await dialog(p).count(), 0);
  assert.deepEqual(await says(p, 'hash'), ['#/range/2026-12-21_2026-12-24']);
  // Leaving for another length stays where the range ended.
  await press(p, 'by:month');
  await press(p, 'by:day');
  assert.deepEqual(await says(p, 'hash'), ['#/day/2026-12-24']);
  await press(p, 'by:range');
  // Asked again while it shows, another one is wanted.
  await click(p, 'by:range');
  await dialog(p).waitFor();
});

check('an app and a category within a range', async () => {
  // 18 to 21 December before it, the last up to 16:00.
  const p = await to(22, 25);
  await press(p, 'cat:Work');
  let v = await view(p);
  assert.deepEqual([v.head, v.rows, v.delta], ['2小时', ['Editor2小时'], '比前4天这时候少2小时']);
  await press(p, 'cat:Work');
  await p.click('.rank [data-app="app:Editor"]');
  await at(p, 'app');
  await still(p);
  v = await view(p);
  assert.deepEqual([v.self, v.name, v.head, v.hash, v.bars.length], ['Editor', '12月22日到25日4天', '2小时', '#/app/range/2026-12-22_2026-12-25', 4]);
  // Few enough days for every stretch of it to be listed.
  assert.equal(await p.locator('.uses .row').count(), 2);
  assert.equal(v.delta, '比前4天这时候少2小时');
  await shot(p, 'range-app-1280.png');
  await press(p, 'prev');
  v = await view(p);
  assert.deepEqual([v.hash, v.head, v.delta], ['#/app/range/2026-12-18_2026-12-21', '4小时', '比前4天多1小时']);
  await click(p, 'back');
  await at(p, 'time');
  await still(p);
  assert.deepEqual(await says(p, 'hash'), ['#/range/2026-12-22_2026-12-25']);
});

check('one day is that day; a range with nothing in it; no connection', async () => {
  let p = await to(24, 24), v = await view(p);
  assert.deepEqual([v.by, v.head, v.delta, v.strips.length, v.bars.length > 7], ['自选', '1小时30分', '比前一天少1小时30分', 0, true]);
  const own = await view(await past('#/day/2026-12-24'));
  for (const k of ['head', 'delta', 'bars', 'rows', 'cats', 'line']) assert.deepEqual(v[k], own[k], k);
  p = await to(3, 5);
  v = await view(p);
  assert.deepEqual([v.head, v.rows, v.delta, v.bars], ['没有记录', [], null, ['-', '-', '-']]);
  p = await host('past', { iso: '2026-12-25T16:00:00+08:00', first: '', days: {} }, { hash: '#/range/2026-12-21_2026-12-25', tz: 'Asia/Shanghai' });
  await noOverflow(p);
  await shot(p, 'range-none-1280.png', false);
});

check('long ranges are drawn by weeks, months or years, and say where one is only part', async () => {
  const p = await past('#/day', { first: '2025-12-02', days: filled(2) });
  const show = async (from, until) => {
    await p.evaluate((h) => { location.hash = h; }, `#/range/${from}_${until}`);
    await p.waitForFunction((n) => document.querySelector('.which')?.textContent.includes(n), `${Number(from.slice(8))}日`);
    await still(p);
    return view(p);
  };
  let v = await show('2026-12-01', '2026-12-25');
  assert.deepEqual([v.bars.length, v.ticks[0]], [25, '12/1']);
  v = await show('2026-09-02', '2026-12-25');
  assert.deepEqual([v.bars.length, v.ticks[0], v.ticks.at(-1)], [17, '9/25天', '12/215天']);
  assert.ok(v.bars[0].startsWith('9月2日到9月6日'), v.bars[0]);
  await noOverflow(p);
  await shot(p, 'range-weeks-1280.png', false);
  v = await show('2025-12-10', '2026-12-25');
  assert.deepEqual([v.bars.length, v.ticks[0].startsWith('2025年'), v.ticks[0].endsWith('22天'), v.ticks[1].startsWith('2026年'), v.ticks.at(-1).endsWith('25天')], [13, true, true, true, true]);
  await shot(p, 'range-months-1280.png', false);
  // A whole column opens that month; a part of one, only those days.
  await p.click('.bars li:nth-child(2) .bar');
  await still(p);
  assert.deepEqual(await says(p, 'hash'), ['#/month/2026-01-31']);
  await p.evaluate(() => history.back());
  await p.waitForFunction(() => location.hash.startsWith('#/range/'));
  await still(p);
  await p.click('.bars li:first-child .bar');
  await still(p);
  assert.deepEqual(await says(p, 'hash'), ['#/range/2025-12-10_2025-12-31']);
});

check('another range before the last was read never shows the days of that one', async () => {
  const p = await past('#/week', { first: '2025-12-02', days: filled(2) });
  // Both lie before the half year the week had read.
  const go = async (from, until, name) => {
    await p.evaluate((h) => { location.hash = h; }, `#/range/${from}_${until}`);
    await p.waitForFunction((n) => z.queue.length > 0 && document.querySelector('.which')?.textContent.startsWith(n), name);
    // Nothing of what was shown stands under the new dates.
    assert.deepEqual(await says(p, 'head', 'rows'), ['', []]);
  };
  await p.evaluate(() => { z.hold = true; });
  await go('2026-01-05', '2026-01-09', '1月5日');
  await go('2026-03-02', '2026-03-03', '3月2日');
  await free(p);
  await still(p);
  const got = await says(p, 'name', 'head', 'rows', 'bars'), own = await past('#/range/2026-03-02_2026-03-03', { first: '2025-12-02', days: filled(2) });
  assert.deepEqual(got, await says(own, 'name', 'head', 'rows', 'bars'));
  assert.equal(got[3].length, 2);
});

check('another zone under an open range: its days are read and added up anew', async () => {
  // The same 35 minutes: 5 and 30 on the two days at +08:00, all on the first in UTC.
  const p = await host('zones', { zone: 'east', iso: '2026-12-08T10:00:00Z' }, { hash: '#/range/2026-12-07_2026-12-08' });
  const said = async () => { const v = await view(p); return [v.head, v.bars.map((b) => b.split('，')[0].split(' ')[1] ?? b)]; };
  assert.deepEqual(await said(), ['35分', ['5分钟', '30分钟']]);
  await move(p, { zone: 'UTC' });
  await p.waitForFunction(() => document.querySelector('.bars li:last-child .bar') === null);
  await settled(p);
  assert.deepEqual(await said(), ['35分', ['35分钟', '-']]);
});

for (const [width, height] of [[1280, 769], [720, 560]]) check(`a range and its calendar fit and can be read by day, at dusk and by night: ${width}`, async () => {
  const p = await page(width, height, { reducedMotion: 'reduce' });
  for (const [time, look] of [['12:00', 'day'], ['17:00', 'dusk'], ['23:30', 'night'], ['16:54', 'sky']]) {
    await p.goto('about:blank');
    await p.goto(`${origin}/?demo&days=400&now=2026-12-22T${time}&look=${look}#/range/2026-11-01_2026-12-20`);
    await settled(p);
    await p.evaluate(() => document.fonts.ready);
    await noOverflow(p);
    await readable(p, `range, ${look} at ${time}`);
    await p.locator('.rank').evaluate((e) => { document.querySelector('#root').scrollTop += e.getBoundingClientRect().top - 40; });
    await readable(p, `the list of a range, ${look} at ${time}`);
    await click(p, 'pick');
    await dialog(p).waitFor();
    const box = await dialog(p).boundingBox();
    assert.ok(box.x >= 0 && box.y >= 0 && box.x + box.width <= width && box.y + box.height <= height, JSON.stringify(box));
    await readable(p, `the calendar, ${look} at ${time}`);
    if (width === 720 || look !== 'sky') await shot(p, `range-pick-${look}-${width}.png`, false);
    await p.keyboard.press('Escape');
    await dialog(p).waitFor({ state: 'detached' });
  }
});
