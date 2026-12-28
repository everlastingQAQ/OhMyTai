// A setting on screen is what holds, or what was just asked for and cannot be
// touched before it is known to hold. Nothing is shown before the first
// answer, of an answer that does not add up, or of a lost connection; and no
// change is sent twice. The real background of desktop/cmd/devbridge answers;
// the page's gate (lab.mjs) holds its answers back or spoils them.
//   npm run build && node scripts/preferences-e2e.mjs --bridge <devbridge binary> --out <dir> [--dist <dir>] [--only <text>]
import assert from 'node:assert/strict';
import { suite, until } from './lab.mjs';

const { scene, run } = suite('preferences-e2e');

/** Answers to settings.get that must be refused as a whole. */
const SPOILED = {
  'an envelope older than its settings': (a) => { a.result.rev--; },
  'an older revision': (a) => { a.result.settings.rev = --a.result.rev; },
  'a missing setting': (a) => { delete a.result.settings.autostart; },
  'an unknown scope': (a) => { a.result.settings.mode = 'unknown'; },
  'a name that cannot be': (a) => { a.result.settings.apps[0].name = 'bad/value'; },
  'an agreement to another text': (a) => { a.result.settings.consent.textVersion = 1; },
  'another pause than the status': (a) => { a.result.settings.paused = !a.result.settings.paused; },
  'another number of apps than the status': (a) => { a.result.settings.apps.pop(); },
};
/** The change went through, its answer did not. */
const LOST = (a) => { a.result = null; a.error = { code: 'timeout' }; };
const UNSURE = '不确定有没有改成，核对一下现在的设置';

/** One of the two pages: what to change there, how it then reads on screen and on disk, and where the page answers. */
const PAGES = {
  settings: {
    control: (t) => t.act('autostart'),
    change: (t) => t.act('autostart').click(),
    shown: (t) => t.act('autostart').isChecked(),
    disk: (host) => host.disk().autostart,
    values: [false, true],
    look: async () => {},
    done: ['登录 Windows 后会自动启动', '不会自动启动了'],
    unsure: '.notice[role=alert]',
  },
  apps: {
    control: (t) => t.row('editor.exe').locator('select'),
    change: async (t) => { const s = t.row('editor.exe').locator('select'); await s.selectOption((await s.inputValue()) === 'Work' ? 'Study' : 'Work'); },
    shown: (t) => t.row('editor.exe').locator('select').inputValue(),
    disk: (host) => host.disk().apps[0].category,
    values: ['Work', 'Study'],
    /** The closed menu says it, in its colour. */
    look: async (t) => assert.deepEqual(await t.row('editor.exe').locator('select').evaluate((e) => [e.querySelector('button').innerText.trim(), ...[e, e.querySelector('button .key')].map((x) => getComputedStyle(x).getPropertyValue('--hue') === getComputedStyle(e).getPropertyValue('--c-amber'))]), ['学习', true, true]),
    done: ['Editor放进学习了', 'Editor放进工作了'],
    unsure: '.toast.show',
  },
};
/** Changes the next answer of the background to `method`. */
const spoiler = (p) => (method, fn) => p.evaluate(`window.gate.spoil[${JSON.stringify(method)}] = ${fn}`);
const inert = (control) => control.evaluate((e) => e.closest('[inert]') !== null);

for (const [id, page] of Object.entries(PAGES)) {
  scene(`${id === 'apps' ? '应用' : '设置'}: only what is known to hold can be changed`, { host: { consentDays: 3 }, window: { hold: ['settings.get'] } }, async ({ p, host, check, held, hold, free, shot, act, ...t }) => {
    const tools = { act, ...t }, [first, second] = page.values, spoil = spoiler(p), control = page.control(tools);
    const nothing = async (why) => assert.equal(await p.locator('#app :is([data-exe], input, select, [data-dact=mode])').count(), 0, why);
    const reads = async (value) => { await t.shown(id); await until(async () => (await control.count()) && !(await inert(control)), 'it can be changed'); assert.deepEqual([await page.shown(tools), page.disk(host)], [value, value]); };
    const refused = async () => {
      await act('reload-settings').waitFor();
      await nothing('nothing of a refused answer');
      assert.equal(await t.text('#app h1 strong'), '没读到现在的设置');
    };
    const back = async (value) => { await act('reload-settings').click(); await reads(value); };

    await check('nothing before the first answer', async () => {
      await held('settings.get');
      await p.click(`[data-page=${id}]`);
      await p.locator(`main.${id}[data-wait=read]`).waitFor();
      await nothing();
      await shot(`${id}-reading`);
      await free();
      await reads(first);
      assert.equal(t.calls('settings.get'), 1, 'the one read is for every page');
    });

    await check('a change on its way: what was asked for, out of reach, and no word that it is done', async () => {
      await hold('settings.update', 'settings.get');
      await page.change(tools);
      for (const step of ['settings.update', 'settings.get']) {
        await held(step);
        assert.equal(page.disk(host), second, 'the background has it already');
        assert.deepEqual([await page.shown(tools), await inert(control)], [second, true], step);
        await page.look(tools);
        assert.equal(await p.locator('.toast.show').count(), 0);
        if (step === 'settings.update') await shot(`${id}-saving`);
        await free();
      }
      await t.said(page.done[0]);
      await reads(second);
      assert.equal(t.calls('settings.update'), 1);
    });

    await check('a read-back older than the change is refused, and nothing says it is done', async () => {
      await spoil('settings.get', SPOILED['an older revision']);
      await page.change(tools);
      await refused();
      assert.equal(page.disk(host), first);
      assert.equal(await p.locator('.toast.show', { hasText: page.done[1] }).count(), 0);
      await shot(`${id}-refused`);
      await back(first);
    });

    await check('a change made elsewhere is read, and an answer that does not add up is refused as a whole', async () => {
      const rename = (name) => host.change({ change: { action: 'edit', id: '', exe: 'chat.exe', name, category: 'Communication' } });
      const reading = t.calls('settings.get');
      await rename('Talk');
      await until(() => t.calls('settings.get') > reading, 'read again');
      await reads(first);
      if (id === 'apps') await t.row('chat.exe').locator('.name', { hasText: 'Talk' }).waitFor();
      for (const [i, [what, fn]] of Object.entries(SPOILED).entries()) {
        await spoil('settings.get', fn);
        await rename(`Talk ${i}`);
        await refused().catch((e) => { throw new Error(`${what}: ${e.message}`); });
        await back(first);
      }
    });

    await check('changed elsewhere again while it is being read: read once more, and no word about it', async () => {
      const rename = (name) => host.change({ change: { action: 'edit', id: '', exe: 'chat.exe', name, category: 'Communication' } }), n = t.calls('settings.get');
      await hold('settings.get');
      await rename('One');
      await held('settings.get');
      await rename('Two');
      // Until the page has heard of it.
      await p.waitForTimeout(300);
      await free();
      await until(() => t.calls('settings.get') === n + 2, 'read once more');
      await reads(first);
      if (id === 'apps') await t.row('chat.exe').locator('.name', { hasText: 'Two' }).waitFor();
      assert.equal(await act('reload-settings').count(), 0);
    });

    await check('a change whose answer got lost is not sent again; what holds is read and shown', async () => {
      const n = t.calls('settings.update');
      await spoil('settings.update', LOST);
      await page.change(tools);
      await p.locator(page.unsure, { hasText: UNSURE }).waitFor();
      await reads(second);
      assert.equal(t.calls('settings.update'), n + 1);
      await shot(`${id}-unsure`);
    });

    await check('a late answer of a lost connection changes nothing', async () => {
      const n = t.calls('settings.update');
      await hold('settings.get');
      await page.change(tools);
      await held('settings.get');
      assert.equal(page.disk(host), first);
      await t.drop();
      await t.banner('conn').waitFor({ timeout: 1000 });
      await nothing('while disconnected');
      await t.banner('conn').waitFor({ state: 'detached' });
      await reads(first);
      await free();
      await p.waitForTimeout(150);
      await reads(first);
      assert.equal(t.calls('settings.update'), n + 1);
    });

    await check('none of this paused, resumed or agreed to anything', async () => {
      assert.equal(t.calls('capture.setPaused') + t.calls('consent.grant'), 0);
      assert.equal((await host.status()).phase, 'recording');
    });
  });
}

scene('the page of an app: its rules only when they are known', { host: { consentDays: 3 }, window: { hold: ['settings.get'] } }, async ({ p, host, check, held, free, more, ...t }) => {
  const cat = p.locator('.self [data-act=set-cat]'), rules = p.locator('.self :is(select, .dots, [data-act=restore])'), spoil = spoiler(p);

  await check('the day needs no settings, its rules do', async () => {
    await held('settings.get');
    await host.feed('Editor', 1500);
    await t.total('25分');
    await p.click('.rank .row');
    await p.locator('main.app').waitFor();
    assert.deepEqual([await rules.count(), await t.text('.self .cat')], [0, '工作'], 'what it was then, not what it is now');
    await free();
    await cat.waitFor();
    assert.equal(await cat.inputValue(), 'Work');
  });

  await check('an accepted change that cannot be read back says so; the rules come back by themselves', async () => {
    await spoil('settings.get', SPOILED['a missing setting']);
    await cat.selectOption('Study');
    await t.said('改好了，但没读到现在的设置');
    assert.equal(await rules.count(), 0, 'nothing that is not known');
    await until(async () => (await cat.count()) && (await cat.inputValue()) === 'Study', 'read again');
    assert.equal(t.calls('settings.update'), 1);
  });

  await check('a lost answer: said, not repeated, and the page shows what holds', async () => {
    await spoil('settings.update', LOST);
    await more('不再记录');
    await t.said(UNSURE);
    assert.equal(host.disk().apps[0].policy, 'Exclude');
    await p.locator('.self [data-act=restore]').waitFor();
    assert.equal(await p.locator('.toast .link').count(), 0, 'nothing to take back by that');
    assert.equal(t.calls('settings.update'), 2);
  });
});

const own = { id: 'k0123abcd', name: '写代码', colour: 'indigo' }, two = [['Editor', 'Other'], ['Chat', 'Communication']].map(([name, category]) => ({ id: '', exe: `${name}.exe`, name, category, policy: 'Standard', source: 'user' }));
scene('a day is not shown before its categories are known', { host: { settings: { apps: two }, categories: { list: [own, { id: 'Communication', name: '沟通', colour: 'violet' }, { id: 'Other', name: '其他', colour: 'grey' }] } }, window: { hold: ['settings.get'] } }, async ({ p, host, check, held, free, ...t }) => {
  await check('those of the user at once, never the first five before', async () => {
    await host.change({ categories: { keys: ['Editor.exe'], category: own.id } });
    await host.feed('Editor', 600, 700);
    await host.feed('Chat', 600);
    await p.addInitScript(() => {
      const said = window.said = [];
      new MutationObserver(() => {
        const now = document.querySelector('.tabs')?.textContent;
        if (now && now !== said.at(-1)) said.push(now);
      }).observe(document, { subtree: true, childList: true });
    });
    const days = t.calls('day.read');
    await p.reload();
    await held('settings.get');
    await until(() => t.calls('day.read') > days, 'the day itself is read');
    await p.waitForTimeout(100);
    await free();
    await t.total('20分');
    assert.deepEqual((await p.evaluate(() => window.said)).map((x) => x.replace(/<?\d+%/g, '')), ['全部写代码沟通']);
  });
});

scene('the first run: agreeing is never repeated by itself', {}, async ({ p, host, check, held, hold, free, act, ...t }) => {
  const main = p.locator('main.consent'), scope = (mode) => p.locator(`main.consent:not([inert]) input[value=${mode}]:checked`).waitFor();

  await check('another scope is out of reach until it is confirmed, and asks again', async () => {
    await t.shown('consent');
    await act('agree').click();
    await hold('settings.update', 'settings.get');
    await p.click('input[value=selected]');
    for (const step of ['settings.update', 'settings.get']) { await held(step); assert.ok(await inert(main), step); await free(); }
    await scope('selected');
    assert.ok(!(await act('agree').isChecked()) && await act('agree').isDisabled(), 'no app is chosen yet');
    await act('agree').waitFor();
    await p.click('input[value=automatic]');
    await scope('automatic');
    assert.ok(!(await act('agree').isChecked()) && await act('grant').isDisabled());
  });

  await check('settings that changed elsewhere meanwhile: not agreed to, and the choice is made again on what holds', async () => {
    await act('agree').click();
    await hold('status.get');
    await act('grant').click();
    await held('status.get');
    await host.change({ scope: { mode: 'selected' } });
    await free();
    await p.locator('.notice[role=alert]', { hasText: '设置刚刚变了，核对一下现在的范围再试' }).waitFor();
    assert.equal((await host.status()).consent, false);
    await scope('selected');
    assert.ok(!(await act('agree').isChecked()) && await act('grant').isDisabled());
    await p.click('input[value=automatic]');
    await scope('automatic');
  });

  await check('while it is on its way nothing else is shown; then the day, whenever the answer comes', async () => {
    const n = t.calls('consent.grant');
    await act('agree').click();
    await hold('status.get', 'consent.grant');
    await act('grant').click();
    await held('status.get');
    await p.locator('main.consent[data-wait=grant]').waitFor();
    assert.equal(await p.locator('#app :is(input, select, button)').count(), 0);
    await free();
    await held('consent.grant');
    // The status tells it, too.
    await t.shown('time');
    await free();
    await t.rec('recording');
    await p.waitForTimeout(150);
    assert.equal(await p.locator('main.time').count(), 1);
    assert.equal(t.calls('consent.grant'), n + 1);
  });
});

await run();
