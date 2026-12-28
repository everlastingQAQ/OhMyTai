// Weeks, months and years, on a history whose sums can be made in the head
// (HISTORY in host.mjs): every number, what is asked of the host for it, the
// ways from one to the other, and that nothing on the page covers another.
import { noOverflow } from '../lab.mjs';
import { filled, free, held, HISTORY, host, move, past, reads, still } from './host.mjs';
import { assert, at, check, focusKey, origin, page, press as click, says, settled, shot, text, view } from './lab.mjs';

const press = async (p, key) => { await click(p, key); await still(p); };
const range = (a, b) => Array.from({ length: b - a + 1 }, (_, i) => `2026-12-${String(a + i).padStart(2, '0')}`);
/** Minutes of a day's lines, of all or of one app. */
const minutes = (lines, app) => lines.filter((x) => !app || x.split(' ')[1] === app).reduce((n, x) => { const [a, b] = x.split(' ')[0].split('-').map((t) => Number(t.slice(0, 2)) * 60 + Number(t.slice(3))); return n + b - a; }, 0);

// ---------- the numbers ----------

check('a week in every number, from whole days as from the background’s sums', async () => {
  const told = [];
  for (const sums of [true, false]) {
    const p = await past('#/week', { sums }), v = await view(p);
    told.push(v);
    assert.deepEqual([v.page, v.hash, v.by, v.name, v.head, v.delta], ['time', '#/week', '周', '这周12月21日到27日', '8小时', '比上周这时候多4小时']);
    assert.deepEqual(v.bars, ['12月21日周一 2小时20分，Editor 2小时，Chat 20分钟', '-', '12月23日周三 3小时，Player 2小时，Editor 1小时', '12月24日周四 1小时30分，Browser 1小时，Player 30分钟', '12月25日周五 1小时10分，Editor 1小时，Chat 10分钟', '-', '-']);
    assert.deepEqual([v.ticks, v.here], [['周一2小时20分', '周二—', '周三3小时', '周四1小时30分', '周五1小时10分', '周六', '周日'], '周五1小时10分']);
    // As high as they stand for, on one scale.
    const scale = v.heights[2] / 180;
    assert.ok([140, 0, 180, 90, 70, 0, 0].every((m, i) => Math.abs(v.heights[i] - m * scale) <= 1), v.heights.join());
    assert.deepEqual([v.cats, v.rows, v.rest], [['全部', '工作50%', '学习13%', '沟通6%', '娱乐31%'], ['Editor4小时', 'Player2小时30分', 'Browser1小时', 'Chat30分'], null]);
    // A square for every day since the first, none for what lies before it.
    assert.deepEqual([v.squares, v.marked], [25, range(21, 25)]);
    assert.deepEqual(v.levels, { '12-02': 5, '12-14': 4, '12-18': 3, '12-20': 2, '12-21': 4, '12-23': 4, '12-24': 2, '12-25': 2 });
    assert.deepEqual(v.strips, ['周一 09:00-11:00 11:10-11:30', '周二', '周三 10:00-11:00 22:00-24:00', '周四 00:00-00:30 14:00-15:00', '周五 08:00-09:00 15:50-16:00', '周六', '周日']);
    // Read whole are only today and the day before the week that is cut at this moment.
    if (sums) { assert.deepEqual(await reads(p), ['2026-12-01 2026-12-25', '2026-12-18', '2026-12-25']); await shot(p, 'span-week-1280.png'); }
  }
  assert.deepEqual(told[0], told[1]);
});

check('a month and a year in every number', async () => {
  for (const sums of [true, false]) {
    const p = await past('#/month', { sums });
    let v = await view(p);
    // November was not recorded, so there is nothing to compare with and nowhere to turn to.
    assert.deepEqual([v.name, v.head, v.delta, v.can, v.bars.length], ['这个月2026年12月', '18小时', null, [false, false], 31]);
    assert.deepEqual([v.bars[0], v.bars[1], v.bars[24], v.bars[25]], ['-', '12月2日周三 4小时，Editor 4小时', '12月25日周五 1小时10分，Editor 1小时，Chat 10分钟', '-']);
    assert.deepEqual([v.rows, v.marked], [['Editor13小时', 'Player3小时30分', 'Browser1小时', 'Chat30分'], range(1, 25)]);
    // On an average day since the first, today left out: of three Mondays two had 9 to 11, of four Thursdays one half an hour after midnight.
    assert.deepEqual([v.usual['周一9点到10点'], v.usual['周一11点到12点'], v.usual['周四0点到1点'], v.usual['周五15点到16点'], v.usual['周五8点到9点'], Object.keys(v.usual).filter((k) => /^周[一二三四五六日]/.test(k)).length], ['40分钟', '27分钟', '8分钟', '20分钟', undefined, 14]);
    // Both kinds of day, each over all its days: 14 weekdays since the first without today, of which three Mondays.
    assert.ok(v.usual['工作日9点到10点'] && !('周末15点到16点' in v.usual), JSON.stringify(v.usual));
    if (sums) await shot(p, 'span-month-1280.png');
    await press(p, 'by:year');
    v = await view(p);
    assert.deepEqual([v.hash, v.name, v.head, v.delta, v.can, v.here], ['#/year', '今年2026年', '18小时', null, [false, false], '12月18小时']);
    assert.deepEqual([v.bars, v.ticks.slice(0, 11)], [[...Array(11).fill('-'), '2026年12月 18小时，Editor 13小时，Player 3小时30分，Browser 1小时'], Array.from({ length: 11 }, (_, i) => `${i + 1}月—`)]);
    assert.deepEqual([v.squares, v.levels['12-02']], [25, 5]);
    if (sums) await shot(p, 'span-year-1280.png');
  }
});

check('what is picked out of a week: its own numbers, in the bars, the squares and the hours', async () => {
  for (const sums of [true, false]) {
    const p = await past('#/week', { sums }), parts = () => p.locator('.fill').evaluateAll((xs) => xs.map((x) => { const i = x.querySelector('i'); return i ? Math.round((i.offsetHeight / x.offsetHeight) * 100) : null; }));
    await press(p, 'cat:Entertainment');
    let v = await view(p);
    assert.deepEqual([v.head, v.delta, v.cat, v.rows, v.cats.length], ['2小时30分', null, 'Entertainment', ['Player2小时30分'], 5]);
    assert.deepEqual([v.bars[0], v.bars[2], v.ticks.slice(0, 4)], ['12月21日周一 2小时20分，娱乐 没用过', '12月23日周三 3小时，娱乐 2小时', ['周一—', '周二—', '周三2小时', '周四30分']]);
    const dark = await parts();
    assert.ok(dark.length === 4 && [0, 67, 33, 0].every((n, i) => Math.abs(dark[i] - n) < 2), dark.join());
    assert.deepEqual([v.levels, v.strips.slice(0, 4)], [{ '12-20': 2, '12-23': 4, '12-24': 1 }, ['周一', '周二', '周三 22:00-24:00', '周四 00:00-00:30']]);
    if (sums) await shot(p, 'span-week-picked-1280.png');
    // Pressed again it is undone; the scale never changed.
    const high = v.heights;
    await press(p, 'cat:Entertainment');
    v = await view(p);
    assert.deepEqual([v.cat, v.head, v.rows.length, v.heights], ['', '8小时', 4, high]);
    // Another span keeps the choice, also where there is none of it.
    await press(p, 'cat:Study');
    await press(p, 'by:month');
    assert.deepEqual(await says(p, 'head', 'cat', 'rows'), ['1小时', 'Study', ['Browser1小时']]);
    await press(p, 'by:week');
    await press(p, 'prev');
    v = await view(p);
    assert.deepEqual([v.name, v.head, v.cat, v.cats.at(-1)], ['上周12月14日到20日', '没有记录', 'Study', '学习0%'], 'none of it, and it still says what is picked');
  }
});

check('the page of one app: when it was used, by the week, the month and the day', async () => {
  for (const sums of [true, false]) {
    const p = await past('#/week', { sums });
    await press(p, 'app:app:Player');
    await at(p, 'app');
    let v = await view(p);
    assert.deepEqual([v.hash, v.self, v.head, v.delta, v.uses, v.rows], ['#/app/week', 'Player', '2小时30分', null, '2次', ['昨天00:00–00:3030分', '12月23日22:00–24:002小时']]);
    assert.deepEqual([v.bars[2], v.bars[0], v.levels, v.strips.slice(2, 4)], ['12月23日周三 2小时', '-', { '12-20': 2, '12-23': 4, '12-24': 1 }, ['周三 22:00-24:00', '周四 00:00-00:30']]);
    if (sums) await shot(p, 'span-app-1280.png');
    await press(p, 'by:month');
    v = await view(p);
    assert.deepEqual([v.head, v.uses, v.rows], ['3小时30分', '3天', ['昨天30分', '12月23日2小时', '12月20日1小时']]);
    // From a day of the list to that day of the app, and back to the list.
    await press(p, 'use:2026-12-23');
    v = await view(p);
    assert.deepEqual([v.hash, v.self, v.head, v.uses, v.rows], ['#/app/day/2026-12-23', 'Player', '2小时', '1次', ['22:00–24:002小时']]);
    await p.goBack();
    await still(p);
    assert.deepEqual(await says(p, 'hash', 'head', 'focus'), ['#/app/month', '3小时30分', 'use:2026-12-23']);
    await press(p, 'back');
    assert.deepEqual(await says(p, 'hash', 'page', 'focus'), ['#/week', 'time', 'app:app:Player']);
  }
});

check('a year by its months, each as high as its hours; a bar opens its month with the same picked out', async () => {
  const days = { ...Object.fromEntries(Object.entries(filled(9)).filter(([d]) => d > '2025-12-01' && d < '2026-12-25')), '2026-12-25': ['08:00-09:00 Player entertainment'], '2026-04-30': ['09:00-19:00 Player entertainment'] };
  for (const d in days) if (d.startsWith('2026-03') || (d.startsWith('2026-04') && d !== '2026-04-30')) delete days[d];
  const of = (month, app) => Object.entries(days).filter(([d]) => d.startsWith(month)).reduce((n, [, xs]) => n + minutes(xs, app), 0), months = Array.from({ length: 12 }, (_, i) => `2026-${String(i + 1).padStart(2, '0')}`);
  const long = (n) => (n >= 60 ? `${Math.round(n / 60)}小时` : n ? `${n}分` : '—');
  const p = await past('#/year', { first: '2025-12-02', days }), total = months.map((m) => of(m));
  let v = await view(p);
  assert.deepEqual(v.ticks, months.map((m, i) => `${i + 1}月${long(total[i])}`));
  assert.deepEqual([v.bars[2], v.heights[2], v.bars[3]], ['-', 0, '2026年4月 10小时，Player 10小时']);
  const scale = Math.max(...v.heights) / Math.max(...total);
  for (const [i, n] of total.entries()) assert.ok(Math.abs(v.heights[i] - n * scale) <= 1, `${months[i]}: ${v.heights[i]} for ${n}`);
  // At a glance on what: the icon of the app used most, over a bar too low to hold it.
  assert.deepEqual(await p.locator('.bars li').evaluateAll((xs) => xs.map((x) => (x.querySelector('.fill .tile')?.dataset.app ?? '-') + (x.querySelector('.short') ? ' above' : ''))), total.map((n, i) => (!n ? '-' : i === 3 ? 'Player above' : 'Code-Studio')));
  await press(p, 'cat:Entertainment');
  const own = months.map((m) => of(m, 'Player') + of(m, 'Browser')), dark = await p.locator('.fill').evaluateAll((xs) => xs.map((x) => (x.querySelector('i').offsetHeight / x.offsetHeight) * 100));
  v = await view(p);
  assert.deepEqual(v.ticks, months.map((m, i) => `${i + 1}月${long(own[i])}`));
  for (const [i, n] of own.filter((_, i) => total[i]).entries()) assert.ok(Math.abs(dark[i] - (n / total.filter(Boolean)[i]) * 100) < 2, `${dark}`);
  const n = v.entries;
  await press(p, 'bar:2026-06-01');
  assert.deepEqual(await says(p, 'hash', 'name', 'cat', 'focus', 'entries'), ['#/month/2026-06-30', '2026年6月', 'Entertainment', 'by:month', n + 1]);
  await p.goBack();
  await still(p);
  assert.deepEqual(await says(p, 'hash', 'cat', 'focus'), ['#/year', 'Entertainment', 'bar:2026-06-01']);
  // Its last month is the present one.
  await press(p, 'bar:2026-12-01');
  assert.deepEqual(await says(p, 'hash', 'name'), ['#/month', '这个月2026年12月']);
  // The year before has all twelve of its own, most of them from before the first day.
  await p.goBack();
  await still(p);
  await press(p, 'cat:');
  await press(p, 'prev');
  v = await view(p);
  const last = of('2025-12');
  assert.deepEqual([v.hash, v.name, v.head, v.here, v.ticks[10], v.can], ['#/year/2025-12-25', '去年2025年', `${Math.floor(last / 60)}小时${last % 60}分`, null, '11月—', [false, true]]);
});

// ---------- from one to the other ----------

check('one step at a time, as far as there are records; address, history and reload agree', async () => {
  const p = await past('#/week'), n = (await view(p)).entries;
  assert.deepEqual([(await view(p)).can, await p.locator('[data-fk=now]').count()], [[true, false], 0]);
  for (const [name, hash] of [['上周12月14日到20日', '#/week/2026-12-18'], ['12月7日到13日', '#/week/2026-12-11'], ['11月30日到12月6日', '#/week/2026-12-04']]) { await press(p, 'prev'); assert.deepEqual(await says(p, 'name', 'hash'), [name, hash]); }
  // That week holds the first day; the focus goes on to the other arrow.
  assert.deepEqual(await says(p, 'can', 'focus', 'head', 'delta'), [[false, true], 'next', '4小时', null]);
  assert.equal((await view(p)).marked.length, 6);
  await press(p, 'next');
  assert.deepEqual(await says(p, 'name', 'head', 'rows', 'cats', 'focus'), ['12月7日到13日', '没有记录', [], [], 'next']);
  await shot(p, 'span-week-empty-1280.png');
  await press(p, 'now');
  assert.deepEqual([await says(p, 'name', 'hash', 'focus'), await p.locator('[data-fk=now]').count()], [['这周12月21日到27日', '#/week', 'prev'], 0]);
  // Another span around the same day.
  await press(p, 'prev');
  await press(p, 'by:month');
  assert.deepEqual(await says(p, 'name', 'head', 'entries'), ['这个月2026年12月', '18小时', n], 'looking around leaves one entry');
  await press(p, 'by:day');
  assert.deepEqual(await says(p, 'name', 'head'), ['12月18日周五', '2小时']);
  for (const [ask, get, head] of [['#/month/2026-12-24', '#/month/2026-12-24', '18小时'], ['#/week/2026-12-17', '#/week/2026-12-17', '6小时'], ['#/week/2020-01-01', '#/week/2026-12-01', '4小时'], ['#/year/2031-01-01', '#/year', '18小时'], ['#/week/2026-02-30', '#/week', '8小时']]) {
    const q = await past(ask);
    assert.deepEqual(await says(q, 'hash', 'head'), [get, head], ask);
  }
});

check('a day opens from its bar and from its square, and back leads to where it was opened', async () => {
  const p = await past('#/week');
  await press(p, 'cat:Entertainment');
  const n = (await view(p)).entries;
  await press(p, 'bar:2026-12-23');
  assert.deepEqual(await says(p, 'hash', 'name', 'head', 'cat', 'focus', 'entries'), ['#/day/2026-12-23', '12月23日周三', '2小时', 'Entertainment', 'by:day', n + 1]);
  await p.goBack();
  await still(p);
  assert.deepEqual(await says(p, 'hash', 'focus', 'head', 'cat'), ['#/week', 'bar:2026-12-23', '2小时30分', 'Entertainment']);
  await press(p, 'sq:2026-12-20');
  assert.deepEqual(await says(p, 'hash', 'line'), ['#/day/2026-12-20', ['10:00Player1小时']]);
  // On to the app, and all the way back.
  await press(p, 'it:1797732000');
  assert.deepEqual(await says(p, 'page', 'self', 'hash'), ['app', 'Player', '#/app/day/2026-12-20']);
  await press(p, 'back');
  assert.deepEqual(await says(p, 'hash', 'focus'), ['#/day/2026-12-20', 'it:1797732000']);
  await p.goBack();
  await still(p);
  assert.deepEqual(await says(p, 'hash', 'focus'), ['#/week', 'sq:2026-12-20']);
  // A square without use opens its day as well.
  await press(p, 'sq:2026-12-22');
  assert.deepEqual(await says(p, 'name', 'head', 'rows'), ['12月22日周二', '没有记录', []]);
});

check('the squares are one stop for Tab, the arrow keys go over them and each tells its day', async () => {
  const p = await past('#/week'), stops = () => p.locator('.cells .sq[tabindex="0"]').evaluateAll((xs) => xs.map((x) => x.dataset.fk.slice(3))), told = async () => ((await p.locator('.tip.show').count()) ? (await p.locator('.tip.show p').first().innerText()).replace(/\s/g, '') : null);
  assert.deepEqual(await stops(), ['2026-12-25']);
  await p.locator('.rank .row').last().focus();
  await p.keyboard.press('Tab');
  assert.equal(await focusKey(p), 'sq:2026-12-25');
  for (const [key, day, tip] of [['ArrowUp', '24', '12月24日周四1小时30分'], ['ArrowLeft', '17', '12月17日周四没用过'], ['ArrowDown', '18', '12月18日周五2小时'], ['ArrowRight', '25', '12月25日周五1小时10分'], ['ArrowRight', '25', '12月25日周五1小时10分'], ['ArrowDown', '25', '12月25日周五1小时10分'],
    ['ArrowLeft', '18', '12月18日周五2小时'], ['ArrowLeft', '11', '12月11日周五没用过'], ['ArrowLeft', '04', '12月4日周五没用过'], ['ArrowLeft', '04', '12月4日周五没用过']]) {
    await p.keyboard.press(key);
    assert.deepEqual([await focusKey(p), await stops(), await told()], [`sq:2026-12-${day}`, [`2026-12-${day}`], tip], key);
  }
  await p.keyboard.press('Tab');
  assert.notEqual((await focusKey(p))?.slice(0, 3), 'sq:');
  await p.keyboard.press('Shift+Tab');
  assert.equal(await focusKey(p), 'sq:2026-12-04', 'Tab comes back to the same square');
  // New data under it: the focus and the one stop stay.
  await p.evaluate(() => { z.data['2026-12-04'] = ['09:00-10:00 Editor work']; announce(['2026-12-04']); });
  await p.locator('[data-fk="sq:2026-12-04"][data-l="2"]').waitFor();
  assert.deepEqual([await focusKey(p), await stops(), await told()], ['sq:2026-12-04', ['2026-12-04'], '12月4日周五1小时']);
  await p.keyboard.press('Enter');
  await still(p);
  assert.equal((await view(p)).head, '1小时');
  await p.goBack();
  await still(p);
  assert.deepEqual([await focusKey(p), await stops()], ['sq:2026-12-04', ['2026-12-04']]);
});

// ---------- reading, failing, changing ----------

check('while a span is read, what is known is shown and nothing is made up', async () => {
  // All sums in one answer: until it is there the page says only that.
  let p = await past('#/week', { hold: true }), v = await view(p);
  assert.deepEqual([v.head, v.bars, v.rows, v.squares, v.name, v.ticks[0]], ['', Array(7).fill('-'), [], 0, '这周12月21日到27日', '周一']);
  await shot(p, 'span-reading-1280.png', false);
  await p.click('[data-fk="by:year"]');
  v = await view(p);
  assert.deepEqual([v.head, v.bars, v.ticks.join()], ['', Array(12).fill('-'), Array.from({ length: 12 }, (_, i) => `${i + 1}月`).join()]);
  await p.click('[data-fk="by:week"]');
  // Turning meanwhile asks for nothing twice; the arrow keeps the focus.
  await p.click('[data-fk=prev]');
  assert.deepEqual(await says(p, 'head', 'focus'), ['', 'prev']);
  await free(p);
  await still(p);
  assert.deepEqual(await says(p, 'head', 'focus'), ['6小时', 'prev']);
  await p.click('[data-fk=now]');
  assert.equal((await view(p)).head, '8小时', 'read already');

  // Day by day, the newest first: the week and the one before are there while the half year is still to come.
  p = await past('#/week', { hold: true, sums: false });
  await p.evaluate(async () => {
    const pause = (ms) => new Promise((r) => setTimeout(r, ms));
    while (z.reads.at(-1) !== '2026-12-14') { window.free(z.queue[0]?.what ?? '', undefined, 'first'); await pause(0); }
    // What has been read is shown every third of a second.
    await pause(320);
    window.free('2026-12-14', undefined, 'first');
  });
  await settled(p);
  v = await view(p);
  assert.deepEqual([v.head, v.delta, v.levels['12-14'], await p.locator('.cells .sq[data-tip$="正在读取"]').count()], ['8小时', '比上周这时候多4小时', 4, 13]);
  await free(p);
  await still(p);
  assert.equal((await view(p)).levels['12-02'], 5);
  // Every day once, and nothing before the first; today and last Friday once more, whole.
  const all = await reads(p), once = [...new Set(all)];
  assert.deepEqual([once.length, once[0], all.length - once.length], [25, '2026-12-01', 2]);
});

for (const sums of [true, false]) check(`a failed reading says so, is tried again by the button and by the next look, and keeps what was read: ${sums ? 'sums' : 'whole days'}`, async () => {
  const p = await past('#/week', { sums, hold: true });
  await free(p, null, false);
  await p.evaluate(() => { z.fail = true; });
  for (let i = 0; i < 30 && (await held(p)).length; i++) await free(p, null, false);
  await p.locator('[data-act=retry]').waitFor();
  let v = await view(p);
  assert.deepEqual([v.head, v.rows, v.squares], ['没读出来', [], 0]);
  assert.ok(!(await p.content()).includes('secret words'));
  if (sums) await shot(p, 'span-failed-1280.png', false);
  await p.click('[data-act=retry]');
  await p.waitForTimeout(100);
  await p.locator('[data-act=retry]').waitFor();
  assert.deepEqual(await says(p, 'head', 'focus'), ['没读出来', 'retry']);
  await p.evaluate(() => { z.fail = null; });
  await p.click('[data-act=retry]');
  await still(p);
  v = await view(p);
  assert.deepEqual([v.head, v.focus, v.squares, await p.locator('[data-act=retry]').count()], ['8小时', 'by:week', 25, 0]);
  // What is read already stays when a later reading fails.
  await p.evaluate(() => { z.fail = true; z.data['2026-12-25'] = ['08:00-16:00 Editor work']; announce(['2026-12-25']); });
  await p.locator('.past [data-act=retry]').waitFor();
  assert.equal((await view(p)).head, '8小时');
  assert.match(await p.locator('.past').innerText(), /有几天没读出来/);
  if (sums) await shot(p, 'span-some-failed-1280.png');
  await p.evaluate(() => { z.fail = null; refresh(); });
  await p.locator('.past [data-act=retry]').waitFor({ state: 'detached' });
  assert.equal((await view(p)).head, '14小时50分');
});

check('new data changes the numbers and asks only for its own days; what is shown stays meanwhile', async () => {
  const p = await past('#/month');
  await press(p, 'cat:Work');
  await p.evaluate(() => { z.reads = []; z.hold = true; z.data['2026-12-09'] = ['20:00-22:00 Editor work']; announce(['2026-12-09']); });
  assert.deepEqual(await says(p, 'head', 'squares'), ['13小时', 25]);
  await free(p);
  await p.locator('[data-fk="bar:2026-12-09"]').waitFor();
  assert.deepEqual([await says(p, 'head', 'cat', 'focus'), (await view(p)).levels['12-09'], await reads(p)], [['15小时', 'Work', 'cat:Work'], 2, ['2026-12-09 2026-12-09']]);
  await press(p, 'cat:');
  // Another category for everything: all is read again, the old numbers stay until then.
  await p.evaluate(() => { z.reads = []; z.hold = true; for (const d in z.data) z.data[d] = z.data[d].map((x) => x.replace('Editor work', 'Editor study')); announce('all'); });
  let v = await view(p);
  assert.deepEqual([v.head, v.cats[1]], ['20小时', '工作75%']);
  await free(p);
  await p.locator('[data-fk="cat:Study"]').waitFor();
  await still(p);
  v = await view(p);
  assert.deepEqual([v.head, v.cats.slice(0, 2)], ['20小时', ['全部', '学习80%']]);
  // Today is read once more after that; it may have grown meanwhile.
  assert.deepEqual((await reads(p)).filter((x) => x.includes(' ')), ['2026-12-01 2026-12-25', '2026-12-25 2026-12-25']);
});

check('over midnight, into another week, month and year; what was turned to stays', async () => {
  const p = await past('#/week', { iso: '2026-12-26T23:59:00+08:00' }), to = async (iso) => { await move(p, { iso }); await still(p); return view(p); };
  let v = await view(p);
  assert.deepEqual([v.name, v.head, v.ticks[5], v.ticks[6]], ['这周12月21日到27日', '9小时', '周六—', '周日']);
  v = await to('2026-12-27T00:01:00+08:00');
  assert.deepEqual([v.name, v.head, v.ticks[6], v.marked.length], ['这周12月21日到27日', '9小时', '周日—', 7]);
  v = await to('2026-12-28T00:01:00+08:00');
  assert.deepEqual([v.name, v.head, v.hash], ['这周12月28日到1月3日', '还没有记录', '#/week']);
  await press(p, 'prev');
  // A month later it is still that week, now under its dates.
  v = await to('2027-01-28T10:00:00+08:00');
  assert.deepEqual([v.name, v.head, v.hash], ['2026年12月21日到27日', '9小时', '#/week/2026-12-21']);
  await press(p, 'by:month');
  assert.deepEqual(await says(p, 'name', 'head'), ['上个月2026年12月', '19小时']);
  await press(p, 'next');
  assert.deepEqual(await says(p, 'name', 'head', 'hash'), ['这个月2027年1月', '还没有记录', '#/month']);
  await press(p, 'by:year');
  assert.deepEqual(await says(p, 'name', 'head', 'can'), ['今年2027年', '还没有记录', [true, false]]);
  await press(p, 'prev');
  assert.deepEqual(await says(p, 'name', 'head', 'hash'), ['去年2026年', '19小时', '#/year/2026-12-01']);
});

check('without a source, and before anything was used', async () => {
  let p = await page();
  await p.goto(`${origin}/#/year`);
  for (const [by, n] of [['year', 12], ['week', 7], ['day', 18]]) {
    await click(p, `by:${by}`);
    assert.deepEqual(await says(p, 'head', 'bars', 'rows', 'can'), ['还没有连接数据', Array(n).fill('-'), [], [false, false]], by);
    await noOverflow(p);
  }
  for (const by of ['week', 'month', 'year']) {
    p = await past(`#/${by}`, { first: '2026-12-25', days: {} });
    assert.deepEqual([await says(p, 'head', 'rows', 'cats', 'can'), (await view(p)).squares], [['还没有记录', [], [], [false, false]], 1], by);
    await noOverflow(p);
    await shot(p, `span-${by}-new-1280.png`, false);
    // The first minutes of the first day.
    await p.evaluate(() => { z.data['2026-12-25'] = ['15:55-16:00 Editor work']; announce(['2026-12-25']); });
    await p.locator('.rank .row').waitFor();
    assert.deepEqual(await says(p, 'head', 'rows', 'levels'), ['5分', ['Editor5分'], { '12-25': 4 }], by);
  }
});

// ---------- nothing covers another ----------

/** What lies over something else, is cut off or uneven as the page is drawn. */
const untidy = () => {
  const bad = [], all = (s) => [...document.querySelectorAll(s)], box = (e) => e.getBoundingClientRect(), over = (a, b) => a.left < b.right - 0.5 && b.left < a.right - 0.5 && a.top < b.bottom - 0.5 && b.top < a.bottom - 0.5;
  const seen = (e) => { const r = box(e), c = getComputedStyle(e); return r.width > 0 && r.height > 0 && c.visibility === 'visible' && c.display !== 'none'; };
  /** Where the letters themselves are: on the lines of their box, and not where that cuts them off. */
  const ink = (e) => {
    const r = document.createRange(), b = box(e), cut = getComputedStyle(e).overflowX !== 'visible';
    r.selectNodeContents(e);
    const { left, right, top, bottom } = r.getBoundingClientRect();
    return { left: cut ? Math.max(left, b.left) : left, right: cut ? Math.min(right, b.right) : right, top: Math.max(top, b.top), bottom: Math.min(bottom, b.bottom) };
  };
  const say = (what, e) => bad.push(`${what}: ${e.textContent.trim().slice(0, 24)}`);
  const words = all('.scene h1 > *, .date > *, .self > *').filter(seen), bars = all('.fill').filter(seen);
  for (const m of all('.now .orb').filter(seen)) {
    if (box(m).left < 0 || box(m).right > innerWidth) say('the sun outside', m);
    for (const w of words) if (over(box(m), ink(w))) say('the sun over words', w);
  }
  for (const w of words) for (const b of bars) if (over(ink(w), box(b))) say('words over a bar', w);
  for (const w of all('.rule span').filter(seen)) for (const b of bars) if (over(ink(w), box(b))) say('a line’s words under a bar', w);
  // Side by side in one row, clear of one another.
  for (const row of ['.by-day .tick, .by-month .tick', '.by-week .tick', '.by-year .tick', '.tick small', '.months > *', '.scale span', '.date > *', '.tabs button', '.self > *']) {
    const xs = all(row).filter(seen).map((e) => [e, ink(e)]);
    for (const [i, [e, r]] of xs.entries()) for (const [, o] of xs.slice(i + 1, i + 4)) if (over(r, o)) say(`${row} touches the next`, e);
  }
  const under = all('.tick small').filter(seen).map(ink);
  for (const [i, r] of under.entries()) if (i && r.left - under[i - 1].right < 6) bad.push(`the hours of column ${i} and the next are ${(r.left - under[i - 1].right).toFixed(1)} apart`);
  for (const li of all('.row, .it')) { const xs = [...li.children].filter(seen); for (const [i, a] of xs.entries()) for (const b of xs.slice(i + 1)) if (over(ink(a), ink(b)) && !a.matches('.name')) say('touches', li); }
  for (const e of all('h2, .dur, .rest, .delta')) if (seen(e) && e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).display !== 'inline') say('cut off', e);
  // As laid out: the days outside the span are only drawn smaller.
  const cells = all('.cells .sq'), wide = cells.map((e) => parseFloat(getComputedStyle(e).width));
  if (new Set(wide.map((w) => w.toFixed(3))).size !== 1 || wide[0] !== Math.round(wide[0]) || cells.some((e) => Math.abs(e.offsetWidth - e.offsetHeight) > 0.01)) bad.push(`squares of ${[...new Set(wide.map((w) => w.toFixed(2)))]}`);
  if (wide[0] < 4) bad.push('squares too small to see');
  const cols = new Set(cells.map((e) => e.offsetLeft)).size, wall = document.querySelector('.wall')?.getBoundingClientRect(), last = document.querySelector('.cells')?.getBoundingClientRect().right;
  for (const m of all('.months > *')) if (ink(m).right > wall.right + 1) say('a month beyond the wall', m);
  // Half a year fills the width; a few weeks leave room rather than grow.
  if (cols > 27) bad.push(`${cols} columns of squares`);
  if (last > wall.right + 0.5 || (cols >= 26 && last < wall.right - cols)) bad.push(`squares end ${last - wall.right} from the edge`);
  if (wide[0] > (wall.width - 24) / 18) bad.push(`squares of ${wide[0]} in ${wall.width}`);
  return bad;
};

for (const [width, height] of [[1280, 769], [1920, 1040], [720, 560], [860, 680], [1000, 700], [700, 600], [640, 800], [420, 900], [320, 700]]) check(`nothing covers or cuts anything, whatever day it is: ${width}×${height}`, async () => {
  const p = await past('#/week', { first: '2025-12-02', days: {} }, { width, height });
  // The window's own styles must leave the page alone.
  await p.addStyleTag({ url: `${origin}/desktop/desktop.css` });
  await p.evaluate(`window.untidy = ${untidy}; document.fonts.ready.then(() => 0)`);
  // The last ones are of someone who began on the 21st.
  const states = [...['21', '22', '23', '24', '25', '26', '27'].map((d, i) => ['week', `2026-12-${d}T${i % 2 ? '10:40' : '21:10'}`]), ...['01', '02', '06', '11', '16', '21', '26', '30', '31'].map((d) => ['month', `2026-12-${d}T15:00`]), ['year', '2026-12-25T11:00'], ['year', '2027-01-02T23:30'], ['week/2026-12-07', '2026-12-25T11:00'], ['month/2026-02-10', '2026-12-25T11:00'], ['year/2025-12-31', '2026-12-25T11:00'],
    // Ranges: a few days, weeks of them, weeks, months, years, and one that nothing can be compared with.
    ['range/2026-12-23_2026-12-25', '2026-12-25T11:00'], ['range/2026-11-12_2026-12-24', '2026-12-25T23:50'], ['range/2026-07-08_2026-12-25', '2026-12-25T11:00'], ['range/2025-12-10_2026-12-24', '2026-12-25T11:00'], ['range/2025-12-02_2025-12-20', '2026-12-25T11:00'],
    ...['21', '23', '26'].map((d) => ['week', `2026-12-${d}T23:50`, '2026-12-21']), ['month', '2026-12-26T23:50', '2026-12-21'], ['year', '2026-12-26T23:50', '2026-12-21']];
  for (const long of [1.5, 7, 14.5]) {
    const bad = await p.evaluate(async ([states, days]) => {
      z.data = days;
      const out = [], drawn = async (sel) => { for (let i = 0; i < 400 && (document.querySelector('[aria-busy=true], .cells .sq[data-tip$="正在读取"]') || !document.querySelector(sel) || !document.querySelector('.cells')); i++) await new Promise((r) => setTimeout(r, 5)); };
      for (const [what, at, first] of states) for (const pick of ['', 'a category', 'an app', 'one used little']) {
        if (!pick) {
          z.first = first ?? '2025-12-02';
          z.ms = Date.parse(`${at}:00+08:00`);
          history.replaceState(null, '', `#/${what}`);
          start();
          await drawn('main.time');
        } else if (pick === 'a category') document.querySelector('.tabs button:nth-child(2)')?.click();
        else {
          if (pick === 'one used little') { app.back(); await drawn('main.time'); document.querySelector('.tabs button')?.click(); }
          const rows = document.querySelectorAll('.rank .row');
          if (!rows.length) continue;
          rows[pick === 'an app' ? 0 : rows.length - 1].click();
          await drawn('main.app');
        }
        const bad = untidy();
        if (bad.length) out.push(`${what} at ${at}${pick && `, ${pick}`}: ${[...new Set(bad)].slice(0, 3).join('; ')}`);
      }
      return out;
    }, [states, filled(long)]);
    assert.deepEqual(bad.slice(0, 6), [], `${long} hours a day: ${bad.length} of ${states.length * 4}`);
    await noOverflow(p);
  }
});

for (const [width, height] of [[1280, 769], [720, 560], [420, 800]]) check(`what bars, squares and hours tell: ${width}`, async () => {
  const days = { ...Object.fromEntries(Object.entries(filled(7)).filter(([d]) => d < '2026-12-14')), ...HISTORY }, p = await past('#/week', { first: '2025-12-02', days }, { width, height });
  const tells = async (sel, want) => {
    const spot = p.locator(sel).first();
    await spot.scrollIntoViewIfNeeded();
    await spot.hover({ force: true });
    await p.locator('.tip.show').waitFor();
    assert.match((await p.locator('.tip.show').innerText()).replace(/\s+/g, ' ').trim(), want, sel);
  };
  await tells('[data-fk="bar:2026-12-21"]', /^12月21日 周一 2 小时 20 分 Editor 2 小时 Chat 20 分钟$/);
  await tells('.cells .sq:first-child', /^6月29日 周一 /);
  await tells('.cells .sq:last-child', /^12月25日 周五 1 小时 10 分/);
  await press(p, 'by:month');
  await tells('.bars li:first-child .bar', /^12月1日 周二 /);
  await tells('.usual .hits i:nth-child(10)', /^9 点到 10 点 平均 工作日 .+ 周末 .+ 周一 .+ 周日 /);
  await press(p, 'by:year');
  await tells('.bars li:nth-child(6) .bar', /^2026年6月 \d+ 小时 (\d+ 分 )?Code-Studio /);
  // Scrolled away from under the mouse it is told no more.
  await p.mouse.wheel(0, -5000);
  await p.waitForFunction(() => document.querySelector('#root').scrollTop === 0);
  await p.mouse.move(width / 2, 4);
  await p.locator('.tip:not(.show)').waitFor({ state: 'attached' });
});

// A month that is further on than the one before is long is compared with all of it, and no moment of that one is named.
for (const [name, today, zh, en] of [
  ['the 31st against a month of 30 days', '2026-12-31', '比上个月多 2 小时', '2 h more than last month'],
  ['30 March against February', '2027-03-30', '比上个月多 2 小时', '2 h more than last month'],
  ['the 30th against a month of 30 days', '2026-12-30', '比上个月这时候多 2 小时', '2 h more than this time last month'],
  ['a day within the month', '2026-12-15', '比上个月这时候多 2 小时', '2 h more than this time last month'],
]) check(`the sentence beside the total names this time only where the month before is cut there: ${name}`, async () => {
  const month = today.slice(0, 7), before = new Date(Date.UTC(Number(today.slice(0, 4)), Number(today.slice(5, 7)) - 2, 1)).toISOString().slice(0, 7);
  const p = await past('#/month', { iso: `${today}T16:00:00+08:00`, first: `${before}-01`, days: { [`${before}-10`]: ['09:00-10:00 Editor work'], [`${month}-10`]: ['09:00-12:00 Editor work'] } });
  assert.equal(await text(p, '.delta'), zh);
  await p.evaluate(async () => (await import('/i18n/lang.js')).setLanguage('en'));
  await p.locator('.delta', { hasText: 'month' }).waitFor();
  assert.equal(await text(p, '.delta'), en);
});

check('a day without any record says so and compares nothing', async () => {
  for (const [hash, head] of [['', '还没有记录'], ['#/day/2026-12-22', '没有记录'], ['#/range/2026-12-21_2026-12-22', '没有记录']]) {
    const p = await past(hash, { iso: '2026-12-25T16:00:00+08:00', days: { '2026-12-19': ['09:00-18:00 Editor work'], '2026-12-24': ['09:00-18:00 Editor work'] } });
    assert.deepEqual(await says(p, 'head', 'delta'), [head, null], hash);
  }
});

check('a part of a range that is looked into does not replace the range that was picked', async () => {
  const p = await past('#/range/2026-10-10_2026-12-24', { days: { ...HISTORY, '2026-10-10': ['09:00-10:00 Editor work'] }, first: '2025-10-01' });
  await p.locator('.bars li:first-child .bar').click();
  await still(p);
  const part = (await view(p)).hash;
  assert.match(part, /^#\/range\/2026-10-10_2026-10-1\d$/);
  await press(p, 'by:week');
  await press(p, 'by:range');
  assert.equal((await view(p)).hash, '#/range/2026-10-10_2026-12-24');
});

check('a chart over several years names the year of its first column', async () => {
  const p = await past('#/range/2025-03-15_2026-12-24', { first: '2025-03-01' });
  const v = await view(p);
  assert.match(v.ticks[0], /^2025年/);
});

check('a day of the week that the span does not have is left out, not called unused', async () => {
  // Wednesday the 2nd: of the month only Tuesday the 1st is over.
  const p = await past('#/month', { iso: '2026-12-02T16:00:00+08:00', days: { '2026-12-01': ['09:00-10:00 Editor work'], '2026-12-02': ['09:00-10:00 Editor work'] } });
  const tip = await p.locator('.usual .hits i').nth(9).getAttribute('data-tip');
  assert.deepEqual(tip.split('\n'), ['9 点到 10 点\t平均', '工作日\t1 小时', '周二\t1 小时']);
  assert.equal(await p.locator('.usual .line.end').count(), 0);
  assert.equal(await p.locator('.usual b.end').count(), 0);
});

check('the header tells only the date; the one with today in it is marked and has no arrow onwards', async () => {
  const p = await past('#/day', { first: '2025-12-02', days: HISTORY });
  const told = () => p.evaluate(() => {
    const which = document.querySelector('.which'), next = document.querySelector('[data-fk=next]'), at = (e) => Math.round(e.getBoundingClientRect().left);
    return { seen: [...which.children].filter((x) => !x.matches('.sr')).map((x) => x.textContent).join(' '), said: which.querySelector('.sr')?.textContent ?? null,
      current: which.matches('.current'), bold: Number(getComputedStyle(which.querySelector('b')).fontWeight) >= 700, dot: getComputedStyle(which, '::after').content !== 'none',
      next: getComputedStyle(next).visibility, back: !!document.querySelector('[data-fk=now]'), at: [at(document.querySelector('[data-fk=prev]')), at(next)] };
  });
  for (const [by, date, word, before, earlier] of [['day', '12月25日 周五', '今天', '12月24日 周四', '昨天'], ['week', '12月21日到27日', '这周', '12月14日到20日', '上周'], ['month', '2026年12月', '这个月', '2026年11月', '上个月'], ['year', '2026年', '今年', '2025年', '去年']]) {
    await press(p, `by:${by}`);
    const here = await told();
    assert.deepEqual({ ...here, at: 0 }, { seen: date, said: word, current: true, bold: true, dot: true, next: 'hidden', back: false, at: 0 }, by);
    await press(p, 'prev');
    const then = await told();
    assert.deepEqual({ ...then, at: 0 }, { seen: before, said: earlier, current: false, bold: false, dot: false, next: 'visible', back: true, at: 0 }, by);
    // Its place was kept: nothing moved when the arrow came.
    assert.deepEqual(then.at, here.at, by);
    await press(p, 'now');
  }
  // A range is marked only when today is in it.
  for (const [hash, current] of [['#/range/2026-12-21_2026-12-25', true], ['#/range/2026-12-14_2026-12-18', false]]) {
    await p.evaluate((h) => { location.hash = h; }, hash);
    await p.waitForFunction((c) => document.querySelector('.which.of-range')?.matches('.current') === c, current);
    const v = await told();
    assert.deepEqual([v.said, v.current, v.next, v.back], [null, current, current ? 'hidden' : 'visible', !current], hash);
  }
});
