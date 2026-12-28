// Browser joint test of desktop.html against the real background
// composition (desktop/cmd/devbridge: supervisor, host API, a temporary
// Store, V2 reads, synthetic samples only), in Chromium.
//   npm run build && node scripts/desktop-e2e.mjs --bridge <devbridge binary> --out <dir> [--dist <dir>] [--only <text>]
// The bridge replaces only the window process and /wails/runtime.js; the
// Wails runtime and WebView2 themselves are not exercised here.
import assert from 'node:assert/strict';
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { DatabaseSync } from 'node:sqlite';
import { join } from 'node:path';
import { flat, noOverflow, readable, suite, until } from './lab.mjs';

const { scene, run, out } = suite('desktop-e2e');

const DAY = 86400;
/** The categories everyone begins with, as 应用 lists them. */
const FIVE = ['工作', '学习', '沟通', '娱乐', '其他'];
/** "1小时5分" of whole minutes, as a headline and a list say it. */
const say = (s) => { const m = Math.round(s / 60), h = Math.floor(m / 60); return `${h ? `${h}小时` : ''}${m % 60 || !h ? `${m % 60}分` : ''}`; };

// ---------- the first run and the first day ----------

scene('the first run and the first day', { window: { hold: ['settings.get'] } }, async ({ p, host, check, sent, lists, held, ...t }) => {
  const { act, row, offer, more, shown, text, texts, said, rec, go, size, shot, total } = t;
  const tab = (id) => p.click(`[data-dact=tab][data-tab=${id}]`), exes = () => p.locator('#list li').evaluateAll((xs) => xs.map((x) => x.dataset.exe));
  const asked = (kind) => sent.filter((c) => c.params?.patch?.[kind]).map((c) => c.params.patch[kind]);

  await check('T01 first run: automatic, empty, explicit consent, no scan and no recording', async () => {
    await held('settings.get');
    await p.locator('main.consent[data-wait=read]').waitFor();
    assert.equal(await p.locator('#app :is(input, select, button, li)').count(), 0, 'no setting before the first answer');
    await t.free();
    await shown('consent');
    await p.locator('input[value=automatic]:checked').waitFor();
    const s = await host.status();
    assert.deepEqual([s.phase, s.apps, s.consent], ['consent_needed', 0, false]);
    assert.ok(await act('grant').isDisabled());
    // What the third version of the text tells, in these or in other words.
    const facts = await text('main.consent');
    for (const fact of [/应用的名字、标识、程序文件名和分类/, /前台用它的起止时间/, /按放视频、开会算的时段另做标记/, /暂停、锁屏、休眠和用了不记录的应用时，只存时长和原因，不存是哪个应用/, /完整路径、窗口标题、网址/, /键入的内容和屏幕画面/, /只算你正在用的前台应用/,
      /连续5分钟没有操作，这一整段都不算/, /在前台放视频时照常算，静音也算/, /腾讯会议、Zoom开会时，只要屏幕保持常亮，也照常算/, /只有总时间，没有网站明细/, /无痕窗口也可能计时/, /关掉窗口也会继续记/, /只保存在这台电脑上/, /随时能改/, /不记录的除外/]) assert.match(facts, fact);
    assert.equal(await p.locator('nav button').count(), 0);
    assert.equal(await text('#rec'), '没有在记录');
    await shot('consent-empty');
    await t.readable('before anything is agreed to');
    await act('agree').click();
    assert.ok(await act('grant').isEnabled(), 'no app required');
    await act('agree').click();
    for (const [w, h] of [[720, 560], [390, 780]]) {
      await size(w, h);
      await noOverflow(p);
      const at = async () => { const { y, height } = await act('grant').boundingBox(); return [Math.round(y), Math.round(y + height)]; }, before = await at();
      assert.ok(before[1] <= h, `the way in stays in sight at ${w}`);
      await p.mouse.move(w / 2, 20);
      await p.mouse.wheel(0, 9000);
      await until(() => p.evaluate(() => { const r = document.querySelector('#root'); return r.scrollTop > 60 && r.scrollTop + r.clientHeight > r.scrollHeight - 2; }), 'all of it can be read');
      const after = await at();
      assert.ok(after[1] <= h && Math.abs(after[0] - before[0]) <= 1, `${after} at the end of it, not ${before}`);
      await shot(`consent-${w}`);
    }
    await size(1280, 860);
    assert.equal(await host.feed('Editor', 60), false);
    assert.deepEqual(sent.filter((c) => ['day.read', 'days.read', 'apps.describe', 'settings.update', 'consent.grant'].includes(c.method)), []);
    assert.deepEqual(lists, []);
    assert.equal(existsSync(join(host.data, 'ohmytai.db')), false);
  });

  await check('T-F4 left out beforehand; chosen ones only and back, before anything is agreed to', async () => {
    await act('except').click();
    assert.deepEqual(lists, [], 'nothing is listed before a source is asked for');
    await p.click('[data-source=running]');
    await offer('Private.exe').waitFor();
    assert.equal(await offer('SystemSettings.exe').count(), 0);
    await p.click('[data-source=system]');
    await offer('SystemSettings.exe').waitFor();
    assert.deepEqual((await offer('Same.exe').allInnerTexts()).map(flat).map((x) => /Viewer·ExampleOne/.test(x) ? 1 : /Player·ExampleTwo/.test(x) ? 2 : 0).sort(), [1, 2], 'two of one name are told apart');
    await shot('picker');
    await offer('Private.exe').locator('button').click();
    await offer('Private.exe').locator('button:disabled', { hasText: '已经不记录' }).waitFor();
    await t.readable('the picker');
    await act('close-picker').click();
    await row('Private.exe').locator('[data-act=restore]').waitFor();
    assert.doesNotMatch(readFileSync(join(host.data, 'settings.json'), 'utf8'), /Private preview|Sample Company|Example Two/);
    await p.click('input[value=selected]');
    await p.locator('main.consent:not([inert]) input[value=selected]:checked').waitFor();
    assert.ok(await act('agree').isDisabled(), 'no app chosen yet');
    await act('add').click();
    await p.click('[data-source=file]');
    await offer('Portable.exe').locator('button').click();
    await offer('Portable.exe').locator('button:disabled', { hasText: '已经在记录' }).waitFor();
    await p.keyboard.press('Escape');
    await p.locator('dialog').waitFor({ state: 'detached' });
    assert.equal(await row('Portable.exe').locator('select').inputValue(), 'Uncategorized');
    assert.equal((await host.status()).apps, 2);
    await p.click('input[value=automatic]');
    await p.locator('main.consent:not([inert]) input[value=automatic]:checked').waitFor();
    assert.equal((await host.status()).phase, 'consent_needed');
    assert.equal(existsSync(join(host.data, 'ohmytai.db')), false);
    assert.equal(t.calls('apps.describe'), 0);
    assert.ok(await act('grant').isDisabled());
    await act('agree').click();
    await shot('consent-ready');
    await t.readable('ready to begin');
    await act('grant').click();
    await host.phase('recording');
    await rec('recording');
    await shown('time');
    assert.equal(await text('#rec .lbt'), '正在记录');
    assert.deepEqual(sent.filter((c) => c.method === 'consent.grant').map((c) => c.params.textVersion), [3]);
  });

  await check('T-F2 synthetic samples reach the Store and the shown day re-reads on day.changed', async () => {
    await total('还没有记录');
    await t.readable('an empty day');
    await host.feed('Private', 60, 2500);
    await host.feed('Editor', 1500, 900);
    await host.feed('Chat', 600);
    await total('35分');
    await until(async () => (await host.status()).apps === 4, 'new apps discovered without restarting');
    assert.equal((await host.status()).storeGen, 1);
    assert.deepEqual([await texts('.rank .name'), await texts('.rank .len')], [['Editor', 'Chat'], ['25分', '10分']]);
    assert.doesNotMatch(await text('#app'), /Private|Portable|OMT-/);
    // Its Windows icon, once the background has it; never asked for an app that is left out.
    await p.locator('.rank .tile.real img').first().waitFor();
    const kept = host.disk().apps.filter((a) => a.policy !== 'Exclude').map((a) => a.id || a.exe);
    for (const c of sent.filter((c) => c.method === 'apps.describe')) assert.ok(c.params.keys.length <= (c.params.cacheOnly ? 16 : 2) && c.params.keys.every((k) => kept.includes(k)));
    await shot('today');
    await t.readable('today');
  });

  await check('V2 day.read answer passes the page parser (saved for check-sample)', async () => {
    await until(async () => (await host.status()).write.committed >= 2000, 'writer catchup');
    const day = await p.evaluate(async () => {
      const { epoch, generation } = await (await fetch('/bridge/conn')).json(), ref = { epoch, generation };
      const ask = async (method, params) => (await (await fetch('/bridge/call', { method: 'POST', body: JSON.stringify({ ref, method, params }) })).json()).result;
      const z = await ask('zone.get', {}), now = Math.floor(Date.now() / 1000), { date } = z.runs.find((r) => now >= r.start && now < r.end);
      return { date, ...(await ask('day.read', { date, zoneRev: z.zoneRev })).day };
    });
    assert.equal(day.Version, 2);
    assert.ok(day.Snapshot.Unified.TotalSeconds >= 2000);
    mkdirSync(join(out, 'v2'), { recursive: true });
    const { date, ...rest } = day;
    writeFileSync(join(out, 'v2', `bridge-${date}.json`), JSON.stringify(rest));
  });

  await check('T-F7 pause from the page, then a tray change is reflected in the page', async () => {
    await p.click('[data-act=pause]');
    await p.click('#pause-for [data-for=""]');
    await rec('paused');
    await said('暂停了');
    assert.equal(await text('#rec'), '已暂停继续');
    assert.equal((await host.status()).paused, true);
    await shot('paused');
    await t.readable('paused, with a message');
    await host.api('tray-pause', {}); // the tray resumes
    await rec('recording');
    assert.equal(await text('#rec'), '正在记录暂停');
  });

  await check('on the first day nothing earlier is offered, whatever is looked at', async () => {
    for (const by of ['week', 'month', 'year', 'day']) {
      await p.click(`[data-fk="by:${by}"]`);
      await total('35分');
      assert.ok(await p.locator('[data-turn]:enabled').count() === 0 && await p.locator('.delta').count() === 0, by);
      if (by !== 'day') await until(async () => (await p.locator('.cells button').count()) === 1, `${by}: one square`);
    }
  });

  await check('T-F9 应用: its icon, the time of a week, another name and category, and narrow windows', async () => {
    const editor = row('Editor.exe'), chat = row('Chat.exe'), field = p.locator('[data-fk=name]');
    await go('apps');
    assert.deepEqual(await texts('[data-dact=tab]'), ['全部3', ...FIVE, '未分类3', '不记录1']);
    assert.deepEqual(await exes(), ['Editor.exe', 'Chat.exe', 'Portable.exe'], 'most used first');
    assert.deepEqual(await texts('#list .used'), ['25分', '10分', '']);
    await editor.locator('.tile.real img').waitFor();
    assert.equal(await editor.locator('img').evaluate((img) => img.naturalWidth), 28);
    assert.match(await editor.locator('.name').getAttribute('title'), /Sample Editor.*Synthetic Publisher.*Editor\.exe/);
    assert.doesNotMatch(readFileSync(join(host.data, 'settings.json'), 'utf8'), /Synthetic Publisher|Sample Editor/);
    assert.equal(await act('add').count() + await act('except').count(), 0, 'what is used comes by itself');
    await shot('apps');
    await tab('off');
    assert.deepEqual([await exes(), await p.locator('#list img').count()], [['Private.exe'], 0]);
    await tab('all');

    await more('改名', editor);
    assert.ok(await field.evaluate((el) => el === document.activeElement && el.selectionEnd - el.selectionStart === el.value.length && el.value === 'Editor'), 'the old name is ready to be typed over');
    await field.fill('取消改名');
    await field.press('Escape');
    await p.locator('dialog').waitFor({ state: 'detached' });
    assert.equal(await editor.locator('.name').innerText(), 'Editor');
    assert.match(await t.focus(), /^more:/);
    await more('改名', editor);
    for (const [typed, why] of [['chat', /已经有应用叫这个名字/], ['汉'.repeat(33), /名字太长/], ['a/b', /只能用/], [' ', /不能空着/]]) {
      await field.fill(typed);
      await field.press('Enter');
      assert.match(await p.locator('#ask-why').innerText(), why);
      assert.equal(await field.getAttribute('aria-invalid'), 'true');
    }
    await size(720, 560);
    await noOverflow(p);
    await shot('rename-720');
    await t.readable('a name that will not do');
    await size(1280, 860);
    assert.deepEqual(asked('change').filter((c) => c.action === 'edit'), [], 'nothing was sent yet');
    await field.fill('新编辑器');
    await field.press('Enter');
    await said('改叫新编辑器了');
    assert.equal(await editor.locator('.name').innerText(), '新编辑器');
    assert.match(await t.focus(), /^more:/);

    await editor.locator('select').selectOption('Work');
    await said('新编辑器放进工作了');
    assert.equal(await editor.locator('select').inputValue(), 'Work');
    assert.deepEqual(await texts('[data-dact=tab]'), ['全部3', '工作1', ...FIVE.slice(1), '未分类2', '不记录1']);
    await tab('Work');
    assert.deepEqual(await exes(), ['Editor.exe']);
    await chat.waitFor({ state: 'detached' });
    // The last one leaves its list empty, and the focus with the name of that.
    await editor.locator('select').focus();
    await editor.locator('select').selectOption('Study');
    await said('新编辑器放进学习了');
    assert.deepEqual(await texts('[data-dact=tab]'), ['全部3', '工作', '学习1', ...FIVE.slice(2), '未分类2', '不记录1']);
    assert.deepEqual([await text('#list'), await t.focus()], ['工作修改添加还没有应用', 'tab:Work']);
    await t.readable('an empty category');
    await p.click('.toast .link'); // 撤销
    await said('新编辑器放进工作了');
    assert.deepEqual(await exes(), ['Editor.exe']);
    await tab('all');
    await size(390, 780);
    await noOverflow(p);
    await shot('apps-390');
    await size(1280, 860);
    await go('time');
    await p.locator('.rank .row', { hasText: '新编辑器' }).waitFor();
    assert.equal(await p.locator('.it', { hasText: '新编辑器' }).count(), 1, 'what was used before has the new name');
  });

  await check('T13 no more recording and back; more is recorded only when that is agreed to, and a pause stays a pause', async () => {
    const chat = row('Chat.exe');
    await go('apps');
    await more('不再记录', chat);
    await said('不再记录Chat了');
    assert.deepEqual(await exes(), ['Editor.exe', 'Portable.exe']);
    await t.readable('an app just left out');
    await p.click('.toast .link'); // 撤销
    await said('现在起会记录Chat');
    assert.deepEqual(await exes(), ['Editor.exe', 'Chat.exe', 'Portable.exe']);
    await more('不再记录', chat);
    await said('不再记录Chat了');
    await tab('off');
    assert.deepEqual((await exes()).sort(), ['Chat.exe', 'Private.exe']);
    assert.equal(await chat.locator('select').count(), 0);
    assert.equal(await chat.locator('.menu button', { hasText: '不再记录' }).count(), 0);
    await shot('left-out');
    await chat.locator('[data-act=restore]').click();
    await said('现在起会记录Chat');
    assert.deepEqual(await exes(), ['Private.exe']);

    await host.api('tray-pause', {});
    await host.phase('paused');
    await rec('paused');
    const iconsBeforePause = sent.filter((c) => c.method === 'apps.describe').length;
    await go('settings');
    await p.click('[data-mode=selected]');
    await said(/^只记录选中的 \d 个应用$/);
    const chosen = host.disk().apps.filter((a) => a.policy === 'Standard' && a.source === 'user').map((a) => a.exe).sort();
    assert.equal(await text('[data-dact=see]'), `选中的应用${chosen.length}`);
    await act('see').click();
    await shown('apps');
    assert.deepEqual((await exes()).sort(), chosen);
    await tab('off');
    await more('改名', row('Private.exe'));
    await p.keyboard.press('Escape');
    const idle = (await exes()).find((x) => x !== 'Private.exe');
    if (idle) {
      assert.equal(await text(`#list li[data-exe="${idle}"] [data-act=restore]`), '记录');
      await row(idle).locator('[data-act=restore]').click();
      await said('继续以后会记录');
      await row(idle).waitFor({ state: 'detached' });
    }
    await shot('chosen-only');

    await go('settings');
    const n = t.calls('settings.update');
    for (const end of ['cancel-expand', 'Escape']) {
      await p.click('[data-mode=automatic]');
      await act('accept').waitFor();
      if (end === 'Escape') await p.keyboard.press(end); else await act(end).click();
      await p.locator('dialog').waitFor({ state: 'detached' });
      assert.equal(await p.locator('[data-mode][aria-pressed=true]').getAttribute('data-mode'), 'selected', 'what is saved shows');
    }
    await p.click('[data-mode=automatic]');
    await act('accept').waitFor();
    assert.match(await text('dialog'), /无痕窗口也算在内.*现在还暂停着/);
    assert.equal(t.calls('settings.update'), n);
    await shot('expand');
    await t.readable('the question before more is recorded');
    await act('accept').click();
    await said('改好了，现在还暂停着');
    assert.equal(await p.locator('[data-mode][aria-pressed=true]').getAttribute('data-mode'), 'automatic');
    assert.deepEqual(asked('scope').at(-1), { mode: 'automatic', accept: 3 });
    assert.equal(asked('scope').filter((s) => s.accept).length, 1);
    assert.equal((await host.status()).paused, true);
    const pausedCalls = sent.filter((c) => c.method === 'apps.describe').slice(iconsBeforePause);
    const excludedKeys = new Set(host.disk().apps.filter((a) => a.policy === 'Exclude').map((a) => a.id || a.exe));
    for (const c of pausedCalls) assert.ok(c.params.cacheOnly === true && c.params.keys.every((k) => !excludedKeys.has(k)), 'excluded apps never requested while paused');
    await t.readable('设置');
    await go('time');
    await rec('paused');
    await host.api('tray-pause', {});
    await host.phase('recording');
    await rec('recording');
  });

  await check('T-F5 a dropped connection shows the banner within 1 s, reconnects by itself, never starts the background', async () => {
    const old = await t.drop(), t0 = Date.now();
    await t.banner('conn').waitFor({ timeout: 1000 });
    assert.ok(Date.now() - t0 < 1000);
    assert.equal(await act('start').count(), 0, 'no start button while the background runs');
    assert.match(await t.banner('conn').innerText(), /和后台断开了，它可能正在退出/);
    assert.ok(await p.locator('[data-act=pause]').isDisabled());
    assert.equal(await p.locator('.host[inert] > main .rank').count(), 1, 'what was shown stays, and does nothing');
    assert.equal(await text('#rec .lbt'), '状态未知');
    await shot('disconnected');
    await t.banner('conn').waitFor({ state: 'detached' });
    await rec('recording');
    await p.locator('main.time .it').first().waitFor();
    const next = await host.api('conn');
    assert.ok(next.generation > old.generation && next.epoch === old.epoch, 'same host, new connection');
    const late = await host.api('call', { method: 'capture.setPaused', ref: old, params: { paused: true, baseRev: (await host.status()).captureRev } });
    assert.equal(late.error.code, 'disconnected');
    assert.equal((await host.status()).paused, false, 'old page cannot mutate new connection');
    // Said to be lost for as long as somebody reads.
    for (const id of ['time', 'settings']) {
      await go(id);
      const { epoch, generation } = await host.api('conn');
      await p.evaluate((ref) => { window.gate.push({ kind: 'conn', data: { ...ref, state: 'disconnected', sinceMs: Date.now(), canStart: true, stopping: false } }); }, { epoch, generation });
      await t.banner('conn').waitFor();
      await t.readable(`${id} without a connection`);
      await t.drop();
      await t.banner('conn').waitFor({ state: 'detached' });
      await rec('recording');
    }
  });

  await check('exit from the tray: the page says so, the background drains and exits 0', async () => {
    await host.api('exit', {});
    await p.locator('main[data-phase=stopping], .banner[data-banner=conn]').first().waitFor();
    await shot('exiting');
    assert.equal(await host.exit(), 0);
    await t.readable('after the end');
  });
});

// ---------- earlier days, and what many add up to ----------

scene('days before today, from real V2 days (agreed to three days ago)', { host: { consentDays: 3 } }, async ({ p, host, check, ...t }) => {
  const { text, texts, total, shot } = t;
  const now = Math.floor(Date.now() / 1000), today = Math.floor((now + host.zone.off) / DAY) * DAY - host.zone.off, at = (h) => today - DAY + h * 3600;
  const yesterday = new Date((today - DAY + host.zone.off) * 1000).toISOString().slice(0, 10), prev = p.locator('[data-fk=prev]');

  await check('yesterday is a day of its own; from the list and the timeline to the page of an app and back', async () => {
    await host.feed('Editor', 5400, now - at(10.5));
    await host.feed('Chat', 1800, now - at(11));
    await host.feed('Editor', 2400);
    await total('40分');
    await prev.click();
    await total('2小时');
    assert.match(await text('.which'), /^昨天/);
    assert.deepEqual(await texts('.rank .row :is(.name, .len)'), ['Editor', '1小时30分', 'Chat', '30分']);
    assert.deepEqual(await texts('.it'), ['10:30Chat30分', '09:00Editor1小时30分']);
    assert.equal(await p.locator('.now').count(), 0, 'no "now" on a finished day');
    assert.match(p.url(), new RegExp(`#/day/${yesterday}$`));
    await shot('yesterday');
    for (const from of ['.rank .row', '.it']) {
      await p.locator(from, { hasText: 'Chat' }).click();
      await p.locator('main.app').waitFor();
      // The headline counts from the day's total down to the app's for a moment.
      await p.waitForFunction(() => !document.querySelector('[data-counting]'));
      assert.deepEqual([await text('.self strong'), await text('#total strong'), await texts('.uses .row')], ['Chat', '30分', ['10:30–11:0030分']]);
      assert.match(await text('.which'), /^昨天/);
      if (from === '.it') { await shot('yesterday-app'); await t.readable('an app, yesterday'); await p.goBack(); } else await p.click('[data-act=back]');
      await p.locator('main.time').waitFor();
      assert.match(await t.focus(), from === '.it' ? /^it:/ : /^app:app:Chat$/);
      await total('2小时');
    }
    await p.reload();
    await total('2小时');
    for (let i = 0; i < 2; i++) await prev.click();
    await total('没有记录');
    assert.ok(await prev.isDisabled(), 'no day before it was agreed to');
  });
});

scene('zooming into a day in the window: every way out leads to the whole day', { host: { consentDays: 3 } }, async ({ p, host, check, ...t }) => {
  const { texts, total } = t;
  const now = Math.floor(Date.now() / 1000), today = Math.floor((now + host.zone.off) / DAY) * DAY - host.zone.off, at = (h) => today - DAY + h * 3600;
  const zoomed = p.locator('.hours.zoomed'), gone = () => zoomed.waitFor({ state: 'detached' });
  /** From nine to eleven, over the columns of the whole day. */
  const drag = async () => {
    const box = await p.locator('.hours[data-axis] [data-plot]').boundingBox(), [from, to] = (await p.locator('.hours[data-axis]').getAttribute('data-axis')).split('-').map(Number);
    const x = (hour) => box.x + (box.width * (hour * 3600 - from)) / (to - from), y = box.y + box.height / 2;
    await p.mouse.move(x(9), y);
    await p.mouse.down();
    await p.mouse.move(x(11), y, { steps: 5 });
    await p.mouse.up();
    await zoomed.waitFor();
    assert.deepEqual(await texts('.rank .row :is(.name, .len)'), ['Editor', '1小时30分', 'Chat', '30分']);
  };

  await check('看全天, Esc, Alt with the left arrow, the bar on top', async () => {
    await host.feed('Editor', 5400, now - at(10.5));
    await host.feed('Chat', 1800, now - at(11));
    await host.feed('Editor', 2400);
    await total('40分');
    await p.locator('[data-fk=prev]').click();
    await total('2小时');
    const url = p.url(), entries = await p.evaluate(() => navigation.currentEntry.index);
    const whole = async (how) => {
      await gone();
      await p.waitForFunction((n) => navigation.currentEntry.index === n, entries);
      assert.equal(p.url(), url, how);
    };
    await drag();
    await p.click('[data-fk=whole]');
    await whole('看全天');
    await drag();
    await p.keyboard.press('Escape');
    await whole('Esc');
    await drag();
    await p.keyboard.press('Alt+ArrowLeft');
    await whole('back');
    // Over another page and home again: the whole day.
    await drag();
    await p.click('[data-page=apps]');
    await p.locator('main.apps').waitFor();
    await p.click('[data-page=time]');
    await total('2小时');
    await gone();
  });

  await check('看全天 and then 设置 on a busy page: 设置 is shown, and the way back and 周 still work', async () => {
    const entries = await p.evaluate(() => navigation.currentEntry.index);
    await drag();
    const middle = async (sel) => { const b = await p.locator(sel).boundingBox(); return [b.x + b.width / 2, b.y + b.height / 2]; };
    const spots = [await middle('[data-fk=whole]'), await middle('[data-page=settings]')], cdp = await p.context().newCDPSession(p);
    const busy = p.evaluate(() => { const end = performance.now() + 300; while (performance.now() < end); });
    await new Promise((r) => setTimeout(r, 50));
    await Promise.all([busy, ...spots.flatMap(([x, y]) => ['mousePressed', 'mouseReleased'].map((type) => cdp.send('Input.dispatchMouseEvent', { type, x, y, button: 'left', clickCount: 1 })))]);
    await cdp.detach();
    await p.locator('main.settings').waitFor();
    assert.equal(await p.evaluate(() => navigation.currentEntry.index), entries + 1);
    await p.keyboard.press('Alt+ArrowLeft');
    await total('2小时');
    await gone();
    await p.click('[data-fk="by:week"]');
    await p.waitForFunction(() => location.hash.startsWith('#/week') && !document.querySelector('[aria-busy=true]'));
    await p.click('[data-fk="by:day"]');
    await total('2小时');
  });

  await check('应用 left open over midnight stays where it is, and 概览 comes back whole and live', async () => {
    await drag();
    // Home, and the same of today, which is what a new day takes over.
    await p.click('[data-page=time]');
    await total('40分');
    await p.locator('.hours[data-axis]').focus();
    await p.keyboard.press('+');
    await zoomed.waitFor();
    await p.click('[data-page=apps]');
    await p.locator('main.apps').waitFor();
    const at = () => p.evaluate(() => [navigation.currentEntry.index, location.hash, document.querySelector('main').className]), before = await at();
    // A day passes by the page's clock, and everything is announced as changed.
    await p.evaluate(() => { const real = Date.now.bind(Date); Date.now = () => real() + 86400e3; });
    const { epoch, generation } = await host.api('conn');
    await p.evaluate((ref) => window.gate.push({ kind: 'evt', data: { n: 'resync', ...ref } }), { epoch, generation });
    await p.waitForTimeout(1000);
    assert.deepEqual(await at(), before);
    const cdp = await p.context().newCDPSession(p), box = await p.locator('[data-page=time]').boundingBox(), [x, y] = [box.x + box.width / 2, box.y + box.height / 2];
    const busy = p.evaluate(() => { const end = performance.now() + 300; while (performance.now() < end); });
    await new Promise((r) => setTimeout(r, 50));
    await Promise.all([busy, ...['mousePressed', 'mouseReleased'].map((type) => cdp.send('Input.dispatchMouseEvent', { type, x, y, button: 'left', clickCount: 1 })),
      ...['rawKeyDown', 'keyUp'].map((type) => cdp.send('Input.dispatchKeyEvent', { type, key: '2', code: 'Digit2', windowsVirtualKeyCode: 50 }))]);
    await cdp.detach();
    await p.locator('main.time').waitFor();
    await p.waitForFunction(() => !document.querySelector('.hours.zoomed'));
    await p.click('[data-fk="by:week"]');
    await p.waitForFunction(() => location.hash.startsWith('#/week'));
  });
});

scene('weeks, months and years, from the sums of the real background (agreed to sixteen days ago)', { host: { consentDays: 16 } }, async ({ p, host, check, sent, ...t }) => {
  const { text, texts, shot, go, total } = t, now = Math.floor(Date.now() / 1000), today = Math.floor((now + host.zone.off) / DAY) * DAY - host.zone.off;
  const here = new Date((today + host.zone.off) * 1000), date = (back) => new Date((today - back * DAY + host.zone.off) * 1000).toISOString().slice(0, 10);
  const sinceMonday = (here.getUTCDay() + 6) % 7, sinceFirst = here.getUTCDate() - 1, sinceJanuary = Math.round((here - Date.UTC(here.getUTCFullYear(), 0, 1)) / DAY / 1000);
  // What was used, in order: seconds from today's midnight to its beginning, app, seconds. Whole minutes, so nothing is rounded.
  const use = [];
  for (const [i, back] of [15, 13, 12, 9, 8, 6, 5, 3, 2, 1, 0].entries()) {
    let at = -back * DAY + 9 * 3600 + i * 420;
    for (let j = 0; j < 4; j++) {
      const n = 240 + ((i * 7 + j * 11) % 13) * 120;
      use.push([at, (i + j) % 3 ? 'Editor' : 'Chat', n]);
      // Pauses just short of five minutes and longer, or none.
      at += n + [0, 240, 700, 0][(i + j) % 4];
    }
    if (back === 9 || back === 2) use.push([-(back - 1) * DAY - 720, 'Chat', 1500]);
  }
  /** Seconds of use from one day through another, counted from today. */
  const used = (from, to, app) => use.reduce((n, [at, a, s]) => (app && a !== app ? n : n + Math.max(0, Math.min(at + s, (1 - to) * DAY) - Math.max(at, -from * DAY))), 0);
  const rows = () => texts('.rank .row :is(.name, .len)'), of = (from, to) => ['Editor', 'Chat'].map((a) => [a, used(from, to, a)]).filter((x) => x[1]).sort((a, b) => b[1] - a[1]).flatMap(([a, n]) => [a, say(n)]);
  const there = () => p.evaluate(() => location.hash);

  await check('days.read says of many days what day.read says of each', async () => {
    await host.phase('recording');
    const fed = async (app, at, n) => assert.notEqual(await host.feed(app, n, Math.floor(Date.now() / 1000) - today - at - n), false, `${app} ${at}`);
    for (const [at, app, n] of use) await fed(app, at, n);
    // What is observed is written in lots of 15 seconds, cut at the midnights of UTC, and what is left of a lot waits
    // for what comes next, which in real use never stops coming. So something that is not recorded follows the last use.
    // How much would be left over otherwise depends on where those midnights fall, that is, on the hour of the run.
    const [last, , long] = use.at(-1);
    await fed('Private', last + long, 30);
    const storedToday = async () => {
      const { epoch, generation } = await host.api('conn'), ask = async (method, params) => (await host.api('call', { method, params, ref: { epoch, generation } })).result;
      return (await ask('day.read', { date: date(0), zoneRev: (await ask('zone.get', {})).zoneRev })).day.Snapshot.Unified.TotalSeconds;
    };
    // Six seconds are what the totals below are allowed: a second may fall between one use and the next.
    await until(async () => (await storedToday()) >= used(0, 0) - 6, 'all written', 20000);
    const [days, wrong] = await p.evaluate(async ([from, to]) => {
      const [{ daySum, parseSums }, { parseSnapshot }, { buildDay }, { addDays }] = await Promise.all(['sums', 'contract', 'model', 'time'].map((f) => import(`/data/${f}.js`)));
      const { epoch, generation } = await (await fetch('/bridge/conn')).json(), ref = { epoch, generation };
      const ask = async (method, params) => (await (await fetch('/bridge/call', { method: 'POST', body: JSON.stringify({ ref, method, params }) })).json()).result;
      const { zoneRev } = await ask('zone.get', {}), plain = (d) => JSON.stringify([d.date, d.total, d.runs, d.uses.map((u) => [u.target.key, u.target.name, u.category, u.hour, u.seconds].join()).sort()]);
      const all = parseSums(await ask('days.read', { from, to, zoneRev }), from, to), wrong = [];
      if (all.from !== from) wrong.push(`read back to ${all.from} only`);
      for (let date = to; date >= from; date = addDays(date, -1)) {
        const one = daySum(buildDay(parseSnapshot((await ask('day.read', { date, zoneRev })).day, date, { v2: true }), Infinity)), many = all.days.find((d) => d.date === date);
        if (plain(one) !== plain(many ?? { date, total: 0, runs: [], uses: [] })) wrong.push(`${plain(one)} is not ${many && plain(many)}`);
      }
      return [all.days.map((d) => [d.date, d.total, d.runs.length]), wrong];
    }, [date(16), date(0)]);
    assert.deepEqual(wrong, []);
    // A second may fall between one use and the next: they are fed by the clock.
    assert.deepEqual(days.map(([d]) => d), [0, 1, 2, 3, 5, 6, 8, 9, 12, 13, 15].map(date));
    for (const [d, n] of days) assert.ok(Math.abs(n - used(...Array(2).fill(Math.round((today + host.zone.off) / DAY - Date.parse(d) / 1000 / DAY)))) <= 6, `${d} ${n}`);
    assert.ok(days.some(([, , runs]) => runs > 1), 'longer pauses part the day');
  });

  await check('the week, the month and the year in the background’s numbers; other pages and back lead to the same place', async () => {
    const reads = sent.length, spans = { week: sinceMonday, month: Math.min(16, sinceFirst), year: Math.min(16, sinceJanuary) };
    for (const [by, from] of Object.entries(spans)) {
      await p.click(`[data-fk="by:${by}"]`);
      await total(say(used(from, 0)));
      assert.deepEqual(await rows(), of(from, 0), by);
      await shot(`${by}`);
      await t.readable(`by the ${by}`);
    }
    assert.match(await text('.tick.this'), new RegExp(`^${here.getUTCMonth() + 1}月`));
    await p.click('[data-fk="by:week"]');
    // The week before was recorded whole; as far as ours has come it was so much. On a Monday that is nothing,
    // the day a week ago having no use, and then there is nothing to say.
    const was = used(sinceMonday + 7, 7), diff = used(sinceMonday, 0) - was, delta = `比上周这时候${diff > 0 ? '多' : '少'}`, told = was > 0 && Math.abs(diff) >= 300;
    assert.equal(await p.locator('.delta').count(), Number(told));
    if (told) assert.ok((await text('.delta')).startsWith(delta), delta);
    await p.click('[data-fk=prev]');
    await total(say(used(sinceMonday + 7, sinceMonday + 1)));
    const hash = `#/week/${date(7)}`;
    assert.equal(await there(), hash);
    for (const other of ['apps', 'settings']) {
      await go(other);
      await go('time');
      await total(say(used(sinceMonday + 7, sinceMonday + 1)));
      assert.equal(await there(), hash, `back from ${other}`);
    }
    // One answer held it all; later only today was asked for. 应用 has its times
    // from the list of names, which passes over all history by itself.
    const asked = sent.slice(reads).filter((c) => c.method === 'days.read').map((c) => c.params.from);
    assert.deepEqual([asked.filter((x) => x === date(16)).length, [...new Set(asked)].sort()], [1, [date(16), date(0)]]);
    assert.ok(sent.slice(reads).some((c) => c.method === 'names.read'));
  });

  await check('new use shows by itself and only today is summed up again; a day opens and leads back', async () => {
    await p.click('[data-fk=now]');
    const was = used(sinceMonday, 0), before = sent.length;
    await total(say(was));
    use.push([now - today - 600, 'Editor', 600]);
    await host.feed('Editor', 600);
    await total(say(was + 600));
    assert.ok(sent.slice(before).filter((c) => c.method === 'days.read').every((c) => c.params.from === date(0) && c.params.to === date(0)));
    await p.click(`[data-fk="bar:${date(0)}"]`);
    await total(say(used(0, 0)));
    await p.goBack();
    await total(say(was + 600));
    assert.equal(await t.focus(), `bar:${date(0)}`);
  });

  await check('the page of an app by the week: its own time, and the days it was used', async () => {
    await p.locator('.rank .row', { hasText: 'Editor' }).click();
    await p.locator('main.app').waitFor();
    await total(say(used(sinceMonday, 0, 'Editor')));
    await p.click('[data-fk="by:month"]');
    await total(say(used(Math.min(16, sinceFirst), 0, 'Editor')));
    const days = Array.from({ length: Math.min(16, sinceFirst) + 1 }, (_, i) => used(i, i, 'Editor')).filter(Boolean);
    assert.equal(await text('.uses h2'), `${days.length}天`);
    assert.deepEqual((await texts('.uses .len')), days.slice(0, days.length < 10 ? 10 : 8).map(say));
    await shot('app-month');
    await t.readable('an app by the month');
    await p.click('[data-act=back]');
    await total(say(used(sinceMonday, 0)));
  });

  await check('a new connection: the same week again, read anew', async () => {
    await p.click('[data-fk=prev]');
    await total(say(used(sinceMonday + 7, sinceMonday + 1)));
    const before = sent.length;
    await t.drop();
    await until(() => sent.slice(before).some((c) => c.method === 'days.read'), 'sums over the new connection', 15000);
    await total(say(used(sinceMonday + 7, sinceMonday + 1)));
    assert.equal(await there(), `#/week/${date(7)}`);
    for (const [w, h] of [[720, 560], [1280, 769]]) { await t.size(w, h); await noOverflow(p); }
  });
});

// ---------- while new settings are applied ----------

scene('the page while new settings are applied', { host: { consentDays: 3 }, window: { width: 1100, height: 620 } }, async ({ p, host, check, sent, held, ...t }) => {
  const { act, more, said, rec, go, total, text, texts, shot } = t;
  const cat = p.locator('.self [data-act=set-cat]'), dots = p.locator('.self .dots'), back = p.locator('.self [data-act=restore]');
  const open = async () => { await p.locator('.rank .row', { hasText: 'Editor' }).click(); await p.locator('main.app').waitFor(); };

  await check('another category for the app looked at: the page stays, what was asked for shows but cannot be touched, then the focus comes back', async () => {
    await host.feed('Editor', 1500, 700);
    await host.feed('Chat', 600);
    await total('35分');
    await open();
    assert.equal(await cat.inputValue(), 'Work');
    const same = await t.same(), storeGen = (await host.status()).storeGen;
    await t.hold('settings.update', 'settings.get');
    await cat.focus();
    await cat.selectOption('Study');
    await held('settings.update');
    for (const step of ['save', 'read']) {
      if (step === 'read') { await t.free(); await held('settings.get'); }
      assert.deepEqual([await cat.inputValue(), await cat.isDisabled(), await dots.isDisabled(), await text('.self .cat')], ['Study', true, true, '学习'], step);
      assert.equal(await text('#total strong'), '25分');
    }
    await shot('saving');
    await t.readable('a change on its way');
    await t.free();
    await said('Editor放进学习了');
    await until(() => cat.isEnabled(), 'it can be changed again');
    assert.equal(await cat.inputValue(), 'Study');
    assert.equal(await t.focus(), 'cat-of:Editor');
    assert.ok(await same(), 'the page was not built anew');
    assert.equal((await host.status()).storeGen, storeGen, 'recording goes on through it');
    assert.equal(await p.locator('.banner').count(), 0);
    await p.click('[data-act=back]');
    await total('35分');
    assert.deepEqual(await texts('.tabs button'), ['全部', '学习71%', '沟通29%'], 'what was counted before has gone along');
  });

  await check('an app that is not recorded any more: back to where its page was opened from; taken back at once, or later on its page', async () => {
    await open();
    await more('不再记录');
    await said('不再记录Editor了');
    await p.locator('main.time').waitFor();
    assert.equal(host.disk().apps[0].policy, 'Exclude');
    await total('35分');
    await p.click('.toast .link'); // 撤销
    await said('现在起会记录Editor');
    assert.equal(host.disk().apps[0].policy, 'Standard');
    await open();
    assert.equal(await back.count(), 0);
    await more('不再记录');
    await said('不再记录Editor了');
    await open();
    assert.equal(await text('.self [data-act=restore]'), '恢复记录');
    assert.deepEqual(await p.locator('.self .menu button').allTextContents(), ['改名', '合并…']);
    await shot('left-out-page');
    await t.readable('the page of an app that is left out');
    await back.click();
    await said('现在起会记录Editor');
    await back.waitFor({ state: 'detached' });
    assert.deepEqual(await p.locator('.self .menu button').allTextContents(), ['改名', '合并…', '不再记录']);
  });

  await check('settings that take long to apply: a word about it after a moment, nothing else moves, then all is as before', async () => {
    await more('不再记录');
    await said('不再记录Editor了');
    await rec('recording');
    await open();
    const same = await t.same(), rows = await texts('.uses .row');
    await t.slow();
    const t0 = Date.now();
    await back.click();
    await said('现在起会记录Editor');
    if (Date.now() - t0 < 450) assert.equal(await p.locator('.banner').count(), 0, 'not at once');
    await t.banner('cfg').waitFor();
    assert.ok(Date.now() - t0 >= 600, 'only after a moment');
    await rec('loading');
    assert.deepEqual([await same(), await texts('.uses .row'), await cat.isDisabled()], [true, rows, true]);
    await shot('slow');
    await t.readable('settings that take long');
    await t.done();
    await t.banner('cfg').waitFor({ state: 'detached' });
    await rec('recording');
    await until(() => cat.isEnabled(), 'it can be changed again');
    assert.deepEqual([await same(), await texts('.uses .row')], [true, rows]);
  });

  await check('a second change before the day is read anew: the day stays all the time', async () => {
    await t.hold('day.read');
    await more('不再记录');
    await said('不再记录Editor了');
    await p.locator('main.time').waitFor();
    const same = await t.same(), rows = await texts('.rank .row');
    await held('day.read');
    await t.slow();
    await p.click('.toast .link'); // 撤销
    await t.banner('cfg').waitFor();
    await t.free();
    await p.waitForTimeout(200);
    assert.deepEqual([await same(), await texts('.rank .row')], [true, rows]);
    await t.done();
    await rec('recording');
    await t.banner('cfg').waitFor({ state: 'detached' });
    assert.deepEqual([await same(), await texts('.rank .row')], [true, rows]);
  });

  await check('another name: its page, its past and the way back go by it at once', async () => {
    await open();
    await more('改名');
    await p.locator('[data-fk=name]').fill('写字板');
    await p.keyboard.press('Enter');
    await said('改叫写字板了');
    await until(async () => (await text('.self strong')) === '写字板', 'the page has it');
    await total('25分');
    await p.click('[data-act=back]');
    await until(async () => (await texts('.rank .name')).includes('写字板'), 'so has the list');
    assert.ok((await texts('.it .name')).includes('写字板'));
  });

  await check('a lost connection comes back to 应用 and 设置 with settings read anew', async () => {
    for (const id of ['apps', 'settings']) {
      await go(id);
      const n = t.calls('settings.get');
      await t.drop();
      // Read in one go: half a second later the page may be connected again.
      const gone = await p.waitForFunction(() => document.querySelector('.banner[data-banner=conn]')
        && [document.querySelector('#app h1')?.textContent, document.querySelectorAll('#app :is(li, input, select, button)').length]);
      assert.deepEqual(await gone.jsonValue(), ['连接断开了', 0], 'no setting stays on screen');
      if (id === 'apps') await shot('disconnected-apps');
      await t.banner('conn').waitFor({ state: 'detached' });
      await t.shown(id);
      assert.ok(t.calls('settings.get') > n);
      assert.equal(await p.locator('nav [aria-current]').getAttribute('data-page'), id);
    }
    assert.ok(await act('autostart').isEnabled());
    await go('time');
    await total('35分');
  });
});

// ---------- new data every few seconds ----------

scene('new data while someone is in the middle of something', { host: { consentDays: 3 } }, async ({ p, host, check, sent, ...t }) => {
  const { row, go, total, text, shot } = t;
  const open = () => p.evaluate(() => document.querySelectorAll('select:open, [popover]:popover-open, dialog[open]').length);
  // Half past twelve by the host's clock: all of Chat stays in one bar, whatever the minute is now.
  let ago = (Math.floor(Date.now() / 1000) + host.zone.off) % 3600 + 1800;
  /** A minute more of Chat, stored and read by the page. */
  const more = async () => {
    const n = t.calls('day.read');
    await host.feed('Chat', 60, ago -= 60);
    await until(() => t.calls('day.read') > n, 'the day is read again');
    await p.waitForTimeout(150);
  };

  await check('the menus of an app’s page stay open; the page catches up once they are closed', async () => {
    await host.feed('Editor', 1500, ago + 600);
    await host.feed('Chat', 600, ago);
    await total('35分');
    await p.locator('.rank .row', { hasText: 'Chat' }).click();
    await total('10分');
    for (const [i, menu] of ['[data-act=set-cat]', '.dots'].entries()) {
      await p.click(`.self ${menu}`);
      assert.equal(await open(), 1, menu);
      await more();
      await p.keyboard.press('Alt+ArrowLeft');
      await p.waitForTimeout(100);
      assert.deepEqual([await open(), await text('#total strong')], [1, `${10 + i}分`], 'not closed by new data, nor left by a key');
      await p.keyboard.press('Escape');
      await total(`${11 + i}分`);
      assert.match(await t.focus(), i ? /^more:Chat$/ : /^cat-of:Chat$/);
    }
    await p.keyboard.press('Alt+ArrowLeft');
  });

  await check('what the mouse is on goes on being told', async () => {
    await total('37分');
    await p.locator('.bar .fill').last().hover();
    const tip = () => p.locator('.tip.show').innerText().then(flat, () => null), before = await tip();
    assert.match(before, /Chat/);
    await more();
    await total('38分');
    await until(async () => { const now = await tip(); return now && now !== before; }, 'with the new numbers');
  });

  await check('应用: an open menu, a half-typed name and its input method are left alone; the times follow now and then', async () => {
    await go('apps');
    const chat = row('chat.exe'), used = () => chat.locator('.used').innerText().then(flat);
    assert.equal(await used(), '13分');
    /** The page asks for the times of the week again when it last did so half a minute ago. */
    const later = () => p.evaluate(() => { const now = Date.now; Date.now = () => now() + 31000; });
    /** A minute more, stored but for the writer's last few seconds: it writes fifteen at a time. */
    const stored = async (app) => {
      const { write } = await host.status(), had = write.committed + write.pending;
      await host.feed(app, 60, ago -= 60);
      await until(async () => (await host.status()).write.committed >= had + 46, `the minute of ${app} is stored`);
    };
    // A minute is stored in several changes, and the page reads at the first it hears of
    // once it may: so the minute is stored first, and another change comes after.
    const fed = async (want) => {
      await stored('Chat');
      await later();
      await stored('Editor');
      await until(async () => (await used()) === want, `${want} in the week, not ${await used()}`);
    };
    await chat.locator('select').click();
    assert.equal(await open(), 1);
    await fed('14分');
    assert.equal(await open(), 1);
    await p.keyboard.press('Escape');
    await t.more('改名', row('editor.exe'));
    const input = await p.$('[data-fk=name]'), cdp = await p.context().newCDPSession(p);
    await cdp.send('Input.imeSetComposition', { text: 'bianji', selectionStart: 6, selectionEnd: 6 });
    await fed('15分');
    assert.deepEqual(await input.evaluate((e) => [e.isConnected, e === document.activeElement, e.value]), [true, true, 'bianji'], 'still the same field');
    await cdp.send('Input.insertText', { text: '编辑' });
    assert.equal(await input.inputValue(), '编辑', 'the input method ends what it began');
    await p.keyboard.press('Alt+ArrowLeft');
    await p.waitForTimeout(100);
    assert.deepEqual([await open(), await input.inputValue()], [1, '编辑'], 'a question is answered or put away first');
    await shot('typing');
    await p.click('[data-fk=save-name]');
    await t.said('改叫编辑了');
  });
});

scene('recorded just after the times of 应用 were read', { host: { consentDays: 3 } }, async ({ p, host, check, ...t }) => {
  await check('it is in them half a minute later, with nothing else happening', async () => {
    const used = () => t.row('editor.exe').locator('.used').innerText().then(flat);
    const shows = (want) => until(async () => (await used()) === want, `${want} in the week`);
    /** Ten minutes of Editor, stored but for the writer's last few seconds. */
    const stored = async (endAgo) => {
      const { write } = await host.status(), had = write.committed + write.pending;
      await host.feed('Editor', 600, endAgo);
      await until(async () => (await host.status()).write.committed >= had + 586, 'the ten minutes are stored');
    };
    await stored(1500);
    // The page's clock, which the check moves on.
    await p.clock.install({ time: Date.now() });
    await t.go('apps');
    await shows('10分');
    await stored(100);
    await p.waitForTimeout(1000); // heard of, and too soon to read again
    assert.equal(await used(), '10分');
    await p.clock.fastForward(31000);
    await shows('20分');
  });
});

// ---------- a long list ----------

const many = Array.from({ length: 60 }, (_, i) => ({ id: `v${(i + 1).toString(16).padStart(32, '0')}`, exe: `Tool${String(i + 1).padStart(2, '0')}.exe`, name: `工具 ${String(i + 1).padStart(2, '0')}`, category: i % 3 ? 'Work' : 'Uncategorized', policy: i % 10 === 9 ? 'Exclude' : 'Standard', source: 'user' }));

scene('sixty apps', { host: { settings: { apps: many } } }, async ({ p, host, check, sent, ...t }) => {
  const { act, offer, go, said, text, texts, shot } = t;
  const count = () => p.locator('#list li').count(), tab = (id) => p.click(`[data-dact=tab][data-tab=${id}]`);

  await check('forty at a time, by category, and found by typing without losing the field', async () => {
    await go('apps');
    assert.deepEqual(await texts('[data-dact=tab]'), ['全部54', '工作36', ...FIVE.slice(1), '未分类18', '不记录6']);
    assert.deepEqual([await count(), await text('#list .rest')], [40, '另外14个']);
    const next = await p.locator('#list li').last().getAttribute('data-exe');
    await act('more').click();
    assert.equal(await count(), 54);
    assert.equal(await act('more').count(), 0);
    assert.ok(await p.evaluate((exe) => document.activeElement.closest('li').previousElementSibling.dataset.exe === exe, next), 'on with the first of the new ones');
    await tab('off');
    assert.equal(await count(), 6);
    await tab('Uncategorized');
    assert.equal(await count(), 18);
    await tab('all');
    assert.equal(await count(), 40);
    const field = await p.$('#app [data-dact=search]');
    await field.click();
    await p.keyboard.type('tool3');
    assert.deepEqual([await count(), await text('#list h2'), await p.locator('#list li.out').count()], [10, '找到10个', 1], '30 to 39, also the one that is left out');
    assert.equal(await p.locator('[data-dact=tab][aria-pressed=true]').count(), 0, 'they may be in any list');
    assert.ok(await field.evaluate((e) => e.isConnected && e === document.activeElement), 'typing goes on in the same field');
    await p.keyboard.type('x');
    assert.equal(await text('#list'), '没找到');
    await t.readable('nothing found');
    await p.keyboard.press('Escape');
    assert.deepEqual([await count(), await field.inputValue()], [40, '']);
    await shot('many');
    await t.readable('many apps');
    await t.size(390, 780);
    await noOverflow(p);
    await t.size(1280, 860);
  });

  await check('a change far down keeps the place, quick or slow; so does the way to an app and back', async () => {
    const top = t.scrolled, last = p.locator('#list li').last(), exe = await last.getAttribute('data-exe');
    await last.scrollIntoViewIfNeeded();
    const was = await top();
    assert.ok(was > 100);
    await last.locator('select').selectOption('Study');
    await said('放进学习了');
    assert.equal(await top(), was);
    await t.slow();
    await t.more('改名', last);
    await p.locator('[data-fk=name]').fill('换了名字');
    await p.keyboard.press('Enter');
    await t.banner('cfg').waitFor();
    assert.equal(await p.locator('main.apps [inert] select, main.apps select:enabled').count(), await p.locator('main.apps select').count());
    assert.ok(await p.evaluate(() => document.querySelector('main.apps .shelf').inert || !document.querySelector('main.apps select:enabled')), 'nothing can be changed before it is known to hold');
    await shot('slow-apps');
    await t.readable('settings that take long, on 应用');
    await t.done();
    await t.banner('cfg').waitFor({ state: 'detached' });
    await until(() => last.locator('select').isEnabled(), 'it can be changed again');
    assert.deepEqual([await last.locator('.name').innerText(), await last.locator('select').inputValue(), await top(), await last.getAttribute('data-exe')], ['换了名字', 'Study', was, exe]);
    await last.locator('.open').click();
    await p.locator('main.app').waitFor();
    assert.equal(await text('#total'), '没用过');
    await p.click('[data-act=back]');
    await t.shown('apps');
    await until(async () => (await top()) === was, 'the list as it was left');
    assert.match(await t.focus(), /^app:/);
    await t.more('不再记录', last);
    await said('不再记录');
    assert.equal(await top(), was);
    assert.deepEqual(await texts('[data-dact=tab]'), ['全部53', '工作36', ...FIVE.slice(1), '未分类17', '不记录7']);
  });

  await check('a picker with many: 60 rows, the rest by typing; what is already left out says so', async () => {
    await p.route('**/bridge/list', async (route) => {
      const more = Array.from({ length: 70 }, (_, i) => ({ id: `c${(i + 1).toString(16).padStart(32, '0')}`, exe: `Found${i + 1}.exe`, name: `找到的 ${i + 1}`, category: 'Uncategorized' }));
      await route.fulfill({ json: [...more, (({ id, exe, name, category }) => ({ id, exe, name, category }))(many[9])] });
    });
    await tab('off');
    await act('except').click();
    await p.click('[data-source=system]');
    await offer('Found1.exe').waitFor();
    assert.equal(await p.locator('dialog .app').count(), 60);
    assert.match(await text('dialog .found'), /还有11个$/);
    assert.equal(await t.focus(), 'search');
    await p.keyboard.type('找到的 70');
    await until(async () => (await p.locator('dialog .app').count()) === 1, 'found by name');
    await p.locator('dialog [data-dact=search]').fill('Tool10');
    assert.ok(await offer('Tool10.exe').locator('button', { hasText: '已经不记录' }).isDisabled());
    await shot('picker-many');
    await act('close-picker').click();
    assert.equal(await t.focus(), 'except');
    await p.unroute('**/bridge/list');
  });

  await check('应用 and 设置 scroll as a whole, the bar too, and open at their top; the list of a picker scrolls alone', async () => {
    const at = async (want) => { await until(async () => Math.abs((await t.scrolled()) - want) < 2, `scrolled to ${want}, not ${await t.scrolled()}`); return p.evaluate(() => document.querySelector('.top').getBoundingClientRect().bottom); };
    const end = () => p.evaluate(() => { const r = document.querySelector('#root'); return r.scrollHeight - r.clientHeight; });
    await p.emulateMedia({ reducedMotion: 'reduce' });
    await t.size(1000, 300);
    for (const id of ['settings', 'apps', 'settings', 'apps']) {
      await go(id);
      await at(0);
      const all = await end();
      assert.ok(all > 60, `${id}: ${all}`);
      await p.mouse.move(500, 20);
      await p.mouse.wheel(0, 9000);
      assert.ok(await at(all) < 0, `${id}: the bar went along`);
      await p.evaluate(() => document.activeElement.blur());
      await p.keyboard.press('Home');
      assert.ok(await at(0) > 0);
      await p.keyboard.press('End');
      await at(all);
      // Out of sight now, as whoever goes by keys may press it all the same.
      await p.evaluate((id) => document.querySelector(`[data-page=${id === 'apps' ? 'settings' : 'apps'}]`).click(), id);
    }
    await t.size(1000, 420);
    await go('apps');
    await tab('off');
    await p.route('**/bridge/list', (route) => route.fulfill({ json: Array.from({ length: 30 }, (_, i) => ({ id: `d${(i + 1).toString(16).padStart(32, '0')}`, exe: `Found${i + 1}.exe`, name: `找到的 ${i + 1}`, category: 'Uncategorized' })) }));
    await act('except').click();
    await p.click('[data-source=system]');
    await offer('Found30.exe').waitFor();
    const list = p.locator('dialog .found'), was = await t.scrolled();
    await list.hover();
    await p.mouse.wheel(0, 9000);
    await until(() => list.evaluate((e) => e.scrollTop > 0 && e.scrollTop + e.clientHeight > e.scrollHeight - 2), 'the list at its end');
    await p.mouse.wheel(0, 9000);
    await p.mouse.move(8, 8);
    await p.mouse.wheel(0, was ? -9000 : 9000);
    await p.evaluate(() => document.activeElement.blur());
    await p.keyboard.press(was ? 'Home' : 'End');
    await p.waitForTimeout(150);
    assert.equal(await t.scrolled(), was, 'the page behind it stays');
    await act('close-picker').click();
    await p.unroute('**/bridge/list');
    await p.emulateMedia({ reducedMotion: null });
    await t.size(1280, 860);
  });
});

scene('nothing chosen yet', { host: { consentDays: 3 } }, async ({ p, host, check, ...t }) => {
  const { act, row, offer, go, said, text, texts, shot, total } = t;

  await check('only chosen apps, and none is: that is said, leads to where they are chosen, and nothing is counted', async () => {
    // Someone may have told it to record all that is used, and changes that before anything was.
    await go('settings');
    await p.click('[data-mode=automatic]');
    await act('accept').click();
    await said('用到的都会记录');
    for (const exe of ['editor.exe', 'chat.exe']) {
      await go('apps');
      await t.more('不再记录', row(exe));
      await said('不再记录');
    }
    await go('settings');
    assert.equal(await text('[data-dact=see]'), '不记录的应用2');
    await p.click('[data-mode=selected]');
    await said('还没选应用，现在什么都不记录');
    assert.equal(await text('[data-dact=see]'), '选中的应用0');
    await shot('nothing-chosen');
    await p.click('.toast .link'); // 去选
    await t.shown('apps');
    assert.deepEqual([await text('#list'), await texts('[data-dact=tab]')], ['全部添加还没选应用', ['全部', ...FIVE, '不记录2']]);
    await t.readable('nothing chosen');
    await host.feed('Browser', 300, 600);
    await go('time');
    await total('还没有记录');
    await go('apps');
    await act('add').click();
    await p.click('[data-source=running]');
    await offer('chrome.exe').locator('button', { hasText: /^记录$/ }).click();
    await offer('chrome.exe').locator('button:disabled', { hasText: '已经在记录' }).waitFor();
    await act('close-picker').click();
    assert.deepEqual(await texts('[data-dact=tab]'), ['全部1', ...FIVE, '未分类1', '不记录2']);
    await host.phase('recording');
    await host.feed('Browser', 300);
    await go('time');
    await total('5分');
  });
});

// ---------- categories of one's own ----------

scene('categories of one’s own', { host: { consentDays: 3 } }, async ({ p, host, check, sent, ...t }) => {
  const { row, go, more, said, text, texts, shot, total } = t;
  const field = p.locator('[data-fk=name]'), editor = row('editor.exe'), chat = row('chat.exe');
  const names = () => texts('[data-dact=tab]'), exes = () => p.locator('#list li').evaluateAll((xs) => xs.map((x) => x.dataset.exe)), tab = (id) => p.click(`[data-dact=tab][data-tab="${id}"]`);
  const asked = () => sent.filter((c) => c.method === 'settings.update').map((c) => c.params.patch), kept = () => JSON.parse(readFileSync(join(host.data, 'categories.json'), 'utf8'));
  /** What wears one of the colours, by its word. */
  const wears = (sel, word) => until(() => p.evaluate(([sel, word]) => { const e = document.querySelector(sel); return e && getComputedStyle(e).getPropertyValue('--hue') === getComputedStyle(document.documentElement).getPropertyValue(`--c-${word}`); }, [sel, word]), `${sel} in ${word}`);
  const gone = () => p.locator('dialog').waitFor({ state: 'detached' });
  let own = '';

  await check('one made for an app right in its menu: a name that will do, a colour, its place before 其他; all the app was ever used counts as that', async () => {
    // Never backwards in time; a minute is left for what is fed last. Not end
    // to end: a fed run begins a second early by the clock of its own call, and
    // one second lost would put a share on the other side of its rounding.
    await host.feed('Chat', 1200, DAY + 3660);
    await host.feed('Editor', 3600, DAY);
    await host.feed('Editor', 1500, 760);
    await host.feed('Chat', 600, 100);
    await total('35分');
    await go('apps');
    assert.deepEqual(await names(), ['全部2', '工作1', '学习', '沟通1', '娱乐', '其他', '不记录']);
    const gen = (await host.status()).storeGen;
    await editor.locator('select').selectOption('new');
    await field.waitFor();
    assert.deepEqual([await t.focus(), await editor.locator('select').inputValue(), await text('dialog h2')], ['name', 'Work', '新分类'], 'nothing has changed yet');
    for (const [typed, why] of [['', /起个名字/], ['  ', /起个名字/], ['工作', /已经有这个分类/], ['未分类', /不能用/], ['字'.repeat(21), /最多 20 个字/], ['a\u202eb', /有的字符不能用/]]) {
      await field.fill(typed);
      await field.press('Enter');
      assert.match(await p.locator('#ask-why').innerText(), why, typed);
      assert.equal(await field.getAttribute('aria-invalid'), 'true');
    }
    await t.readable('a name that will not do for a category');
    await field.fill(' 写代码 ');
    assert.equal(await p.locator('#ask-why').innerText(), '');
    assert.equal(await p.locator('.hues :checked').getAttribute('value'), 'teal', 'one that none of the others has');
    await p.click('[data-fk="hue:indigo"]');
    await wears('dialog .key', 'indigo');
    await shot('category-new');
    assert.deepEqual(asked(), []);
    await p.keyboard.press('Enter');
    await said('Editor放进写代码了');
    ({ id: own } = kept().list.find((c) => c.name === '写代码'));
    assert.deepEqual(asked(), [{ category: { action: 'add', id: own, name: '写代码', colour: 'indigo', apps: ['editor.exe'], at: 4 } }]);
    assert.deepEqual([await names(), await editor.locator('select').inputValue()], [['全部2', '工作', '学习', '沟通1', '娱乐', '写代码1', '其他', '不记录'], own]);
    assert.deepEqual([host.disk().apps[0].category, Object.values(kept().apps)], ['Other', [own]], 'an older version can read its own file');
    assert.equal((await host.status()).storeGen, gen, 'recording goes on through it');
    await t.readable('a category of one’s own');
    await go('time');
    await total('35分');
    assert.deepEqual(await texts('.tabs button'), ['全部', '沟通29%', '写代码71%'], 'in the order of the list');
    await wears(`.tabs [data-cat="${own}"] .key`, 'indigo');
    await wears('.rank li', 'indigo');
    await shot('category-today');
    await t.readable('today with a category of one’s own');
    await p.click('[data-fk=prev]');
    await total('1小时20分');
    assert.deepEqual(await texts('.tabs button'), ['全部', '沟通25%', '写代码75%'], 'also what was used before there was such a category');
    await p.click(`[data-fk="cat:${own}"]`);
    await total('1小时');
    await p.click('[data-fk="by:month"]');
    assert.deepEqual(await texts('.tabs [aria-pressed=true]').then((x) => x.map((y) => y.replace(/<?\d+%/, ''))), ['写代码'], 'also in the sums of many days');
    await p.click('[data-fk="cat:"]');
    await p.click('[data-fk="by:day"]');
    await p.click('[data-fk=now]');
  });

  await check('several apps at once; the page of an app says the same', async () => {
    await go('apps');
    await p.locator('[data-fk="tab:Study"]').focus();
    await p.keyboard.press('Enter');
    assert.deepEqual([await t.focus(), await text('#list h2')], ['tab:Study', '学习'], 'the focus stays where it is');
    await tab('Entertainment');
    assert.equal(await text('#list'), '娱乐修改添加还没有应用');
    await p.click('[data-fk=fill]');
    assert.deepEqual([await texts('dialog li'), await text('dialog h2')], [['Editor写代码', 'Chat沟通'], '放进娱乐'], 'with where they are now');
    assert.ok(await p.locator('[data-fk=put]').isDisabled(), 'none is ticked');
    await p.click('[data-fk="pick:Editor"]');
    await p.click('dialog li[data-name=Chat]');
    assert.equal(await text('[data-fk=put]'), '放进去（2）');
    await p.click('[data-fk="pick:Editor"]');
    assert.equal(await text('[data-fk=put]'), '放进去（1）', 'and not after all');
    await p.click('dialog li[data-name=Editor]');
    await shot('category-fill');
    await t.readable('several apps for a category');
    await p.click('[data-fk=put]');
    await said('2 个应用放进娱乐了');
    assert.deepEqual(asked().at(-1), { categories: { keys: ['editor.exe', 'chat.exe'], category: 'Entertainment' } }, 'in one go');
    assert.deepEqual([await names(), await exes()], [['全部2', '工作', '学习', '沟通', '娱乐2', '写代码', '其他', '不记录'], ['editor.exe', 'chat.exe']]);
    await p.click('[data-fk=fill]');
    assert.equal(await text('dialog .found'), '没有别的应用了');
    await p.keyboard.press('Escape');
    await gone();
    assert.equal(await t.focus(), 'fill');
    await editor.locator('.open').click();
    await p.locator('main.app').waitFor();
    assert.equal(await p.locator('.self select').inputValue(), 'Entertainment');
    await p.locator('.self select').selectOption(own);
    await said('Editor放进写代码了');
    await p.click('[data-act=back]');
    await t.shown('apps');
    assert.deepEqual([await names(), await exes()], [['全部2', '工作', '学习', '沟通', '娱乐1', '写代码1', '其他', '不记录'], ['chat.exe']], 'the list it was opened from');
    await chat.locator('select').selectOption('Communication');
    await said('Chat放进沟通了');
  });

  await check('another name and colour: everywhere at once, and one picked in 概览 stays picked', async () => {
    await go('time');
    await p.click(`[data-fk="cat:${own}"]`);
    await total('25分');
    await go('apps');
    await tab(own);
    await p.click('[data-fk=edit-cat]');
    assert.deepEqual([await field.inputValue(), await p.locator('.hues :checked').getAttribute('value'), await text('dialog .acts')], ['写代码', 'indigo', '删除取消保存']);
    await field.press('Enter');
    await gone();
    const n = asked().length;
    await p.click('[data-fk=edit-cat]');
    await field.fill('沟通');
    await field.press('Enter');
    assert.match(await p.locator('#ask-why').innerText(), /已经有这个分类/);
    await field.fill('编程 👩‍💻');
    await p.click('[data-fk="hue:moss"]');
    await p.click('[data-fk=save-name]');
    await said('改好了');
    assert.deepEqual(asked().slice(n), [{ category: { action: 'edit', id: own, name: '编程 👩‍💻', colour: 'moss' } }], 'not sent when nothing was changed');
    assert.deepEqual([await names(), await text('#list h2'), await editor.locator('select').evaluate((e) => e.querySelector('button').textContent)], [['全部2', '工作', '学习', '沟通1', '娱乐', '编程👩‍💻1', '其他', '不记录'], '编程👩‍💻', '编程 👩‍💻']);
    assert.equal(await t.focus(), 'edit-cat');
    await go('time');
    await total('25分');
    assert.deepEqual(await texts('.tabs [aria-pressed=true]'), ['编程👩‍💻71%']);
    await wears('.tabs [aria-pressed=true] .key', 'moss');
    await p.reload();
    await total('35分');
    assert.deepEqual(await texts('.tabs button'), ['全部', '沟通29%', '编程👩‍💻71%'], 'read again');
  });

  await check('one taken away and brought back as it was; one looked at in 概览 is not looked at any more', async () => {
    await p.click(`[data-fk="cat:${own}"]`);
    await total('25分');
    await go('apps');
    await tab(own);
    await t.keepOffers();
    await p.click('[data-fk=edit-cat]');
    await p.click('[data-fk=remove-cat]');
    await said('编程 👩‍💻删掉了，1 个应用没有分类了');
    assert.deepEqual([await names(), await p.locator('[data-dact=tab][aria-pressed=true]').getAttribute('data-tab'), await editor.locator('select').inputValue()], [['全部2', '工作', '学习', '沟通1', '娱乐', '其他', '未分类1', '不记录'], 'all', 'Uncategorized']);
    assert.equal(await t.focus(), 'tab:all');
    await shot('category-gone');
    await t.readable('a category taken away');
    await go('time');
    await total('35分');
    assert.deepEqual([await texts('.tabs button'), await texts('.tabs [aria-pressed=true]')], [['全部', '沟通29%', '未分类71%'], ['全部']]);
    await p.click('.toast .link'); // 撤销
    await said('编程 👩‍💻回来了');
    await until(async () => (await texts('.tabs button')).join() === '全部,沟通29%,编程👩‍💻71%', 'as it was');
    assert.deepEqual([kept().list.map((c) => c.name), Object.values(kept().apps)], [['工作', '学习', '沟通', '娱乐', '编程 👩‍💻', '其他'], [own]]);
    // The same while it is on screen.
    const { colour, name } = kept().list.find((c) => c.id === own);
    await p.click(`[data-fk="cat:${own}"]`);
    await total('25分');
    await host.change({ category: { action: 'remove', id: own } });
    await total('35分');
    assert.deepEqual(await texts('.tabs [aria-pressed=true]'), ['全部']);
    await host.change({ category: { action: 'add', id: own, name, colour, apps: ['editor.exe'], at: 4 } });
    await until(async () => (await texts('.tabs button')).join() === '全部,沟通29%,编程👩‍💻71%', 'back from elsewhere');
  });

  await check('one of the first five can go as well; what is found later is in none then', async () => {
    await go('apps');
    for (const id of ['Communication', 'Other']) {
      await tab(id);
      await p.click('[data-fk=edit-cat]');
      await p.click('[data-fk=remove-cat]');
      await said(id === 'Other' ? /^其他删掉了/ : '沟通删掉了，1 个应用没有分类了');
    }
    assert.deepEqual(await names(), ['全部2', '工作', '学习', '娱乐', '编程👩‍💻1', '未分类1', '不记录']);
    const { storeGen } = await host.status();
    await host.change({ scope: { mode: 'automatic', accept: 3 } });
    await until(async () => { const s = await host.status(); return s.storeGen > storeGen && s.phase === 'recording'; }, 'whatever is used is recorded');
    await host.feed('Browser', 60);
    await until(async () => (await host.status()).apps === 3, 'found');
    await until(async () => (await names())[0] === '全部3', 'listed');
    assert.deepEqual(await names(), ['全部3', '工作', '学习', '娱乐', '编程👩‍💻1', '未分类2', '不记录']);
    // A new one is the last then.
    await p.click('[data-fk=new-cat]');
    await field.fill('聊天');
    await field.press('Enter');
    await said('聊天加好了');
    assert.deepEqual([await names(), await text('#list'), await t.focus()], [['全部3', '工作', '学习', '娱乐', '编程👩‍💻1', '聊天', '未分类2', '不记录'], '聊天修改添加还没有应用', 'fill']);
    assert.equal(asked().at(-1).category.colour, 'teal');
    await p.keyboard.press('Enter');
    assert.deepEqual(await texts('dialog li b'), ['Chat', 'GoogleChrome', 'Editor'], 'those in none first');
  });

  await check('by the keyboard alone: made, coloured, filled', async () => {
    await p.keyboard.press('Escape');
    await gone();
    await p.locator('[data-fk=new-cat]').focus();
    await p.keyboard.press('Enter');
    await p.keyboard.type('读书');
    await p.keyboard.press('Tab');
    assert.match(await t.focus(), /^hue:/);
    const was = await p.locator('.hues :checked').getAttribute('value');
    assert.equal(was, 'indigo', 'the next one that nobody has');
    await p.keyboard.press('ArrowRight');
    const now = await p.locator('.hues :checked').getAttribute('value');
    assert.notEqual(now, was);
    await p.keyboard.press('Enter');
    await said('读书加好了');
    assert.equal(await t.focus(), 'fill');
    await p.keyboard.press('Enter');
    assert.match(await t.focus(), /^pick:/);
    await p.keyboard.press('Space');
    for (let i = 0; i < 4; i++) await p.keyboard.press('Tab');
    assert.equal(await t.focus(), 'put');
    await p.keyboard.press('Enter');
    await said(/放进读书了撤销$/); // several at once can be taken back too
    assert.equal(await p.locator('#list li').count(), 1);
    assert.equal(kept().list.at(-1).colour, now);
  });

  await check('in narrow windows, and what went wrong is told', async () => {
    for (const [w, h] of [[1000, 640], [720, 560], [390, 780]]) {
      await t.size(w, h);
      await noOverflow(p);
      await shot(`category-${w}`);
      await p.click('[data-fk=edit-cat]');
      await noOverflow(p);
      await p.keyboard.press('Escape');
      await gone();
      await p.click('[data-fk=fill]');
      await noOverflow(p);
      await p.keyboard.press('Escape');
      await gone();
    }
    await t.size(1280, 860);
    // Another window took it away while someone gives it another name here.
    const id = kept().list.at(-1).id;
    await p.click('[data-fk=edit-cat]');
    await field.fill('看书');
    await host.change({ category: { action: 'remove', id } });
    await until(async () => (await names()).every((x) => !x.startsWith('读书')), 'gone behind the question');
    assert.equal(await field.inputValue(), '看书', 'the question itself stays');
    await p.click('[data-fk=save-name]');
    await said(/没有改成|这样改不行/);
    await t.readable('a change that did not go through');
  });
});

const crowd = ['teal', 'indigo', 'rose', 'moss', 'brown', 'lake', 'amber', 'violet', 'coral', 'grey', 'puce'];
scene('as many categories as there can be, with long names', { host: { settings: { apps: many }, categories: { list: Array.from({ length: 64 }, (_, i) => ({ id: `k${(i + 1).toString(16).padStart(8, '0')}`, name: i % 8 ? `分类 ${i + 1}` : `名字很长很长很长很长很长的分类${String(i + 1).padStart(2, '0')}`, colour: crowd[i % 11] })) } } }, async ({ p, host, check, ...t }) => {
  const { row, go, said, text, texts, shot } = t;

  await check('the list scrolls by itself beside the apps, long names are cut, and there cannot be one more', async () => {
    await go('apps');
    // The five are gone: whatever was in one of them is in none.
    assert.equal(await p.locator('[data-dact=tab]').count(), 67);
    assert.ok((await texts('[data-dact=tab]')).includes('未分类54'));
    const side = p.locator('.side');
    assert.ok(await side.evaluate((e) => e.scrollHeight > e.clientHeight));
    assert.ok(await p.locator('[data-fk=new-cat]').isDisabled());
    await p.locator('#list li').last().scrollIntoViewIfNeeded();
    assert.ok(await t.scrolled() > 200);
    await until(() => side.evaluate((e) => { const r = e.getBoundingClientRect(); return r.top >= 0 && r.bottom <= innerHeight; }), 'the list goes along, and its end is there to be reached');
    const top = await t.scrolled();
    await p.locator('[data-fk="tab:off"]').scrollIntoViewIfNeeded();
    assert.equal(await t.scrolled(), top);
    for (const [w, h] of [[1280, 860], [720, 560], [390, 780]]) { await t.size(w, h); await noOverflow(p); await shot(`categories-many-${w}`); }
    await t.size(1280, 860);
    await t.readable('sixty-four categories');
    const menu = p.locator('#list li select').first();
    await menu.selectOption('k00000001');
    await said('放进名字很长很长很长很长很长的分类01了');
    await t.readable('a long name');
    await menu.selectOption('new');
    await said('最多 64 个分类');
    assert.equal(await menu.inputValue(), 'k00000001');
    assert.equal(await p.locator('dialog').count(), 0);
  });

  await check('someone goes on typing while another window changes the settings', async () => {
    const find = await p.$('#app [data-dact=search]');
    await find.evaluate((e) => { document.querySelector('#root').scrollTop = 0; e.focus(); });
    await p.keyboard.type('工具 2');
    assert.equal(await text('#list h2'), '找到10个');
    const n = t.calls('settings.get');
    await host.change({ category: { action: 'remove', id: 'k00000002' } });
    await host.change({ change: { action: 'edit', id: many[20].id, exe: many[20].exe, name: '别的名字', category: 'Uncategorized' } });
    await until(async () => t.calls('settings.get') > n && (await p.locator('[data-dact=tab]').count()) === 66, 'drawn anew around it');
    await until(async () => (await text('#list h2')) === '找到9个', 'found anew');
    assert.deepEqual(await find.evaluate((e) => [e.isConnected, e === document.activeElement, e.value]), [true, true, '工具 2']);
    await p.keyboard.type('5');
    assert.equal(await text('#list h2'), '找到1个');
    assert.ok(await p.locator('[data-fk=new-cat]').isEnabled(), 'there is room again');
  });
});

// ---------- after a crash ----------

scene('after a run that did not end cleanly', { host: { settings: { apps: many.slice(0, 3) }, unclean: true } }, async ({ p, host, check, ...t }) => {
  await check('it records on and says so, with nothing to press; 知道了 removes the line', async () => {
    await t.rec('recording');
    await t.banner('unclean').waitFor();
    assert.match(await t.text('[data-banner=unclean]'), /^上次没有正常退出，已自动继续记录。/);
    assert.equal((await host.status()).paused, false);
    await t.go('apps');
    await t.shot('unclean');
    await t.readable('after a run that did not end cleanly');
    await t.banner('unclean').locator('[data-dismiss=unclean]').click();
    await t.banner('unclean').waitFor({ state: 'detached' });
    assert.equal((await host.status()).paused, false);
    assert.equal(await p.locator('#list li').count(), 3);
  });
});

scene('after a run that ended badly', { host: { settings: { apps: many.slice(0, 3) }, lastExit: { code: 11, reason: 'source_failed', lost: 2 } } }, async ({ p, host, check, ...t }) => {
  await check('one line, 知道了 removes it and survives reload while still recording; error keeps it', async () => {
    await t.rec('recording');
    await t.banner('last').waitFor();
    assert.equal(await p.locator('.banner').count(), 1, 'one event, one line');
    assert.equal(await t.banner('unclean').count(), 0);
    assert.match(await t.text('[data-banner=last]'), /上次运行时记录中断过.*确认丢了2秒.*已自动继续记录。/);
    await t.size(720, 560);
    await noOverflow(p);
    await t.shot('bad-run-720');
    await t.readable('after a run that ended badly');
    await t.size(1280, 860);

    // Failed dismiss keeps the line and shows the toast without touching the background.
    await p.route('**/bridge/call', async (route) => {
      const body = JSON.parse(route.request().postData() ?? '{}');
      if (body.method !== 'notice.dismiss') return route.continue();
      await route.fulfill({ json: { ...body.ref, error: { code: 'internal', retry: false } } });
    });
    const btn = t.banner('last').locator('[data-dismiss=last]');
    await btn.click();
    await t.said('没关掉，再点一次试试');
    assert.equal(await t.banner('last').count(), 1);
    assert.equal((await host.status()).paused, false);
    assert.equal((await host.status()).lastExit, 'source_failed');
    await p.unroute('**/bridge/call');

    // Slow click: a status update between mouse down and mouse up must not replace the button.
    const box = await btn.boundingBox();
    const cx = box.x + box.width / 2, cy = box.y + box.height / 2;
    await p.evaluate(() => { window.__btn = document.querySelector('[data-dismiss=last]'); });
    await p.mouse.move(cx, cy);
    await p.mouse.down();
    const [cur, conn] = await Promise.all([host.status(), host.api('conn')]);
    await p.evaluate(({ st, c }) => {
      window.gate.push({ kind: 'evt', data: { epoch: c.epoch, generation: c.generation, n: 'status.changed', p: { ...st, statusRev: st.statusRev + 10 } } });
      // Keep the subsequent refreshStatus newer than the synthetic push above.
      window.gate.spoil['status.get'] = (a) => { a.result.statusRev += 20; };
    }, { st: cur, c: conn });
    const same = await p.evaluate(() => window.__btn?.isConnected && window.__btn === document.querySelector('[data-dismiss=last]'));
    assert.equal(same, true, 'button element was not replaced');
    await p.mouse.up();
    await t.banner('last').waitFor({ state: 'detached' });
    assert.equal(await t.focus(), 'nav:time', 'focus returns to current page button in top bar');
    assert.equal((await host.status()).paused, false, 'closing leaves recording as it is');

    // Reload: still gone from the background, still recording.
    await p.reload();
    await t.rec('recording');
    await p.locator('main.time').waitFor();
    assert.equal(await t.banner('last').count(), 0);
    assert.equal((await host.status()).paused, false);

    // Ongoing notice has no 知道了 button.
    const [cur2, conn2] = await Promise.all([host.status(), host.api('conn')]);
    await p.evaluate(({ st, c }) => {
      window.gate.push({ kind: 'evt', data: { epoch: c.epoch, generation: c.generation, n: 'status.changed', p: { ...st, read: 'stalled', statusRev: st.statusRev + 100 } } });
    }, { st: cur2, c: conn2 });
    await t.banner('read').waitFor();
    assert.equal(await t.banner('read').locator('[data-dismiss]').count(), 0, 'ongoing notice cannot be closed');
    await t.readable('a notice of something that goes on');
  });
});

scene('after settling into home', { host: { settings: { apps: many.slice(0, 3) }, settled: 'update' } }, async ({ p, host, check, ...t }) => {
  await check('the settled line shows, 知道了 removes it and it stays away after a reload', async () => {
    await t.banner('settled').waitFor();
    assert.equal(await t.text('[data-banner=settled]'), '换成新版了。解压的文件夹可以删掉。知道了');
    await t.readable('moved into the new version');
    await t.banner('settled').locator('[data-dismiss=settled]').click();
    await t.banner('settled').waitFor({ state: 'detached' });
    assert.equal((await host.status()).settled, undefined);
    await p.reload();
    await p.locator('main.time').waitFor();
    assert.equal(await t.banner('settled').count(), 0);
  });
});

// ---------- the light of the viewer's own hour ----------

scene('the window by day and by night', { host: { consentDays: 3 } }, async ({ p, host, check, turn, ...t }) => {
  const told = () => host.api('light'), top = () => p.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--top'));

  await check('the title bar is told the colour at the top of the page: at once, at every change, never the same twice', async () => {
    await p.locator('main.time').waitFor();
    const list = [[await top(), true]];
    assert.deepEqual(await told(), list, 'night where the viewer is, though it is early afternoon at the host');
    for (const look of ['light', 'light', 'dark']) {
      await turn(look);
      const now = [await top(), look === 'dark'];
      if (now.join() !== list.at(-1).join()) list.push(now);
      await until(async () => (await told()).length >= list.length, 'told');
      assert.deepEqual(await told(), list);
    }
    assert.equal(list.length, 3);
    await p.reload();
    await p.locator('main.time').waitFor();
    assert.deepEqual(await told(), [...list, list[2]], 'a page opened anew tells it again');
  });

  await check('whatever the light, date and hour are the host’s; a menu, a half-typed name and the focus outlast its change', async () => {
    await host.feed('Editor', 1500, 60);
    await t.total('25分');
    const day = new Date((Math.floor(Date.now() / 1000) + host.zone.off) * 1000);
    for (const look of ['light', 'dark']) {
      await turn(look);
      assert.match(await t.text('.which'), new RegExp(`^今天${day.getUTCMonth() + 1}月${day.getUTCDate()}日`));
      const [hour, over] = await p.evaluate(() => { const o = document.querySelector('.orb').getBoundingClientRect(), x = o.left + o.width / 2; return [[...document.querySelectorAll('.bars li')].findIndex((li) => { const r = li.getBoundingClientRect(); return x >= r.left - 1 && x <= r.right + 1; }), document.querySelectorAll('.bars li').length]; });
      assert.equal(24 - over + hour, day.getUTCHours(), 'over the hour it is there');
      assert.deepEqual([await p.locator('.orb .sun').isVisible(), await p.locator('.orb .moon').isVisible()], [look === 'light', look === 'dark']);
    }
    await t.go('apps');
    await t.more('改名', t.row('editor.exe'));
    const field = p.locator('[data-fk=name]');
    await field.fill('写到一半');
    await turn('light');
    assert.deepEqual([await field.inputValue(), await field.evaluate((e) => e === document.activeElement)], ['写到一半', true]);
    await p.keyboard.press('Escape');
    await t.row('editor.exe').locator('.dots').click();
    await turn('dark');
    assert.equal(await p.locator('[popover]:popover-open').count(), 1);
    await p.keyboard.press('Escape');
    await t.go('settings');
    await p.click('[data-mode=automatic]');
    await turn('light');
    assert.equal(await p.locator('dialog[open]').count(), 1);
    await t.act('cancel-expand').click();
  });

  await check('a window process that cannot colour its title bar changes nothing else', async () => {
    for (const answer of [(route) => route.abort(), (route) => route.fulfill({ body: 'no' })]) {
      await p.route('**/bridge/light', answer);
      await t.go('time');
      await p.reload();
      await t.total('25分');
      await turn('light');
      await turn('dark');
      await p.unroute('**/bridge/light');
    }
  });
});

// ---------- the look one likes ----------

scene('外观: when the window is light and when dark, and in which colours', { host: { consentDays: 3 } }, async ({ p, host, check, ...t }) => {
  const { go, said, shot, size } = t, kept = () => host.api('look'), told = () => host.api('light'), press = (key) => p.click(`[data-fk="${key}"]`);
  /** Light or dark, the accent, the top of the window, and the colour of a category. */
  const now = () => p.evaluate(() => { const s = getComputedStyle(document.documentElement); return [document.documentElement.className, ...['--main', '--top', '--c-lake'].map((x) => s.getPropertyValue(x))]; });
  const is = (look, hue) => until(async () => { const n = await now(); return n[0] === look && (hue === undefined || n[1] === hue); }, `${look} ${hue ?? ''}`);
  const address = () => p.evaluate(() => new URLSearchParams(location.search).get('look')), pressed = () => p.locator('.looks [aria-pressed=true]').evaluateAll((xs) => xs.map((x) => x.dataset.fk));
  const mini = (theme) => p.evaluate((i) => { const e = document.querySelectorAll('.mini')[i]; return [e.classList.contains('dark'), getComputedStyle(e).getPropertyValue('--main')]; }, theme === 'day' ? 0 : 1);
  /** Of which of the two nothing is to be seen as things are. */
  const idle = () => p.locator('.theme').evaluateAll((xs) => xs.map((x) => x.classList.contains('idle')));
  const LAKE = '#387b92', NIGHT = '#62aec8';

  await check('with the sky, until told to be light, dark or as Windows is: at once, for good, and the title bar goes along', async () => {
    await host.feed('Editor', 1500, 700);
    await go('settings');
    assert.deepEqual([await pressed(), await kept(), await address()], [['look:sky', 'tint:day-0', 'tint:night-0'], null, null]);
    await is('dark', NIGHT);
    await shot('look');
    await press('look:day');
    await is('light', LAKE);
    await until(async () => (await address()) === 'day.222-100.222-100', 'kept');
    const [first] = await kept();
    assert.deepEqual([first.mode, first.day.hue, first.day.rich, first.night.hue, first.night.rich], ['day', 222, 100, 222, 100]);
    assert.match(`${first.day.pane} ${first.night.pane}`, /^#[0-9a-f]{6} #[0-9a-f]{6}$/);
    assert.ok(parseInt(first.day.pane.slice(1, 3), 16) > 180 && parseInt(first.night.pane.slice(1, 3), 16) < 60, 'what the window shows before its page is there');
    const bar = async () => { const [look, , top] = await now(); assert.deepEqual((await told()).at(-1), [top, look === 'dark']); };
    await bar();
    assert.deepEqual([await mini('day'), await mini('night'), await idle()], [[false, LAKE], [true, NIGHT], [false, true]], 'either is still there to be seen');
    await press('look:night');
    await is('dark', NIGHT);
    assert.deepEqual(await idle(), [true, false]);
    await bar();
    await p.emulateMedia({ colorScheme: 'light' });
    await press('look:system');
    await is('light');
    assert.deepEqual(await idle(), [false, false]);
    await p.emulateMedia({ colorScheme: 'dark' });
    await is('dark');
    await bar();
    await until(async () => (await address()) === 'system.222-100.222-100', 'kept');
    await p.reload();
    await is('dark');
    await p.emulateMedia({ colorScheme: 'light' });
    await is('light');
    await t.shown('settings');
    assert.deepEqual(await pressed(), ['look:system', 'tint:day-0', 'tint:night-0'], 'as it was left');
    await p.emulateMedia({ colorScheme: null });
    assert.equal((await kept()).length, 3, 'once each');
  });

  await check('a colour for the day and another for the night; the categories keep theirs', async () => {
    await press('look:day');
    await is('light', LAKE);
    const [, , top, lake] = await now(), n = (await kept()).length;
    await press('tint:day-3');
    const [, rose, , same] = await now();
    assert.ok(rose !== LAKE && same === lake);
    assert.notEqual((await now())[2], top, 'the sky goes along');
    await press('tint:night-5');
    assert.equal((await now())[1], rose, 'that of the night waits for the night');
    const [, moss] = await mini('night');
    assert.notEqual(moss, NIGHT);
    await until(async () => (await address()) === 'day.350-100.125-100', 'kept');
    assert.deepEqual((await kept()).slice(n).map((x) => [x.mode, x.day.hue, x.night.hue]), [['day', 350, 222], ['day', 350, 125]]);
    await press('look:night');
    await is('dark', moss);
    await go('time');
    await t.total('25分');
    await shot('look-moss');
    await go('settings');
    assert.deepEqual(await pressed(), ['look:night', 'tint:day-3', 'tint:night-5']);
  });

  await check('turned by oneself: the window follows the slider, and it is kept once let go', async () => {
    const hue = p.locator('[data-fk="slide:night-hue"]'), rich = p.locator('[data-fk="slide:night-rich"]');
    assert.ok(!(await hue.isVisible()));
    const n = (await kept()).length, was = await now();
    await press('tint:night-own');
    assert.deepEqual([await hue.inputValue(), await rich.inputValue(), await now(), (await kept()).length], ['125', '100', was, n], 'it begins with what there is');
    const box = await hue.boundingBox(), seen = new Set();
    await p.mouse.move(box.x + box.width * 125 / 359, box.y + box.height / 2);
    await p.mouse.down();
    for (let i = 1; i <= 3; i++) { await p.mouse.move(box.x + box.width * (0.35 + i * 0.09), box.y + box.height / 2); seen.add((await now())[1]); }
    // The settings change elsewhere meanwhile, and are read again: the page waits for the hand.
    const early = t.calls('settings.get');
    await host.change({ autostart: true });
    await until(() => t.calls('settings.get') > early, 'read');
    await p.waitForTimeout(300);
    for (let i = 4; i <= 6; i++) { await p.mouse.move(box.x + box.width * (0.35 + i * 0.09), box.y + box.height / 2); seen.add((await now())[1]); }
    assert.ok(seen.size >= 5, [...seen].join());
    assert.equal((await kept()).length, n, 'not while it moves');
    await p.mouse.up();
    await until(async () => (await kept()).length === n + 1, 'kept once');
    const at = Number(await hue.inputValue());
    assert.ok(at > 300 && at < 340, `${at}`);
    await until(() => t.act('autostart').isChecked(), 'and catches up');
    await rich.focus();
    await p.keyboard.press('End');
    await p.keyboard.press('ArrowLeft');
    await until(async () => (await address()) === `night.350-100.${at}-149`, 'by the keys');
    assert.deepEqual((await pressed()).at(-1), 'tint:night-own');
    await shot('look-own');
    await host.change({ autostart: false });
    await until(async () => !(await t.act('autostart').isChecked()) && (await t.focus()) === 'slide:night-rich', 'the focus stays');
    await p.reload();
    await t.shown('settings');
    assert.deepEqual([await hue.inputValue(), await rich.inputValue(), await rich.isVisible(), await p.locator('[data-fk="slide:day-hue"]').isVisible()], [`${at}`, '149', true, false], 'neither is one of the dots');
    await press('tint:night-0');
    await is('dark', NIGHT);
    assert.ok(!(await hue.isVisible()));
  });

  await check('one at a time, and of those that come meanwhile only the last; what was not kept is told', async () => {
    const asked = [];
    let go1 = () => {};
    const first = new Promise((ok) => { go1 = ok; });
    // The first one is not kept, which is of no interest any more.
    await p.route('**/bridge/look', async (route) => { const n = asked.push(route.request().postDataJSON().day.hue); if (n === 1) await first; await route.fulfill({ json: n > 1 }); });
    for (const i of [1, 2, 4, 6]) await press(`tint:day-${i}`);
    assert.deepEqual(asked, [265]);
    go1();
    await until(() => asked.length === 2, 'the last one');
    await until(async () => (await address()) === 'night.160-100.222-100', 'kept');
    assert.deepEqual([asked, await p.locator('.toast.show').count()], [[265, 160], 0]);
    for (const [i, broken] of [[1, (route) => route.fulfill({ json: false })], [2, (route) => route.abort()]]) {
      await p.unroute('**/bridge/look');
      await p.route('**/bridge/look', broken);
      await press(`tint:day-${i}`);
      await said('没存住，再试一次');
      assert.equal(await address(), 'night.160-100.222-100', 'opened again it would be the one before');
      assert.equal((await pressed())[1], `tint:day-${i}`, 'until then it is worn');
      await p.click('.toast', { force: true }).catch(() => {});
    }
    await p.unroute('**/bridge/look');
    await press('look:sky');
    await until(async () => (await address()) === 'sky.300-100.222-100', 'all of it at the next choice');
  });

  await check('every word can be read in any of the colours', async () => {
    for (let i = 1; i < 8; i++) {
      await press(`tint:day-${i}`);
      await press(`tint:night-${i}`);
      await t.readable(`设置 in colour ${i}`);
      if (i % 3 !== 1) continue;
      await go('apps');
      await t.readable(`应用 in colour ${i}`);
      await go('settings');
    }
    await press('tint:day-own');
    await press('tint:night-own');
    for (const [w, h] of [[1000, 700], [720, 560], [390, 780]]) {
      await size(w, h);
      await noOverflow(p);
      await shot(`look-${w}`);
    }
    await t.readable('the sliders in a narrow window');
  });

  await check('傍晚: the light before sunset at any hour, in the colours of the day, and so when opened again', async () => {
    /** The colours of the window as it is, top to foot. */
    const lies = (el = ':root') => p.evaluate((el) => { const s = getComputedStyle(document.querySelector(el)); return ['--top', '--middle', '--foot'].map((x) => s.getPropertyValue(x)); }, el);
    const rows = () => p.locator('.looks .modes button').evaluateAll((xs) => new Set(xs.map((x) => `${x.offsetTop} ${x.offsetHeight}`)).size);
    const DUSK = ['#b8b6e0', '#dbc9dc', '#f2dfde'];
    await size(1280, 800);
    for (const theme of ['day', 'night']) await press(`tint:${theme}-0`);
    await press('look:day');
    await is('light', LAKE);
    const noon = await lies();
    assert.deepEqual(await p.locator('.looks .modes button').allTextContents(), ['跟天色', '跟系统', '白天', '傍晚', '夜里']);
    await shot('look-day-1280');
    await press('look:dusk');
    await is('light', LAKE);
    assert.deepEqual(await lies(), DUSK);
    assert.ok(noon.every((c, i) => c !== DUSK[i]), `${noon}`);
    assert.deepEqual([await pressed(), await idle(), await mini('day'), await lies('.mini')], [['look:dusk', 'tint:day-0', 'tint:night-0'], [false, true], [false, LAKE], DUSK]);
    assert.equal(await p.locator('.mini b').first().textContent(), '傍晚');
    await until(async () => (await address()) === 'dusk.222-100.222-100', 'kept');
    const saved = await host.api('saved-look');
    assert.deepEqual([saved.mode, saved.day.pane, saved.night.pane.slice(0, 1)], ['dusk', DUSK[1], '#'], 'the window has the page’s colour before the page is there');
    assert.deepEqual((await told()).at(-1), [DUSK[0], false], 'and the title bar that of its top');
    await p.emulateMedia({ colorScheme: 'dark' });
    await p.waitForTimeout(100);
    assert.deepEqual(await lies(), DUSK, 'whatever Windows has');
    await p.emulateMedia({ colorScheme: null });
    assert.equal(await rows(), 1);
    await shot('look-dusk-1280');

    // Started again the window process opens the page at what it kept (desktop/internal/ui/look.go).
    await p.goto(`${host.origin}/desktop.html?look=${[saved.mode, ...[saved.day, saved.night].map((x) => `${x.hue}-${x.rich}`)].join('.')}`);
    await t.total('25分');
    assert.deepEqual([await lies(), (await now())[0]], [DUSK, 'light']);
    await readable(p, '概览 in the dusk');
    await go('apps');
    await readable(p, '应用 in the dusk');
    await go('settings');
    assert.deepEqual(await pressed(), ['look:dusk', 'tint:day-0', 'tint:night-0'], 'as it was left');
    // Not t.readable, which turns the window dark too: the dusk never is. The card
    // of the night is faded on purpose while it is idle, as it is beside 白天, so it
    // is read here as it is under the pointer.
    for (let i = 0; i < 8; i++) {
      await press(`tint:day-${i}`);
      await p.hover('.theme.idle');
      await readable(p, `设置 in the dusk, colour ${i}`);
    }
    await press('tint:day-0');
    await size(720, 560);
    await noOverflow(p);
    assert.equal(await rows(), 1, 'the five in one row in the narrowest window');
    await shot('look-dusk-720');
  });

  await check('what failed can be read in the dusk wherever it has scrolled to, and by the sky near sunset', async () => {
    const line = p.locator('.data-say.bad');
    /** A backup into the data's own directory is refused; the line that says so, at rest and near the top. */
    const refused = async (look, where, picture) => {
      await size(1280, 800);
      await p.goto(`${host.origin}/desktop.html?look=${look}`);
      await p.locator('main:not([data-wait])').waitFor();
      await go('settings');
      await host.api('choose', join(host.data, 'inside.otbak'));
      await press('data:backup');
      await line.waitFor();
      assert.equal((await now())[0], 'light');
      if (picture) await shot(picture);
      // The card of the night is faded on purpose while it is idle, and not what is asked about here.
      await p.evaluate(() => document.querySelector('.theme.idle')?.classList.remove('idle'));
      await readable(p, `${where}, at rest`);
      await size(720, 560);
      for (const y of [4, 100]) {
        // As far as the page goes: it may end before the line is that high.
        const ends = await line.evaluate((e, y) => { const r = document.querySelector('#root'); r.scrollTop += e.getBoundingClientRect().y - y; return r.scrollTop >= r.scrollHeight - r.clientHeight - 1; }, y);
        const at = (await line.boundingBox()).y;
        assert.ok(Math.abs(at - y) < 3 || (ends && at > y && at < 100), `scrolled there, ${at}`);
        await readable(p, `${where}, ${y} below the top`);
      }
    };
    // Lake blue, and the tints whose sky is darkest or furthest off.
    for (const tint of ['222-100', '51-150', '354-150', '147-150', '0-0']) await refused(`dusk.${tint}.222-100`, `the dusk in ${tint}`, tint === '222-100' && 'refused-dusk');
    // By the sky on an afternoon of midwinter, when the sun sets just before five.
    for (const [hour, minute] of [[16, 10], [16, 35], [16, 56]]) {
      await p.clock.setFixedTime(await p.evaluate(([h, m]) => new Date(2026, 11, 22, h, m).getTime(), [hour, minute]));
      for (const tint of ['222-100', '51-150']) await refused(`sky.${tint}.222-100`, `by the sky at ${hour}:${minute} in ${tint}`);
    }
  });
});

// ---------- the records themselves ----------

scene('备份、恢复和导出 (agreed to three days ago)', { host: { consentDays: 3 } }, async ({ p, host, check, ...t }) => {
  const { text, total, go, shot, size } = t, press = (key) => p.click(`[data-fk="${key}"]`);
  const now = Math.floor(Date.now() / 1000), today = Math.floor((now + host.zone.off) / DAY) * DAY - host.zone.off, at = (h) => today - DAY + h * 3600;
  const date = (back) => new Date((today - back * DAY + host.zone.off) * 1000).toISOString().slice(0, 10);
  /** As the dialogs say a date. */
  const say = (d) => `${d.slice(0, 4)}年${Number(d.slice(5, 7))}月${Number(d.slice(8))}日`;
  const mine = mkdtempSync(join(tmpdir(), 'ohmytai-e2e-mine-')), file = (name) => join(mine, name), choose = (path) => host.api('choose', path);
  const told = (words) => p.locator('.data-say', { hasText: words }).waitFor();
  const idle = () => until(async () => (await p.locator('.data .pane button:enabled').count()) === 3, 'ready for another');
  const csv = (path) => readFileSync(path, 'utf8').split('\r\n').filter(Boolean).map((line) => line.split(','));
  /** What the views are made of, as the background answers it: the snapshot of each day. */
  const views = (days) => p.evaluate(async (days) => {
    const { epoch, generation } = await (await fetch('/bridge/conn')).json(), ref = { epoch, generation };
    const ask = async (method, params) => (await (await fetch('/bridge/call', { method: 'POST', body: JSON.stringify({ ref, method, params }) })).json()).result;
    const { zoneRev } = await ask('zone.get', {}), out = [];
    for (const d of days) out.push({ date: d, ...(await ask('day.read', { date: d, zoneRev })).day.Snapshot });
    return out;
  }, days);
  /** Both lights, as pictures. */
  const both = async (name) => { for (const look of ['light', 'dark']) { await t.turn(look); await readable(p, `${name}, ${look}`); await shot(`${name}-${look}`); } };
  let kept;

  await check('设置 has the three of them, and does nothing until a file is picked', async () => {
    await host.feed('Editor', 5400, now - at(10.5));
    await host.feed('Chat', 1800, now - at(11.5));
    await host.feed('Editor', 2400, 1200);
    await total('40分');
    await go('settings');
    await p.locator('.data').waitFor();
    await idle();
    assert.match(await text('.data'), /^数据备份与导出备份恢复导出表格$/);
    await both('data');
    await size(720, 560);
    await noOverflow(p);
    await size(1280, 860);
    await press('data:backup');
    await idle();
    assert.equal(await p.locator('.data-say').isVisible(), false, 'nothing was picked, nothing is said');
    assert.equal(await p.locator('.data progress').isVisible(), false);
  });

  await check('one file holds it all; not in the app’s own directory', async () => {
    await choose(join(host.data, 'inside.otbak'));
    await press('data:backup');
    await told('备份失败：请放到 OhMyTai 数据目录以外的地方');
    await shot('refused');
    assert.equal(existsSync(join(host.data, 'inside.otbak')), false);
    // A look to be restored along with the rest.
    await press('look:day');
    await until(async () => existsSync(join(host.data, 'look.json')), 'the look is kept');
    await idle();
    await choose(file('mine.otbak'));
    await press('data:backup');
    await told('备份好了');
    kept = readFileSync(file('mine.otbak'));
    assert.equal(kept.subarray(0, 2).toString(), 'PK');
    await shot('backed-up');
    // The keyboard is back where it was, not lost with the button that waited.
    assert.equal(await t.focus(), 'data:backup');
    await press('look:sky');
  });

  await check('a CSV of the days asked for: by app and day, or every stretch, with the time zone in each row', async () => {
    await idle();
    await press('data:export');
    const box = p.locator('dialog.export'), range = () => text('dialog .data-range');
    await box.waitFor();
    assert.equal(await range(), `${say(date(29))}至${date(29).slice(0, 4) === date(0).slice(0, 4) ? say(date(0)).slice(5) : say(date(0))}`);
    assert.equal(await box.locator('.cal').isVisible(), false);
    assert.match(await text('dialog'), /时区(Etc\/\S*?)?UTC[+-]\d\d:00/);
    await press('data:daily');
    await press('data:all');
    await choose(file('daily.csv'));
    await box.locator('[data-fk="data:go"]').click();
    await told('导出好了');
    assert.equal(readFileSync(file('daily.csv')).subarray(0, 3).toString('hex'), 'efbbbf', 'Excel reads it as UTF-8');
    const rows = csv(file('daily.csv'));
    assert.deepEqual(rows[0], ['\ufeff日期', '应用', '分类', '秒', '时区', '网站']);
    // To the second what the views are made of.
    assert.deepEqual(rows.slice(1).map((r) => [r[0], r[1], Number(r[3])]), (await views([date(1), date(0)])).flatMap((v) => v.AppsRanking.map((u) => [v.date, u.Name, u.Seconds])));
    assert.deepEqual(rows.slice(1).map((r) => r.slice(0, 3)), [[date(1), 'Editor', '工作'], [date(1), 'Chat', '沟通'], [date(0), 'Editor', '工作']]);
    assert.ok(rows.slice(1).every((r) => /^(Etc\/\S+ )?UTC[+-]\d\d:00$/.test(r[4])), rows[1][4]);
    assert.ok(rows.slice(1).every((r) => r[5] === ''), 'no website where none are recorded');

    await idle();
    await press('data:export');
    await press('data:custom');
    await box.locator('.cal').waitFor();
    // The first click begins a stretch of days, the second ends it; here yesterday alone.
    if (date(1).slice(0, 7) !== date(0).slice(0, 7)) await press('cal:month-before');
    await p.click(`[data-day="${date(1)}"]`);
    await p.click(`[data-day="${date(1)}"]`);
    assert.equal(await range(), say(date(1)));
    assert.equal(await p.locator('.cal .days [aria-pressed=true]').count(), 1);
    await both('export');
    await size(720, 560);
    await noOverflow(p);
    assert.ok((await box.boundingBox()).y >= 0 && await box.locator('[data-fk="data:go"]').isVisible());
    await size(1280, 860);
    await choose(file('stretches.csv'));
    await box.locator('[data-fk="data:go"]').click();
    await told('导出好了');
    const lines = csv(file('stretches.csv'));
    assert.deepEqual(lines[0], ['\ufeff日期', '开始', '结束', '应用', '分类', '秒', '时区', '网站']);
    const [seen] = await views([date(1)]), clock = (s) => s.slice(11, 19);
    assert.deepEqual(lines.slice(1).map((r) => [r[0], r[1], r[2], r[3], Number(r[5])]), seen.Unified.Timeline.map((x) => [date(1), clock(x.Start), clock(x.End), x.App, (Date.parse(x.End) - Date.parse(x.Start)) / 1000]));
    assert.deepEqual(lines.slice(1).map((r) => r.slice(3, 5)), [['Editor', '工作'], ['Chat', '沟通']]);
  });

  await check('what is no backup is refused, and a backup is asked about before it replaces anything', async () => {
    await idle();
    writeFileSync(file('notes.otbak'), 'not one of these');
    await choose(file('notes.otbak'));
    await press('data:restore');
    await told('打开备份失败：这不是 OhMyTai 的备份');
    writeFileSync(file('cut.otbak'), kept.subarray(0, kept.length - 40));
    await choose(file('cut.otbak'));
    await press('data:restore');
    await told('打开备份失败：');
    assert.equal(await p.locator('dialog').count(), 0);
    // Meanwhile more is recorded and recording is paused.
    await idle();
    await host.feed('Chat', 600);
    await go('time');
    await total('50分');
    await go('settings');
    await host.api('tray-pause', {});
    await host.phase('paused');
    await idle();
    await choose(file('mine.otbak'));
    await press('data:restore');
    const box = p.locator('dialog.restore');
    await box.waitFor();
    assert.match(await text('dialog'), new RegExp(`^用备份替换现在的数据？备份时间\\d+年\\d+月\\d+日\\d\\d:\\d\\d记录日期${say(date(1))}至.*现在的数据会先自动备份。取消替换$`));
    // Said on the clock the dates are on: the background's zone, not the browser's.
    const [, hh, mm] = /备份时间\d+年\d+月\d+日(\d\d):(\d\d)/.exec(await text('dialog'));
    const ago = ((Math.floor(Date.now() / 1000) + host.zone.off) / 60 - hh * 60 - Number(mm) + 1440) % 1440;
    assert.ok(ago < 10, `${hh}:${mm} is ${ago} minutes ago`);
    assert.equal(await t.focus(), 'data:cancel', 'Enter alone replaces nothing');
    await both('restore');
    await p.keyboard.press('Escape');
    await box.waitFor({ state: 'detached' });
    await until(async () => !existsSync(join(host.data, 'transfer', 'restore')), 'what was unpacked is dropped');
    assert.equal(await t.focus(), 'data:restore');
    assert.equal((await host.status()).storeGen, 1);
    assert.equal(existsSync(join(host.data, 'backups')), false);
  });

  await check('restored: the old records and look are back, what was paused stays paused, and the replaced data is kept', async () => {
    await press('look:night');
    await t.turn('dark');
    await idle();
    await choose(file('mine.otbak'));
    await press('data:restore');
    await p.locator('dialog.restore [data-fk="data:go"]').click();
    await told('恢复好了。换下来的数据在数据目录的 backups 里');
    await host.phase('paused');
    assert.equal(readdirSync(join(host.data, 'backups')).filter((n) => /^auto-.*\.otbak$/.test(n)).length, 1);
    // The look in the backup was that of the day.
    await until(async () => (await p.evaluate(() => document.documentElement.className)) === 'light', 'the look of the backup');
    assert.equal(await p.locator('[data-fk="look:day"]').getAttribute('aria-pressed'), 'true');
    assert.equal(await p.evaluate(() => new URLSearchParams(location.search).get('look').split('.')[0]), 'day');
    await shot('restored');
    await go('time');
    await total('40分');
    await p.locator('#rec[data-state=paused]').waitFor();
    assert.equal(host.disk().consent.granted, true);
    assert.equal(host.disk().paused, true);
  });
  rmSync(mine, { recursive: true, force: true });
});

scene('从备份恢复 over data that cannot be read (agreed to three days ago)', { host: { consentDays: 3 } }, async ({ p, host, check, ...t }) => {
  const { text, total, go, shot, size } = t, press = (key) => p.click(`[data-fk="${key}"]`);
  const mine = mkdtempSync(join(tmpdir(), 'ohmytai-e2e-mine-')), file = join(mine, 'mine.otbak'), choose = () => host.api('choose', file);
  const told = (words) => p.locator('.data-say', { hasText: words }).waitFor();
  const idle = () => until(async () => (await p.locator('.data .pane button:enabled').count()) === 3, 'ready for another');
  const both = async (name) => { for (const look of ['light', 'dark']) { await t.turn(look); await readable(p, `${name}, ${look}`); await shot(`${name}-${look}`); } };
  const db = join(host.data, 'ohmytai.db'), box = p.locator('dialog.restore');
  /** Two records of one moment: recording goes on, but the data no longer verifies. */
  const change = (sql) => {
    const d = new DatabaseSync(db);
    d.exec(sql);
    d.close();
  };
  const spoil = () => change('INSERT INTO spans(start_s,end_s,kind,app,domain,category) SELECT start_s+1, end_s+1, kind, app, domain, category FROM spans WHERE kind IN (1,2,3) LIMIT 1');
  /** Takes out what spoil put in: the record that begins inside another. */
  const mend = () => change('DELETE FROM spans WHERE start_s IN (SELECT a.start_s+1 FROM spans a WHERE a.kind IN (1,2,3) AND a.end_s > a.start_s+1)');
  const aside = () => (existsSync(join(host.data, 'unreadable')) ? readdirSync(join(host.data, 'unreadable')) : []);

  await check('looking healthy, a restore asks again once it finds the data unreadable, and putting that away changes nothing', async () => {
    await host.feed('Editor', 2400, 1200);
    await total('40分');
    await go('settings');
    await p.locator('.data').waitFor();
    await idle();
    await choose();
    await press('data:backup');
    await told('备份好了');
    await host.api('tray-pause', {});
    await host.phase('paused');
    await idle();
    spoil();
    await choose();
    await press('data:restore');
    await box.waitFor();
    assert.match(await text('dialog'), /现在的数据会先自动备份。取消替换$/);
    await box.locator('[data-fk="data:go"]').click();
    await box.locator('p', { hasText: '读不出来' }).waitFor();
    assert.match(await text('dialog'), /现在的数据读不出来，原始文件会另存一份。取消替换$/);
    assert.equal(await p.locator('.data-say').isVisible(), false, 'the question says it; nothing has failed');
    assert.equal(await t.focus(), 'data:cancel');
    await both('restore-unreadable');
    await size(720, 560);
    await noOverflow(p);
    await size(1280, 860);
    await p.keyboard.press('Escape');
    await box.waitFor({ state: 'detached' });
    await until(async () => !existsSync(join(host.data, 'transfer', 'restore')), 'what was unpacked is dropped');
    assert.deepEqual(aside(), []);
    assert.equal((await host.status()).phase, 'paused');
  });

  await check('confirmed, but the data reads by then: it is backed up as usual and no unreadable folder is named', async () => {
    await idle();
    await choose();
    await press('data:restore');
    await box.locator('[data-fk="data:go"]').click();
    await box.locator('p', { hasText: '读不出来' }).waitFor();
    mend();
    await box.locator('[data-fk="data:go"]').click();
    await told('恢复好了。换下来的数据在数据目录的 backups 里');
    await host.phase('paused');
    assert.deepEqual(aside(), []);
    await idle();
    spoil();
  });

  await check('confirmed, the old files are kept as they were and the backup takes their place', async () => {
    await idle();
    const before = readFileSync(db);
    await choose();
    await press('data:restore');
    await box.locator('[data-fk="data:go"]').click();
    await box.locator('p', { hasText: '读不出来' }).waitFor();
    await box.locator('[data-fk="data:go"]').click();
    await told('恢复好了。原来的文件在数据目录的 unreadable 里');
    await host.phase('paused');
    assert.equal(aside().length, 1);
    assert.deepEqual(readFileSync(join(host.data, 'unreadable', aside()[0], 'ohmytai.db')), before);
    await go('time');
    await total('40分');
  });

  await check('stopped on a database that needs recovery, the page offers the restore and asks again before setting it aside', async () => {
    spoil();
    writeFileSync(`${db}-journal`, 'left behind');
    await host.change({ scope: { mode: 'automatic', accept: 3 } });
    await host.phase('recovery_needed');
    await p.locator('[data-phase=recovery_needed] [data-fk="data:rescue"]:enabled').waitFor();
    assert.match(await text('#app'), /数据库需要恢复.*数据库读不出来。.*重试从备份恢复…/);
    await both('recovery-needed');
    const before = readFileSync(db);
    await choose();
    await press('data:rescue');
    await box.waitFor();
    assert.match(await text('dialog'), /现在的数据会先自动备份。取消替换$/);
    await box.locator('[data-fk="data:go"]').click();
    await box.locator('p', { hasText: '读不出来' }).waitFor();
    assert.match(await text('dialog'), /现在的数据读不出来，原始文件会另存一份。取消替换$/);
    assert.deepEqual(readFileSync(db), before, 'nothing moved yet');
    await both('recovery-restore');
    await box.locator('[data-fk="data:go"]').click();
    await t.said('恢复好了');
    await host.phase('paused');
    assert.equal(existsSync(`${db}-journal`), false);
    assert.equal(aside().length, 2);
    assert.ok(aside().some((set) => readFileSync(join(host.data, 'unreadable', set, 'ohmytai.db')).equals(before)));
    await total('40分');
    await shot('recovery-restored');
  });

  await check('stopped because the repair could not run, the page does not call the data unreadable, a restore moves nothing and 重试 brings it back', async () => {
    // A journal to deal with, and a file where the originals would be set aside.
    writeFileSync(`${db}-journal`, '');
    rmSync(join(host.data, 'recovery'), { recursive: true, force: true });
    writeFileSync(join(host.data, 'recovery'), '');
    await host.change({ scope: { mode: 'automatic', accept: 3 } });
    await host.phase('recovery_needed');
    await p.locator('[data-phase=recovery_needed] [data-fk="data:rescue"]:enabled').waitFor();
    assert.match(await text('#app'), /数据库需要恢复.*数据库暂时没能修好，请重试。.*重试从备份恢复…/);
    assert.doesNotMatch(await text('#app'), /读不出来|恢复好了/);
    await p.locator('.toast.show').waitFor({ state: 'detached' });
    await both('recovery-failed');
    const before = readFileSync(db), sets = aside().length;
    await choose();
    await press('data:rescue');
    await box.locator('[data-fk="data:go"]').click();
    await told('恢复失败');
    await host.phase('recovery_needed');
    assert.equal(await box.count(), 0, 'nothing to say yes to');
    assert.deepEqual(readFileSync(db), before);
    assert.equal(aside().length, sets);
    rmSync(join(host.data, 'recovery'));
    await p.locator('[data-fk="d-retry"]').click();
    await host.phase('paused');
    assert.equal(existsSync(`${db}-journal`), false);
    await total('40分');
  });
  rmSync(mine, { recursive: true, force: true });
});

// ---------- the language ----------

scene('语言 in 设置', { host: { consentDays: 3 } }, async ({ p, host, check, ...t }) => {
  const choice = (id) => p.locator(`[data-language="${id}"]`), pressed = () => p.locator('[data-language][aria-pressed=true]').getAttribute('data-language');
  const tabs = () => p.locator('[data-dact=tab] > span[title]').allInnerTexts();

  await check('it follows Windows; another is taken at once, the focus stays, and recording goes on', async () => {
    await t.go('settings');
    assert.equal(await pressed(), 'system');
    const before = await host.status();
    assert.deepEqual([before.language, before.languageChoice], ['zh', 'system']);
    await choice('en').click();
    await p.locator('[data-language=en][aria-pressed=true]').waitFor();
    assert.equal(await p.evaluate(() => document.documentElement.lang), 'en');
    assert.equal(await t.focus(), 'language:en');
    assert.match(await p.url(), /[?&]lang=en/);
    assert.equal(await p.locator('#language-h').innerText(), 'Language');
    assert.equal(await choice('system').innerText(), 'Match Windows');
    const after = await host.status();
    assert.deepEqual([after.language, after.languageChoice, after.phase, after.captureRev], ['en', 'en', 'recording', before.captureRev]);
    assert.equal(JSON.parse(readFileSync(join(host.data, 'language.json'), 'utf8')).language, 'en');
  });

  await check('the categories say their names in it, and keep the ones they are stored with', async () => {
    await t.go('apps');
    const said = (await tabs()).join();
    assert.match(said, /Work,Study,Communication,Entertainment,Other/);
    await t.go('settings');
    await choice('zh').click();
    await p.locator('[data-language=zh][aria-pressed=true]').waitFor();
    await t.go('apps');
    assert.match((await tabs()).join(), /工作,学习,沟通,娱乐,其他/);
    assert.equal(await p.evaluate(() => document.documentElement.lang), 'zh-CN');
  });
});

// Made in Chinese, where these may be typed; an English page may not make them
// anew, and has to put them back as they were all the same.
const KEPT = [['Work', 'Work', 'sea'], ['Study', '学习', 'teal'], ['Communication', '沟通', 'moss'], ['Entertainment', '娱乐', 'amber'], ['Other', '其他', 'grey'], ['k00000001', 'All', 'lake']].map(([id, name, colour]) => ({ id, name, colour }));
// (An app in a category of one's own is Other in settings.json and named in categories.json.)
const HELD = ['Work', 'Study', 'Other'].map((category, i) => ({ id: `v${String(i + 1).repeat(32)}`, exe: `app${i}.exe`, name: ['Editor', 'Reader', 'Chat'][i], category, policy: 'Standard', source: 'catalog' }));
scene('a removed category taken back in English', { host: { system: 'en-US', settings: { apps: HELD }, categories: { list: KEPT, apps: { [HELD[2].id]: 'k00000001' } } }, window: { locale: 'en-US' } }, async ({ p, host, check, ...t }) => {
  const file = () => JSON.parse(readFileSync(join(host.data, 'categories.json'), 'utf8')), kept = () => file().list, held = () => host.disk().apps.map((a) => a.category);
  await t.go('apps');
  await t.keepOffers();
  for (const [id, what] of [['Work', 'a name of the user’s own that is also the English one of the first'], ['k00000001', 'a name English keeps for itself'], ['Study', 'one of the five, under its own name']]) {
    await check(what, async () => {
      await p.click(`[data-fk="tab:${id}"]`);
      await p.click('[data-fk=edit-cat]');
      await p.click('[data-fk=remove-cat]');
      await until(() => kept().length === KEPT.length - 1, 'gone');
      await p.click('.toast .link'); // Undo
      await p.locator('.toast.show', { hasText: 'is back' }).waitFor();
      assert.deepEqual(kept(), KEPT);
      assert.deepEqual([held(), file().apps], [HELD.map((a) => a.category), { [HELD[2].id]: 'k00000001' }]);
    });
  }
  // It shows as Study, and is kept as 学习.
  await check('a new one under the kept name of another is said to be there already', async () => {
    await p.click('[data-fk=new-cat]');
    await p.locator('[data-fk=name]').fill('学习');
    await p.click('[data-fk=save-name]');
    await p.locator('#ask-why', { hasText: 'You already have this category.' }).waitFor();
    await p.click('[data-fk=cancel-name]');
  });
});

// ---------- 设置 in one window ----------

scene('设置 in one window, and the dialog of 网站', { host: { consentDays: 3 }, window: { width: 1284, height: 772 } }, async ({ p, host, check, ...t }) => {
  const { go, size, shot, focus } = t, press = (key) => p.click(`[data-fk="${key}"]`);
  /** The stand-in has no browsers: what the background would answer of them. */
  const view = { rev: 7, enabled: true, folder: 'C:\\Users\\you\\AppData\\Local\\OhMyTai\\browser\\extension', browsers: [{ id: 'chrome', connected: true }, { id: 'edge', connected: false }], omit: ['bank.example', 'mail.example.com'] };
  const sites = p.locator('dialog.web-dialog'), up = () => p.locator('dialog[open]').count();
  const speak = async (id) => { await p.click(`[data-language="${id}"]`); await p.waitForFunction((lang) => document.documentElement.lang === lang, id === 'en' ? 'en' : 'zh-CN'); await p.locator(`[data-language="${id}"][aria-pressed=true]`).waitFor(); };
  const measured = () => p.evaluate(() => {
    const root = document.querySelector('#root'), box = (sel) => document.querySelector(sel).getBoundingClientRect();
    // Of the two cards of each row: where the heading stands and where the card begins and ends.
    const rows = [['.own > .group:first-child', '.looks'], ['.data', '.language']].map((row) => row.map((sel) => { const h = box(`${sel} > h2`), p = box(`${sel} > .pane`); return [h.top, h.bottom, p.top, p.bottom]; }));
    return { scroll: root.scrollHeight - root.clientHeight, left: box('.own > .group:first-child'), right: box('.looks'), rows, about: box('.about').bottom, height: innerHeight };
  });
  const wide = async (where) => {
    const m = await measured();
    assert.ok(m.scroll <= 0, `${where}: scrolls by ${m.scroll}`);
    assert.ok(m.left.width === m.right.width && m.left.right < m.right.left && m.left.top === m.right.top, `${where}: two equal columns, ${m.left.width} ${m.right.width}`);
    for (const [one, other] of m.rows) assert.ok(one.every((y, i) => Math.abs(y - other[i]) <= 0.5), `${where}: a row's edges differ, ${one} and ${other}`);
    assert.ok(m.height - m.about >= 0 && m.height - m.about <= 40, `${where}: 关于 is ${m.height - m.about} above the foot`);
    await noOverflow(p);
  };

  await check('in a window of 1284x772 all of it is in sight, in two columns that end together, in either language', async () => {
    await p.evaluate((view) => { window.gate.spoil['websites.get'] = (a) => { delete a.error; a.result = view; }; }, view);
    await go('settings');
    await p.locator('[data-fk="web:open"]').waitFor();
    await p.locator('.data .pane button:enabled').nth(2).waitFor();
    await size(1284, 772);
    const open = async (where) => {
      await press('tint:day-own');
      await wide(`${where}, sliders open`);
      await press('tint:day-0');
    };
    await wide('中文');
    await shot('settings-1284');
    await open('中文');
    await speak('en');
    await wide('English');
    await shot('settings-1284-en');
    await open('English');
  });
  await check('at 720 wide and at the smallest size it is one column, with nothing to scroll sideways', async () => {
    for (const language of ['en', 'zh']) {
      await speak(language);
      for (const [width, height] of [[720, 772], [720, 560]]) {
        await size(width, height);
        const m = await measured();
        assert.ok(m.left.left === m.right.left && m.right.top >= m.left.bottom, `${language} ${width}x${height}: one column`);
        await noOverflow(p);
      }
    }
    await size(1284, 772);
  });
  await check('the switch of 网站 and what opens its dialog are two buttons, one after the other, and only one of them opens it', async () => {
    assert.equal(await p.locator('li.web button :is(input, button), li.web label :is(input, button)').count(), 0, 'nothing within them to press');
    await p.locator('[data-fk=see]').focus();
    await p.keyboard.press('Tab');
    assert.equal(await focus(), 'web:open');
    await p.keyboard.press('Tab');
    assert.equal(await focus(), 'web:switch');
    assert.equal(await p.getByRole('switch', { name: '网站' }).count(), 1);
    await press('web:switch');
    await t.said('没改成');
    assert.equal(await up(), 0, 'the switch opens nothing');
    await p.locator('[data-fk="web:switch"]:checked:enabled').waitFor();
  });
  await check('the dialog opens from the row, by keyboard too, and Escape or × hands the focus back', async () => {
    await p.locator('[data-fk="web:open"]').focus();
    await p.keyboard.press('Enter');
    await sites.waitFor();
    assert.deepEqual([await up(), await p.getByRole('dialog', { name: '网站' }).count()], [1, 1]);
    assert.equal(await focus(), 'web:close');
    assert.match(flat(await sites.innerText()), /只记域名和网站图标，不记网址和内容.*Chrome已连接.*Edge没连上装扩展.*不记的网站.*添加.*bank\.example.*mail\.example\.com/s);
    await p.keyboard.press('Escape');
    await sites.waitFor({ state: 'detached' });
    assert.equal(await focus(), 'web:open');
    await press('web:open');
    await press('web:close');
    await sites.waitFor({ state: 'detached' });
    assert.equal(await focus(), 'web:open');
    await press('web:open');
    await press('web:guide:edge');
    await p.locator('dialog.guide').waitFor();
    assert.deepEqual([await up(), await sites.count()], [1, 0], 'one dialog, one backdrop');
    await p.keyboard.press('Escape');
    await sites.waitFor();
    assert.deepEqual([await up(), await focus()], [1, 'web:guide:edge']);
    await p.keyboard.press('Escape');
    await sites.waitFor({ state: 'detached' });
  });
  await check('the dialog fits in either language, and everything can be read by day, at dusk and by night', async () => {
    for (const language of ['en', 'zh']) {
      await speak(language);
      await press('web:open');
      for (const [width, height] of [[1284, 772], [720, 560]]) {
        await size(width, height);
        await noOverflow(p);
        const box = await sites.boundingBox();
        assert.ok(box.x >= 0 && box.y >= 0 && box.x + box.width <= width && box.y + box.height <= height, `${language}: the dialog is within ${width}x${height}`);
      }
      await size(1284, 772);
      await t.readable(`网站, ${language}`);
      await shot(`sites-${language}`);
      await p.keyboard.press('Escape');
      await t.readable(`设置, ${language}`);
    }
    // Not t.readable, which turns the window dark too: the dusk never is. The card
    // of the night is faded on purpose while idle; it is read as under the pointer.
    await p.emulateMedia({ reducedMotion: 'reduce' });
    await press('look:dusk');
    await until(async () => (await p.evaluate(() => document.documentElement.className)) === 'light', 'the dusk');
    await p.hover('.theme.idle');
    await readable(p, '设置 at dusk');
    await press('web:open');
    await readable(p, '网站 at dusk');
    await p.keyboard.press('Escape');
    await press('look:sky');
  });
});

// ---------- run ----------

await run({
  'T-F6 the page sends only allowed keys (no titles, URLs, paths or pids)': (sent) => {
    const allowed = { 'status.get': [], 'zone.get': [], 'settings.get': [], 'apps.describe': ['rev', 'keys', 'cacheOnly'], 'ui.ready': [], 'day.read': ['date', 'zoneRev'], 'days.read': ['from', 'to', 'zoneRev'], 'capture.setPaused': ['paused', 'baseRev', 'for'],
      'consent.grant': ['statusRev', 'textVersion'], 'settings.update': ['rev', 'patch'], 'names.read': ['count'], 'names.update': ['rev', 'namesRev', 'patch'], 'phase.retry': ['statusRev'], 'notice.dismiss': ['kind', 'lost', 'unconfirmed'], 'data.status': [], 'data.restore': ['token'], 'data.discard': ['token'], 'language.set': ['choice'],
      'websites.get': [], 'websites.update': ['enabled', 'omit', 'keep'], 'websites.icons': ['sites'],
      'corrections.read': [], 'corrections.update': ['rev', 'add', 'undo', 'undoMore'], 'suggestions.read': [] };
    const patches = { change: ['action', 'id', 'exe', 'name', 'category'], scope: ['mode', 'accept'], categories: ['keys', 'category'], category: ['action', 'id', 'name', 'colour', 'apps', 'at'], group: ['action', 'head'] };
    assert.ok(sent.length > 5);
    for (const c of sent) {
      assert.deepEqual(Object.keys(c.ref).sort(), ['epoch', 'generation']);
      assert.ok(c.ref.epoch && Number.isSafeInteger(c.ref.generation) && c.ref.generation > 0);
      assert.ok(allowed[c.method], c.method);
      for (const k of Object.keys(c.params ?? {})) assert.ok(allowed[c.method].includes(k), `${c.method}.${k}`);
      if (c.method !== 'settings.update') continue;
      const [[kind, value], ...more] = Object.entries(c.params.patch);
      assert.equal(more.length, 0, 'one change at a time');
      if (kind === 'autostart') assert.equal(typeof value, 'boolean');
      else for (const k of Object.keys(value)) assert.ok(patches[kind].includes(k), `${kind}.${k}`);
    }
    assert.ok(sent.every((c) => !JSON.stringify(c).includes('\\\\')), 'no Windows paths');
  },
});
