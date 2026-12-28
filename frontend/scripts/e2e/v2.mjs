// Days of version 2 (src/data/v2.ts). Each has the clock of its own zone, with
// 25 hours or a midnight that comes twice, and the host's zone rule may change
// under an open page.
import { noOverflow } from '../lab.mjs';
import { free, held, host, move, reads } from './host.mjs';
import { assert, at, check, files, focusKey, origin, page, press, says, settled, shot, text, unfold, view } from './lab.mjs';

const calls = (p) => p.evaluate(() => ({ ...z.calls }));
/** "用了多久" of these hours, null for one without any. */
const hours = (v, ...xs) => xs.map((h) => v.bars.find((b) => b.startsWith(`${h}点到`))?.split('，')[0].split(' ')[1] ?? null);
/** Everything a viewer reads on a page, places and sizes included. */
const everything = (p) => p.evaluate(() => JSON.stringify([document.querySelector('#app').innerText,
  ...[...document.querySelectorAll('#app [style]')].map((x) => x.getAttribute('style')), ...[...document.querySelectorAll('#app [aria-label], #app [data-tip]')].map((x) => [x.getAttribute('aria-label'), x.dataset.tip])]));
/** Without the light, which is that of the viewer's own clock. */
const still = { reducedMotion: 'reduce' };

for (const [width, extra] of [[1280, {}], [420, {}], [360, still], [320, still]]) check(`a day of 25 hours goes by its own clock, whoever looks at it: ${width}`, async () => {
  const told = [];
  for (const tz of ['Asia/Shanghai', 'America/Los_Angeles']) {
    const p = await host('v2', { wall: '2026-11-01T20:00:00' }, { width, tz, ...extra }), v = await view(p);
    // Half past midnight in summer time to half past three in winter time are four hours; one o'clock comes twice and holds two of them.
    assert.deepEqual([v.name, v.head, v.here, hours(v, 0, 1, 2, 3, 9), v.rules, v.line], ['今天11月1日周日', '4小时20分', '20点', ['30分钟', '2小时', '1小时', '30分钟', '20分钟'], ['30分', '60分', '90分', '120分'], ['09:00BlueOrbit20分', '00:30InkbirdLab4小时']]);
    await noOverflow(p);
    const home = await everything(p);
    if (tz === 'Asia/Shanghai') await shot(p, `v2-day-${width}.png`);
    await p.click('.rank .row');
    await at(p, 'app');
    assert.deepEqual(await says(p, 'self', 'head', 'uses'), ['InkbirdLab', '4小时', '1次']);
    assert.deepEqual((await view(p)).rows, ['00:30–03:304小时']);
    await noOverflow(p);
    told.push([home, await everything(p)]);
  }
  assert.deepEqual(told[0], told[1], 'the same for both viewers');
});

check('one today() and one look at the marker each time, however many days are kept; a V1 host is asked for every one', async () => {
  const each = async (v1) => {
    const p = await host('v2', { wall: '2026-12-17T12:00:00', zone: 'Asia/Shanghai', first: '2025-12-01', v1 }), out = [];
    for (const back of [3, 40]) {
      for (let i = 0; i < back; i++) await press(p, 'prev');
      await move(p);
      await p.waitForTimeout(50);
      out.push(await calls(p));
    }
    return out;
  };
  const [v2, v1] = await Promise.all([each(false), each(true)]);
  assert.deepEqual(v2, [{ today: 1, rules: 1 }, { today: 1, rules: 1 }]);
  assert.ok(v1[1].today > v1[0].today * 5 && v1[0].today > 100, JSON.stringify(v1));
});

// New York and Havana agree on 10 March 2025 and on where every day around it begins, but not on which hour of 9 March was left out.
for (const [late, width] of [['good', 360], ['failed', 1280]]) check(`another zone rule with the same today and the same days drops all that was read; late ${late} answers under the old one change nothing`, async () => {
  const p = await host('v2', { wall: '2025-03-10T20:00:00' }, { width });
  await press(p, 'prev');
  await press(p, 'cat:Work');
  let v = await view(p);
  assert.deepEqual([v.head, hours(v, 0, 1, 2, 3)], ['2小时', ['30分钟', '1小时', null, '30分钟']], 'New York has no two o’clock that day');
  await move(p, { bump: true, hold: ['2025-03-08', '2025-03-09'] });
  await move(p, { zone: 'America/Havana' });
  assert.deepEqual([await reads(p), await calls(p), (await held(p)).length], [['2025-03-08', '2025-03-09'], { today: 1, rules: 1 }, 4], 'each day shown is asked for once');
  for (const which of ['last', 'first']) for (const d of ['2025-03-09', '2025-03-08']) await free(p, d, which === 'last' || late === 'good', which);
  v = await view(p);
  assert.deepEqual([v.head, hours(v, 0, 1, 2, 3), v.cat, v.delta], ['2小时30分', [null, '1小时', '1小时', '30分钟'], 'Work', '比前一天少30分钟'], 'Havana has no midnight that day');
  assert.equal(await p.locator('[data-act=retry]').count(), 0);
  await shot(p, `v2-other-rule-${width}.png`);
});

check('a V1 host has nothing to tell such a change by, which is what the marker is for', async () => {
  const p = await host('v2', { wall: '2025-03-10T20:00:00', v1: true });
  await press(p, 'prev');
  await move(p, { zone: 'America/Havana' });
  await settled(p);
  assert.deepEqual([(await view(p)).head, await reads(p)], ['2小时20分', []]);
});

check('the marker alone moving has what is shown read anew; a rule changed while a read is out drops that answer', async () => {
  const p = await host('v2', { wall: '2025-03-09T20:00:00' });
  await move(p, { bump: true });
  await settled(p);
  assert.deepEqual(await reads(p), ['2025-03-08', '2025-03-09']);
  await press(p, 'by:week');
  await move(p, { bump: true });
  await settled(p);
  await p.waitForTimeout(100);
  const again = await reads(p);
  assert.deepEqual([new Set(again).size, again[0], again.at(-1)], [68, '2025-01-01', '2025-03-09'], 'every day of the squares');
  await press(p, 'by:day');
  // Asked under one rule and answered when the host has moved on, though nobody has looked yet.
  await move(p, { bump: true, hold: ['2025-03-09'] });
  await move(p, { zone: 'America/Havana', hold: null }, true);
  await free(p, '2025-03-09');
  await settled(p);
  assert.deepEqual([(await view(p)).head, (await reads(p)).includes('2025-03-09')], ['2小时50分', true]);
});

for (const [kind, width] of [['nothing', 360], ['a V1 day', 1280], ['a broken day', 420]]) check(`a version 2 host that answers ${kind}: not read, with a way to try again; nothing falls back`, async () => {
  const p = await host('v2', { wall: '2026-11-01T20:00:00' }, { width }), d = '2026-11-01';
  await p.evaluate(([kind, d]) => {
    window.whole = z.day(d);
    z.data[d] = kind === 'nothing' ? null : kind === 'a V1 day' ? whole.Snapshot : { ...whole, Keys: { ...whole.Keys, Apps: whole.Keys.Apps.slice(1) } };
    start();
  }, [kind, d]);
  await settled(p);
  assert.equal((await view(p)).head, '没读出来');
  await p.evaluate((d) => { z.data[d] = window.whole; }, d);
  await p.focus('[data-fk=retry]');
  await p.keyboard.press('Enter');
  await settled(p);
  assert.equal((await view(p)).head, '4小时20分');
});

for (const width of [360, 1280]) check(`an app’s page while the rule changes twice: the newest answer counts, the focus stays where the user put it, a failure can be tried again: ${width}`, async () => {
  const p = await host('v2', { wall: '2025-03-09T20:00:00' }, { width }), d = '2025-03-09';
  await p.focus('[data-fk="app:app:Inkbird Lab"]');
  await p.keyboard.press('Enter');
  await at(p, 'app');
  assert.deepEqual((await view(p)).rows, ['00:30–03:302小时']);
  await move(p, { bump: true, hold: [d] });
  await move(p, { zone: 'America/Havana' });
  await p.keyboard.press('Tab');
  const mine = await focusKey(p);
  assert.ok(mine && mine !== 'BODY' && mine !== 'back', String(mine));
  while ((await held(p)).length) await free(p, d, true, 'last');
  assert.deepEqual(await says(p, 'rows', 'focus'), [['01:00–03:302小时30分'], mine]);
  await move(p, { bump: true, hold: null, fail: [d] });
  await p.locator('[data-fk=retry]').waitFor();
  await p.evaluate(() => { z.fail = null; });
  await p.focus('[data-fk=retry]');
  await p.keyboard.press('Enter');
  await settled(p);
  assert.deepEqual((await view(p)).rows, ['01:00–03:302小时30分']);
  // Back and forward read nothing again.
  await move(p, {}, true);
  await p.goBack();
  await at(p, 'time');
  await p.goForward();
  await at(p, 'app');
  assert.deepEqual([(await view(p)).rows, (await reads(p)).filter((x) => x !== d)], [['01:00–03:302小时30分'], []]);
});

check('a clock that goes back over midnight leads to the earlier today, and nothing beyond it is read', async () => {
  const p = await host('v2', { wall: '2026-11-02T00:10:00' });
  assert.equal((await view(p)).name, '今天11月2日周一');
  await move(p, { iso: '2026-11-02T04:50:00Z' });
  await settled(p);
  assert.deepEqual([await says(p, 'name', 'head'), (await view(p)).can, (await reads(p)).includes('2026-11-02')], [['今天11月1日周日', '4小时20分'], [true, false], false]);
});

// On 7 November 2010 the clocks of St John's went back one minute after midnight, so that midnight came twice. These are Go's own days.
const JOHNS = Object.fromEntries(['2010-11-06', '2010-11-07'].map((d) => [d, `v2/zones/America-St_Johns-${d}.json`]));
/** At 00:00:30 of the 7th for the first time, or in its evening. */
async function stJohns(width, evening) {
  const p = await host('v2', { zone: 'America/St_Johns', wall: '2010-11-07T20:00:00', first: '2010-11-01', go: JOHNS }, { width });
  if (!evening) { await p.evaluate(() => { z.ms = 1289097030 * 1000; start(); }); await settled(p); }
  return p;
}

for (const width of [320, 360, 1280]) check(`midnight that comes twice: every second counts once, and the offsets are named: ${width}`, async () => {
  let p = await stJohns(width, true);
  assert.deepEqual(await says(p, 'name', 'head', 'line'), ['今天11月7日周日', '24小时1分', ['00:00Editor24小时', '00:00Editor1分']]);
  assert.equal((await view(p)).bars.length, 24);
  await noOverflow(p);
  await p.click('.rank .row');
  await at(p, 'app');
  assert.deepEqual((await view(p)).rows, ['00:00–24:00UTC−3:3024小时', '00:00–00:01UTC−2:301分'], 'the hour between them is the day before');
  const whole = () => p.locator('.uses .name').evaluateAll((xs) => xs.every((x) => x.scrollWidth <= x.clientWidth));
  assert.ok(await whole());
  await noOverflow(p);
  await shot(p, `v2-st-johns-${width}.png`);
  // Only the day that owns the moment has a present.
  p = await stJohns(width, false);
  assert.deepEqual(await says(p, 'name', 'here', 'orb'), ['今天11月7日周日', '0点', true]);
  await press(p, 'prev');
  assert.deepEqual(await says(p, 'name', 'here', 'orb', 'line'), ['昨天11月6日周六', null, false, ['00:00Editor24小时59分']]);
  await p.focus('.rank .row');
  await p.keyboard.press('Enter');
  await at(p, 'app');
  assert.deepEqual((await view(p)).rows, ['00:00UTC−2:30–24:00UTC−3:3024小时59分']);
  assert.ok(await whole(), 'from when to when is there to the end');
  await noOverflow(p);
});

check('which app or site a time belongs to is up to the keys of the day', async () => {
  const p = await host('v2', { zone: 'Asia/Shanghai', wall: '2026-12-06T20:00:00', first: '2026-12-01', go: { '2026-12-05': 'v2/examples/filtered-sites-2026-12-05.json', '2026-12-06': 'v2/variants/www-app/www-2026-12-06.json', '2026-12-04': 'v2/variants/learn-app/www-2026-12-06.json' } });
  // One of two sites stays with the browser, and it is another one each time.
  const inside = () => view(p).then((v) => [v.rows, v.sites.map((x) => x.replace(/^[A-Z](?=[a-z])/, ''))]);
  await unfold(p, 'Blue Orbit');
  assert.deepEqual(await inside(), [['BlueOrbit30分'], ['learn.example10分', '其他20分']]);
  await p.evaluate(() => { z.data['2026-12-06'] = z.data['2026-12-04']; start(); });
  await settled(p);
  await unfold(p, 'Blue Orbit');
  assert.deepEqual(await inside(), [['BlueOrbit30分'], ['www.learn.example20分', '其他10分']]);
  // Three apps of ten minutes, whose names only differ in how their letters are written.
  await p.evaluate(() => {
    const x = z.data['2026-12-05'];
    x.Targets = [{ Kind: 'app', Name: 'Reader' }, { Kind: 'app', Name: 'Ａpp' }, { Kind: 'app', Name: '𝐀pp' }];
    x.Keys = { Unified: [1, 2, 0], Apps: [1, 2, 0] };
    x.Snapshot.Unified.Ranking = x.Targets.map((t) => ({ ...t, Seconds: 600 }));
    start();
  });
  await press(p, 'prev');
  assert.deepEqual((await view(p)).rows.map((r) => r.slice(0, -3)).sort(), ['Reader', '𝐀pp', 'Ａpp'].sort());
  await press(p, 'cat:Work');
  assert.deepEqual((await view(p)).rows.map((r) => r.slice(0, -3)).sort(), ['𝐀pp', 'Ａpp'].sort());
  await press(p, 'app:app:𝐀pp');
  assert.deepEqual(await says(p, 'self', 'rows'), ['𝐀pp', ['09:10–09:2010分']]);
});

check('files of both versions side by side; &v=2 takes neither a V1 file nor a missing one', async () => {
  const p = await page(1280), week = files('v2/week', '2026-12-08T12:00', '&first=2026-11-30'), day = async (d, more = '') => { await p.goto('about:blank'); await p.goto(`${week}${more}${d ? `#/day/${d}` : ''}`); await settled(p); return says(p, 'head', 'rows'); };
  assert.deepEqual(await day(), ['30分', ['InkbirdLab30分']]);
  assert.equal((await day('2026-12-07'))[0], '5分');
  assert.deepEqual((await day('2026-12-06'))[1].map((r) => r.replace(/\d.*/, '')), ['BlueOrbit']);
  await unfold(p, 'Blue Orbit');
  assert.deepEqual((await view(p)).sites.map((r) => r.replace(/^[A-Z](?=[a-z])/, '').replace(/(\d|—).*/, '')), ['www.learn.example', 'learn.example', '其他']);
  assert.match((await day('2026-12-01'))[0], /^\d/, 'a V1 file is read as before');
  assert.equal((await day('2026-11-30'))[0], '没有记录');
  assert.deepEqual(await day('', '&v=2'), ['30分', ['InkbirdLab30分']]);
  assert.equal((await day('2026-12-01', '&v=2'))[0], '没读出来', 'a V1 file');
  assert.equal((await day('2026-11-30', '&v=2'))[0], '没读出来', 'no file');
});

for (const width of [320, 1280]) check(`the sample as a version 2 host in New York, seen from Berlin: ${width}`, async () => {
  const p = await page(width, 800, { timezoneId: 'Europe/Berlin' });
  await p.goto(`${origin}/?demo&v=2&zone=America/New_York&now=2026-11-01T20:43`);
  await settled(p);
  assert.deepEqual([await says(p, 'name', 'here'), await text(p, '#rec .lbt')], [['今天11月1日周日', '20点'], '示例数据']);
  await noOverflow(p);
  await shot(p, `v2-demo-${width}.png`);
});
