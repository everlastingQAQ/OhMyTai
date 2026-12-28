// Which day is today, what is read for it and when: a first day, midnight,
// another zone, answers that fail or come late. Whatever happens, no number
// shows under another day, and the focus stays where the user left it.
import { noOverflow } from '../lab.mjs';
import { free, held, host, move, reads } from './host.mjs';
import { assert, at, check, DEMO, files, focusKey, page, press, says, scrolled, settled, text, view } from './lab.mjs';

const SH = 'Asia/Shanghai', D1 = '2026-12-01', D2 = '2026-12-02';
/** The day files a page asks for from now on. */
const asked = (p) => { const days = []; p.on('request', (r) => { if (r.url().endsWith('.json')) days.push(new URL(r.url()).pathname.slice(-15, -5)); }); return days; };
const go = async (p, url) => { await p.goto('about:blank'); await p.goto(url); await settled(p); };

// ---------- the first day ----------

check('nothing before the first day is read, offered or opened by a link', async () => {
  const p = await page(), days = asked(p), first = files('backend', `${D2}T18:00`, `&first=${D2}`);
  await go(p, first);
  assert.deepEqual(await says(p, 'name', 'can'), ['今天12月2日周三', [false, false]]);
  await go(p, `${first}#/day/${D1}`);
  assert.deepEqual(await says(p, 'hash', 'name', 'can'), ['', '今天12月2日周三', [false, false]]);
  for (const by of ['week', 'month', 'year']) {
    await press(p, `by:${by}`);
    const v = await view(p);
    assert.deepEqual([v.can, v.squares, await p.locator('button.sq').count()], [[false, false], 1, 1], `${by}: one day to look at`);
  }
  assert.ok(days.length && days.every((d) => d === D2), days.join());
  await go(p, `${DEMO}&first=2026-12-17`);
  assert.deepEqual((await view(p)).can, [false, false], 'the sample honours it too');
  await go(p, files('backend', `${D2}T18:00`, `#/day/${D1}`));
  assert.deepEqual(await says(p, 'hash', 'head'), [`#/day/${D1}`, '4小时22分'], 'an ordinary link opens its day');
  await p.reload();
  await settled(p);
  assert.deepEqual(await says(p, 'hash', 'head'), [`#/day/${D1}`, '4小时22分']);
});

for (const w of [360, 1280]) check(`a first day still ahead: every page stays on today, empty, and nothing is read: ${w}`, async () => {
  const p = await page(w, 800), days = asked(p), url = files('backend', `${D2}T18:00`, '&first=2026-12-03');
  await p.addInitScript(() => { const real = window.setInterval; window.setInterval = (f, t, ...a) => (t === 60000 ? ((window.ticks ??= []).push(f), 0) : real(f, t, ...a)); });
  const look = async (step) => { await settled(p); assert.deepEqual(await says(p, 'head', 'can', 'rows', 'line'), ['还没有记录', [false, false], [], []], step); await noOverflow(p); };
  for (const hash of ['', `#/day/${D2}`, `#/week/${D1}`]) {
    await go(p, url + hash);
    await look(`from ${hash || 'home'}`);
    assert.equal((await view(p)).hash, hash.startsWith('#/week') ? '#/week' : '');
    await p.reload();
    await look('reloaded');
  }
  for (const by of ['month', 'year', 'week', 'day']) { await press(p, `by:${by}`); await look(by); }
  await press(p, 'by:week');
  await p.click('[data-page=time]');
  await look('home by the bar');
  await p.goBack();
  await look('back');
  assert.ok(await p.evaluate(() => { for (const f of ticks) { f(); f(); } document.dispatchEvent(new Event('visibilitychange')); return ticks.length; }) >= 1);
  await p.waitForTimeout(150);
  await look('looked at again');
  assert.deepEqual(days, [], 'no day is read');
});

// ---------- midnight ----------

for (const w of [360, 1280]) check(`midnight under an open page, by its own timer: ${w}`, async () => {
  const open = async (now, first, hash = '') => {
    const p = await page(w, 800), days = asked(p);
    await p.clock.install({ time: new Date(`${now}+08:00`) });
    await p.goto(files('backend', '', `&first=${first}${hash}`).replace('&now=', ''));
    await settled(p);
    return [p, days];
  };
  const tick = async (p) => { await p.clock.fastForward(70000); await p.waitForTimeout(150); await settled(p); };
  // The first day begins while the page is open.
  let [p, days] = await open(`${D1}T23:59:05`, D2, `#/day/${D1}`);
  assert.deepEqual(await says(p, 'hash', 'name', 'can'), ['', '今天12月1日周二', [false, false]]);
  assert.deepEqual(days, []);
  await tick(p);
  assert.deepEqual(await says(p, 'name', 'can'), ['今天12月2日周三', [false, false]]);
  assert.deepEqual([...new Set(days)], [D2]);
  // It is still to come.
  [p, days] = await open(`${D1}T23:59:05`, '2026-12-03');
  await tick(p);
  await tick(p);
  assert.deepEqual([await says(p, 'name', 'head'), days], [['今天12月2日周三', '还没有记录'], []]);
  // Who looks at today moves on with it, who looks at another day stays there.
  [p] = await open(`${D1}T23:59:05`, D1);
  assert.deepEqual(await says(p, 'name', 'head'), ['今天12月1日周二', '4小时22分']);
  await tick(p);
  assert.deepEqual(await says(p, 'name', 'can'), ['今天12月2日周三', [true, false]]);
  [p] = await open(`${D2}T23:59:05`, D1, `#/day/${D1}`);
  assert.deepEqual(await says(p, 'name', 'can'), ['昨天12月1日周二', [false, true]]);
  await tick(p);
  assert.deepEqual(await says(p, 'hash', 'name', 'head', 'can'), [`#/day/${D1}`, '12月1日周二', '4小时22分', [false, true]]);
});

check('midnight on a host: the finished day is read once more when it is asked for, an earlier one is not', async () => {
  const p = await host('files', { iso: `${D1}T18:00:00+08:00` }, { tz: SH });
  assert.deepEqual(await says(p, 'name', 'head'), ['今天12月1日周二', '4小时22分']);
  await move(p, { iso: `${D2}T00:01:00+08:00` });
  await settled(p);
  assert.deepEqual([await says(p, 'name', 'head'), await reads(p)], [['今天12月2日周三', '还没有记录'], [D1, D2]], 'today, and yesterday to compare with');
  await press(p, 'prev');
  await move(p, { iso: '2026-12-03T00:01:00+08:00' });
  await settled(p);
  assert.deepEqual([await says(p, 'name', 'head', 'can'), await reads(p)], [['12月1日周二', '4小时22分', [true, true]], []]);
});

check('midnight brings the first day: nothing before, then it is read once', async () => {
  const p = await host('files', { iso: `${D1}T18:00:00+08:00`, first: D2 }, { tz: SH });
  assert.deepEqual([await says(p, 'head', 'can'), await reads(p)], [['还没有记录', [false, false]], []]);
  await move(p, { iso: `${D2}T00:01:00+08:00` });
  await settled(p);
  assert.deepEqual([await says(p, 'name', 'can'), await reads(p)], [['今天12月2日周三', [false, false]], [D2]]);
});

// ---------- what a host tells, and what fails ----------

check('a host that tells of changes: a day stays until its new answer and also when that fails; after "all" it does not', async () => {
  const p = await host('files', { iso: `${D1}T18:00:00+08:00` }, { tz: SH });
  await p.evaluate(() => start(tells));
  await settled(p);
  for (const what of [[D1], 'all']) {
    await p.evaluate((what) => { z.hold = true; z.reads = []; announce(what); }, what);
    const v = await view(p);
    assert.deepEqual([v.head, v.rows.length, await reads(p)], ['4小时22分', 4, what === 'all' ? ['2026-11-30', D1] : [D1]], `${what}: shown until the answer`);
    await free(p, null, false);
    assert.equal((await view(p)).head, what === 'all' ? '没读出来' : '4小时22分', `${what}: failed`);
  }
  await press(p, 'retry');
  assert.equal((await view(p)).head, '4小时22分');
  // Days that are not shown are dropped, and read again when they are.
  await press(p, 'prev');
  await p.evaluate(() => { z.reads = []; announce('all'); });
  await p.waitForTimeout(50);
  assert.deepEqual(await reads(p), ['2026-11-29', '2026-11-30']);
  await press(p, 'now');
  assert.deepEqual([(await view(p)).head, await reads(p)], ['4小时22分', ['2026-11-29', '2026-11-30', D1]]);
});

check('rankings have to match the counted timeline: added, missing, renamed, twice, of no time', async () => {
  const p = await host('files', { iso: `${D1}T18:00:00+08:00` }, { tz: SH });
  for (const what of ['renamed site', 'renamed app', 'an app twice', 'one missing', 'one of no time', 'a paused day with a site', 'a paused day with an app']) {
    await p.evaluate((what) => {
      const u = structuredClone(good['2026-12-01']), x = u.Unified, paused = () => { Object.assign(u, structuredClone(good['2026-12-02'])); u.Unified.Date = '2026-12-01'; u.Details = [{ Start: '2026-12-01T00:00:00+08:00', End: '2026-12-02T00:00:00+08:00', Reason: 5 }]; };
      switch (what) {
        case 'renamed site': x.Ranking[1].Name = 'extra.example'; break;
        case 'renamed app': u.AppsRanking[1].Name = 'Extra Lab'; break;
        case 'an app twice': u.AppsRanking[1].Name = u.AppsRanking[0].Name; break;
        case 'one missing': x.Ranking.pop(); break;
        case 'one of no time': x.Ranking.push({ Kind: 'site', Name: 'extra.example', Seconds: 0 }); break;
        case 'a paused day with a site': paused(); u.Unified.Ranking = [{ Kind: 'site', Name: 'extra.example', Seconds: 60 }]; break;
        default: paused(); u.AppsRanking = [{ Kind: 'app', Name: 'Extra Lab', Seconds: 60 }];
      }
      move({ days: { '2026-12-01': u } });
    }, what);
    await p.waitForTimeout(40);
    assert.equal((await view(p)).head, '没读出来', what);
    assert.ok(!/extra/i.test(await p.locator('#root').innerHTML()), what);
  }
  await p.evaluate(() => move({ days: good }));
  await settled(p);
  assert.equal((await view(p)).head, '4小时22分');
});

check('an app the new data knows nothing of: its page says so, and the log tells no name and no words of the source', async () => {
  const p = await host('files', { iso: `${D1}T18:00:00+08:00` }, { tz: SH }), log = [];
  p.on('console', (m) => log.push(m.text()));
  for (const browser of await p.locator('.rank [data-sites]').all()) await browser.click();
  await p.click('.rank [data-app="site:learn.example"]');
  await at(p, 'app');
  assert.deepEqual(await says(p, 'self', 'head'), ['learn.example', '40分']);
  for (const [what, want] of [['the reading fails', '没读出来'], ['the answer breaks the format', '没读出来'], ['the day is refused', '没读出来'], ['no such day', '没用过'], ['a paused day', '没用过']]) {
    await p.evaluate(async (what) => {
      const { ContractError } = await import('/data/contract.js'), u = structuredClone(good['2026-12-01']), told = new Error('FictionalMessage');
      told.name = 'FictionalName';
      if (what === 'the day is refused') u.Details[1].Reason = 5;
      if (what === 'a paused day') { Object.assign(u, structuredClone(good['2026-12-02'])); u.Unified.Date = '2026-12-01'; u.Details = [{ Start: '2026-12-01T00:00:00+08:00', End: '2026-12-02T00:00:00+08:00', Reason: 5 }]; }
      z.data['2026-12-01'] = u;
      if (what === 'no such day') z.data['2026-12-01'] = null;
      start(what === 'the reading fails' ? { readDay: async () => { throw told; } } : what === 'the answer breaks the format' ? { readDay: async () => { throw new ContractError('FictionalPath', 'FictionalMessage'); } } : {});
      app.open('Nobody');
    }, what);
    await p.waitForTimeout(60);
    await press(p, 'by:day');
    assert.deepEqual([await says(p, 'self', 'head', 'uses'), /Fictional/.test(await p.locator('#root').innerHTML())], [['Nobody', want, null], false], what);
  }
  const warned = log.filter((l) => l.startsWith('OhMyTai'));
  assert.ok(warned.length >= 3 && !/Fictional|learn|example|Nobody/.test(log.join()), log.join(' | '));
});

// ---------- the recording state ----------

const recIs = (p, label) => p.locator('#rec .lbt', { hasText: label }).waitFor();

check('pause and resume: one command at a time, a failure reads the state again, each result is said', async () => {
  const p = await host('files', { iso: `${D1}T18:00:00+08:00` }, { tz: SH });
  await p.evaluate(() => {
    window.control = 'paused'; window.commands = []; window.looked = 0;
    start({ capture: { async state() { looked++; return control; }, setPaused: (v) => new Promise((ok, no) => commands.push({ v, ok, no })) } });
  });
  await recIs(p, '已暂停');
  assert.equal(await text(p, '[data-act=pause]'), '继续');
  await p.click('[data-act=pause]');
  await p.click('[data-act=pause]', { force: true });
  assert.deepEqual(await p.evaluate(() => commands.map((c) => c.v)), [false], 'the second click counts for nothing while the first is out');
  await p.evaluate(() => commands[0].no(new Error('simulated')));
  await p.locator('.toast', { hasText: '没有成功，再试一次' }).waitFor();
  await recIs(p, '已暂停');
  assert.ok(await p.evaluate(() => looked) >= 2, 'the state is read again after a failure');
  await p.click('[data-act=pause]');
  await p.evaluate(() => { control = 'recording'; commands[1].ok('recording'); });
  await recIs(p, '正在记录');
  assert.deepEqual([await text(p, '.toast'), await text(p, '[data-act=pause]'), await focusKey(p)], ['继续记录了', '暂停', 'pause']);
});

check('a late answer about the recording state does not undo a newer command', async () => {
  const p = await host('files', { iso: `${D1}T18:00:00+08:00` }, { tz: SH });
  await p.evaluate(() => {
    window.active = 'recording'; window.late = null; window.hold = false;
    start({ capture: { state: async () => (hold ? new Promise((ok) => { const v = active; late = () => ok(v); }) : active), async setPaused(v) { active = v ? 'paused' : 'recording'; return active; } } });
  });
  await recIs(p, '正在记录');
  await p.evaluate(() => { hold = true; refresh(); });
  await p.click('[data-act=pause]');
  await recIs(p, '已暂停');
  await p.evaluate(() => late());
  await p.waitForTimeout(50);
  assert.equal(await text(p, '#rec .lbt'), '已暂停');
});

// ---------- whose today it is ----------

/** 1 December: one hour; 2 December: half an hour at +08:00. `utc`: another 1 December. */
const ZONES = { [D1]: `go325/current/zone-${D1}.json`, [D2]: `go325/current/zone-${D2}.json`, utc: `backend/${D1}.json` };

check('a viewer in UTC, a host at +08:00: today is the host’s', async () => {
  const p = await host('files', { files: ZONES, hours: 8, iso: `${D1}T17:30:00Z` });
  assert.deepEqual(await says(p, 'name', 'head', 'can', 'here'), ['今天12月2日周三', '30分', [true, false], '1点']);
  await press(p, 'prev');
  assert.deepEqual(await says(p, 'name', 'head', 'can'), ['昨天12月1日周二', '1小时', [true, true]]);
  await press(p, 'by:week');
  assert.deepEqual((await view(p)).bars.filter((b) => b !== '-').map((b) => b.split('，')[0]), ['12月1日周二 1小时', '12月2日周三 30分钟']);
});

for (const tz of ['America/Havana', 'Etc/GMT+5']) check(`an empty day in Havana: the host’s 10 December is today, also for a viewer in ${tz}`, async () => {
  const p = await host('files', { files: { '2026-12-10': 'go325/current/havana-empty-2026-12-10.json' }, hours: 0, iso: '2026-12-10T04:30:00Z', hold: true }, { tz });
  await p.evaluate(() => { z.fixed = '2026-12-10'; start(); free(); });
  await settled(p);
  assert.deepEqual(await says(p, 'name', 'head', 'can'), ['今天12月10日周四', '还没有记录', [true, false]]);
});

check('midnight, another zone and a late answer: no number ever shows under another day', async () => {
  const p = await host('files', { files: ZONES, hours: 8, iso: `${D1}T15:59:00Z` });
  assert.deepEqual(await says(p, 'name', 'head'), ['今天12月1日周二', '1小时']);
  await move(p, { iso: `${D1}T16:01:00Z`, hold: [D1] });
  await settled(p);
  assert.deepEqual([await says(p, 'name', 'head'), await reads(p), await held(p)], [['今天12月2日周三', '30分'], [D1, D2], [D1]]);
  await p.click('[data-fk=prev]');
  assert.deepEqual(await says(p, 'name', 'head'), ['昨天12月1日周二', '1小时']);
  // The host moves to UTC: 1 December is today again, with another day behind it.
  await p.evaluate(() => move({ hours: 0, hold: null, days: { '2026-12-01': z.data.utc } }));
  await settled(p);
  assert.deepEqual(await says(p, 'name', 'head', 'hash'), ['今天12月1日周二', '4小时22分', '']);
  assert.equal((await view(p)).can[1], false);
  await free(p);
  assert.deepEqual(await says(p, 'name', 'head'), ['今天12月1日周二', '4小时22分'], 'what was asked under the old rule is dropped');
});

check('forward to a day the host no longer has leads to today, read anew', async () => {
  const p = await host('files', { files: ZONES, hours: 8, iso: `${D2}T17:30:00Z` });
  await press(p, 'by:week');
  await press(p, `bar:${D2}`);
  assert.deepEqual(await says(p, 'hash', 'head'), [`#/day/${D2}`, '30分']);
  await p.goBack();
  await p.locator('.by-week').waitFor();
  await p.evaluate(() => move({ hours: 0, iso: '2026-12-01T17:30:00Z', days: { '2026-12-01': z.data.utc } }, true));
  await p.goForward();
  await p.locator('.by-day').waitFor();
  await settled(p);
  assert.deepEqual(await says(p, 'hash', 'name', 'head'), ['', '今天12月1日周二', '4小时22分']);
  assert.ok((await view(p)).rows.some((r) => r.startsWith('AmberOrbit')), 'the day of UTC');
});

// The same 35 minutes in two zones: 35 and 0 on 7 and 8 December in UTC, 5 and 30 at +08:00.
const Z7 = '2026-12-07', Z8 = '2026-12-08', LAB = 'app:app:Inkbird Lab';

for (const [was, is, bars, late] of [['east', 'UTC', ['35分钟'], false], ['UTC', 'east', ['5分钟', '30分钟'], true]]) {
  check(`another zone on the same date, ${was} to ${is}, ${late ? 'a read still out' : 'all read'}: what is shown is read anew, the old answer dropped`, async () => {
    const p = await host('zones', { zone: was, iso: `${Z8}T10:00:00Z` });
    await press(p, 'by:week');
    await p.focus(`[data-fk="by:month"]`);
    await move(p);
    await p.waitForTimeout(80);
    assert.deepEqual([...new Set(await reads(p))], [Z8], 'looked at again only today is read');
    if (late) { await move(p, { bump: true, hold: true }); assert.ok((await held(p)).length); }
    await move(p, { zone: is }, true);
    await p.evaluate(() => { z.hold = null; refresh(); });
    await free(p);
    await settled(p);
    await p.waitForTimeout(80);
    const v = await view(p), said = (v) => v.bars.filter((b) => b !== '-').map((b) => b.split('，')[0].split(' ')[1]);
    assert.deepEqual([[...new Set(await reads(p))], said(v), v.focus], [[Z7, Z8], bars, 'by:month']);
    assert.ok((await p.evaluate((is) => z.all.filter((r) => r.zone === is).every((r) => r.offered), is)));
    await p.evaluate(() => { app.destroy(); start(); });
    await settled(p);
    const fresh = await view(p);
    assert.deepEqual([fresh.head, fresh.bars, fresh.rows, fresh.strips], [v.head, v.bars, v.rows, v.strips], 'the same as from a fresh start');
  });
}

for (const first of [Z7, Z8]) for (const late of [false, true]) {
  check(`the host’s zone moves back over midnight, first day ${first.slice(-2)}, ${late ? 'the read still out' : 'all read'}: nothing beyond the range is read, and the new day when it comes`, async () => {
    const p = await host('zones', { iso: `${Z7}T17:00:00Z`, first, hold: late ? [Z8] : null });
    await p.waitForTimeout(60);
    assert.equal((await view(p)).name, '今天12月8日周二');
    await move(p, { zone: 'UTC', hold: null });
    await settled(p);
    assert.deepEqual([await says(p, 'name', 'head'), await reads(p)], [['今天12月7日周一', first === Z7 ? '35分' : '还没有记录'], first === Z7 ? [Z7] : []]);
    if (late) assert.ok(await p.evaluate(() => z.all.find((r) => r.zone === 'east' && r.what === '2026-12-08').aborted), 'the old read is cancelled');
    // Its answer arrives when the host already has 8 December.
    await p.evaluate(() => move({ iso: '2026-12-08T00:15:00Z', days: eighth() }));
    await settled(p);
    await free(p);
    assert.deepEqual([await says(p, 'name', 'head'), await reads(p)], [['今天12月8日周二', '10分'], [Z8]]);
    assert.ok(await p.evaluate(() => z.all.every((r) => r.offered || r.aborted)));
  });
}

check('the host’s zone moves ahead: today moves on; another day stays and is read once under the new zone', async () => {
  const p = await host('zones', { iso: `${Z7}T17:00:00Z`, zone: 'UTC', first: '2026-11-01' });
  await move(p, { zone: 'east' });
  await settled(p);
  assert.deepEqual([await says(p, 'name', 'head'), await reads(p)], [['今天12月8日周二', '30分'], [Z7, Z8]]);
  await press(p, 'prev');
  await move(p, { zone: 'UTC', iso: `${Z8}T10:00:00Z` });
  await settled(p);
  assert.deepEqual([await says(p, 'hash', 'name', 'head'), await reads(p)], [[`#/day/${Z7}`, '昨天12月7日周一', '35分'], ['2026-12-06', Z7]]);
});

for (const method of ['the button', 'Escape', 'the browser']) {
  check(`an app’s page across midnight, back by ${method}: the day, the row and the focus are as they were, whether it was looked at again before or not`, async () => {
    const told = [];
    for (const before of [true, false]) {
      const p = await host('zones', { iso: `${Z7}T23:59:55Z`, zone: 'UTC' }, { width: before ? 360 : 1280 });
      await p.click(`[data-fk="${LAB}"]`);
      await at(p, 'app');
      await move(p, { iso: `${Z8}T00:05:00Z` }, !before);
      if (method === 'the button') await p.click('[data-fk=back]');
      if (method === 'Escape') await p.keyboard.press('Escape');
      if (method === 'the browser') await p.goBack();
      await at(p, 'time');
      await settled(p);
      told.push(await says(p, 'name', 'head', 'focus'));
      await p.goForward();
      await at(p, 'app');
      await settled(p);
      told.push(await says(p, 'self', 'name', 'head'));
    }
    assert.deepEqual(told.slice(0, 2), told.slice(2), 'the same either way');
    assert.deepEqual(told[1][0], 'InkbirdLab');
  });
}

check('a first day still ahead after midnight: back and forward read nothing and stay on today', async () => {
  const p = await host('zones', { iso: `${Z7}T15:59:00Z`, first: '2026-12-09' });
  await press(p, 'by:week');
  await p.evaluate(() => app.home());
  await move(p, { iso: `${Z7}T16:35:00Z` }, true);
  await p.goBack();
  await p.locator('.by-week').waitFor();
  assert.deepEqual([await says(p, 'hash', 'head'), await reads(p)], [['#/week', '还没有记录'], []]);
  await p.goForward();
  await p.locator('.by-day').waitFor();
  assert.deepEqual([await says(p, 'name', 'head'), await reads(p)], [['今天12月8日周二', '还没有记录'], []]);
});

check('the first day by a direct link: read once when it comes, a late answer for a day no longer offered is dropped', async () => {
  const p = await host('zones', { iso: `${Z7}T15:59:00Z`, first: Z8 }, { hash: `#/day/${Z8}` });
  assert.deepEqual([await says(p, 'hash', 'name'), await reads(p)], [['', '今天12月7日周一'], []]);
  await move(p, { iso: `${Z7}T16:35:00Z`, hold: [Z8] });
  assert.deepEqual([(await view(p)).name, await reads(p)], ['今天12月8日周二', [Z8]]);
  await move(p, { zone: 'UTC', hold: null });
  await free(p);
  assert.deepEqual([await says(p, 'name', 'head', 'can'), await reads(p)], [['今天12月7日周一', '还没有记录', [false, false]], []]);
  assert.ok(await p.evaluate(() => z.all.every((r) => r.what !== '2026-12-08' || r.aborted)));
});

// ---------- the focus while a day is read ----------

/** 7 December, yesterday, and from it the page of Inkbird Lab. */
async function labOn7(width = 1280) {
  const p = await host('zones', { iso: `${Z8}T10:00:00Z`, zone: 'UTC' }, { width });
  await press(p, 'prev');
  await p.click(`[data-fk="${LAB}"]`);
  await at(p, 'app');
  return p;
}
const watch = (p) => p.evaluate(() => { window.went = []; document.addEventListener('focusin', (e) => went.push(e.target.dataset?.fk ?? e.target.tagName), true); });
const went = (p) => p.evaluate(() => window.went.splice(0));

for (const method of ['the button', 'Escape', 'the browser']) check(`the focus waits for the day being read, back by ${method}`, async () => {
  const p = await labOn7(method === 'Escape' ? 360 : 1280);
  await move(p, { zone: 'east', hold: [Z7] }, true);
  if (method === 'the button') await p.click('[data-fk=back]');
  if (method === 'Escape') await p.keyboard.press('Escape');
  if (method === 'the browser') await p.goBack();
  await at(p, 'time');
  assert.deepEqual([await held(p), (await view(p)).head], [[Z7], ''], 'being read');
  await p.evaluate(() => refresh());
  assert.notEqual(await focusKey(p), LAB, 'nothing to focus yet');
  await free(p, Z7);
  await settled(p);
  assert.deepEqual(await says(p, 'name', 'head', 'focus'), ['昨天12月7日周一', '5分', LAB]);
  assert.equal(await p.evaluate(() => z.all.filter((r) => r.zone === 'east' && r.what === '2026-12-07').length), 1, 'read once');
});

check('the focus the user moved while a day is read is not taken back: Tab, a click, another day', async () => {
  for (const how of ['Tab', 'click', 'day']) {
    const p = await labOn7(how === 'click' ? 360 : 1280);
    await move(p, { zone: 'east', hold: [Z7] }, true);
    await p.goBack();
    await at(p, 'time');
    if (how === 'Tab') await p.keyboard.press('Tab');
    if (how === 'click') await p.mouse.click(3, 300);
    if (how === 'day') await p.click('[data-fk=next]');
    await p.waitForTimeout(60);
    const mine = await focusKey(p), y = await scrolled(p);
    await watch(p);
    await free(p, Z7);
    await p.waitForTimeout(60);
    assert.notEqual(await focusKey(p), LAB, how);
    if (how !== 'day') assert.deepEqual([await focusKey(p), await scrolled(p)], [mine, y], how);
    assert.ok(!(await went(p)).includes(LAB), how);
    if (how === 'day') {
      assert.equal(mine, 'prev', '8 December is today, so the focus went to the other arrow');
      await p.keyboard.press('Enter');
      await settled(p);
      assert.notEqual(await focusKey(p), LAB, 'back on 7 December the old focus is not revived');
    }
  }
});

check('the focus is not revived after a failed read, for a row that is gone, by reading again, or once the page is gone', async () => {
  for (const end of ['failed', 'gone', 'unmounted']) {
    const p = await labOn7(end === 'gone' ? 1280 : 360);
    if (end === 'gone') await p.evaluate(() => { z.data['east 2026-12-07'] = null; });
    await move(p, { zone: 'east', hold: [Z7] }, true);
    await p.goBack();
    await at(p, 'time');
    if (end === 'unmounted') {
      await p.evaluate(() => page.destroy());
      await free(p, Z7);
      assert.equal(await focusKey(p), 'BODY');
      continue;
    }
    await free(p, Z7, end !== 'failed');
    await p.waitForTimeout(60);
    if (end === 'gone') { assert.deepEqual(await says(p, 'head', 'focus'), ['没有记录', 'by:day']); continue; }
    assert.equal((await view(p)).head, '没读出来');
    await move(p, { hold: null }, true);
    await p.click('[data-fk=retry]');
    await settled(p);
    assert.deepEqual([await reads(p), (await view(p)).head], [[Z7], '5分'], 'only that day is read again');
    assert.notEqual(await focusKey(p), LAB);
  }
});

check('a read cancelled by another zone: the focus waits on for the same day, the late answer changes nothing', async () => {
  const p = await labOn7(360);
  await move(p, { zone: 'east', hold: [Z7] }, true);
  await p.goBack();
  await at(p, 'time');
  await move(p, { zone: 'UTC', hold: null });
  await settled(p);
  assert.deepEqual(await says(p, 'head', 'focus'), ['35分', LAB]);
  assert.ok(await p.evaluate(() => z.all.some((r) => r.zone === 'east' && r.what === '2026-12-07' && r.aborted)), 'the old read is cancelled');
  await free(p, Z7);
  assert.deepEqual(await says(p, 'head', 'focus'), ['35分', LAB]);
});
