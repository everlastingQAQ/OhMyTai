// Lane B's pages: 应用, 设置 and the first run, the dialogs they open, and what
// is said of a background that needs attention: status pages and banners.
import { createHash } from 'node:crypto';
import { rmSync } from 'node:fs';
import { join } from 'node:path';
import { history } from './i18n-data.mjs';

const row = (name, exe, category = 'Uncategorized', policy = 'Standard') => ({ id: `x${createHash('sha256').update(exe).digest('hex').slice(0, 32)}`, name, exe, category, policy, source: policy === 'Exclude' ? 'user' : 'catalog' });
const ROWS = [row('Editor', 'editor.exe', 'Work'), row('Chat', 'chat.exe', 'Communication'), row('Reader', 'reader.exe', 'Study'), row('Player', 'player.exe', 'Entertainment'), row('Notes', 'notes.exe', 'Other'),
  // Three the suggestion table knows, and more than are found at a glance.
  row('WeMeet', 'wemeetapp.exe'), row('SumatraPDF', 'sumatrapdf.exe'), row('PotPlayer', 'potplayermini64.exe'), row('Editor x64', 'editor64.exe'), row('Diary', 'diary.exe', 'Uncategorized', 'Exclude')];
/** Names only history has, hours before one o'clock two days ago, each before the first record of history() that day: none overlaps, so each keeps its minutes. */
const OLD = [['WeMeet', 8, 40], ['SumatraPDF', 7, 25], ['PotPlayer', 6, 12], ['editor 2', 10, 90]].map(([app, hours, minutes]) => ({ app, category: 'other', ago: 2 * 86400 + hours * 3600, fromHour: true, seconds: minutes * 60 }));
const DATA = ['Editor', 'Chat', 'Reader', 'Player', 'Notes', 'WeMeet', 'SumatraPDF', 'PotPlayer', 'Diary'];
const host = { settings: { apps: ROWS }, history: [...history(20), ...OLD] };
const picking = { settings: { mode: 'selected', apps: ROWS.map((a) => ({ ...a, source: 'user' })) } };

const fk = (p, key) => p.locator(`[data-fk="${key}"]`);
const press = (p, key) => fk(p, key).first().click();
const apps = async (t) => { await t.go('apps'); await t.p.locator('#list li').first().waitFor(); };
const tab = (id) => async (t) => { await apps(t); await press(t.p, `tab:${id}`); await t.p.locator(`[data-fk="tab:${id}"][aria-pressed=true]`).waitFor(); };
const settings = async (t) => { await t.go('settings'); await t.p.locator('.data .pane button:enabled').first().waitFor(); };
/** An entry of the menu behind the three dots of a row. */
const menu = async (t, name, act) => {
  const li = t.p.locator(`#list li:has(.open[data-app="app:${name}"]), #list li:has(.open[data-app="${name}"])`).first();
  await li.locator('.dots').click();
  await t.p.locator(`.menu:popover-open [data-act=${act}]`).click();
};
const dialog = (t) => t.p.locator('dialog[open]').first().waitFor();
/** The picker lists nothing until it is told where to look. */
const running = async (t) => { await t.p.click('dialog.pick [data-source=running]'); await t.p.locator('dialog.pick li.app, dialog.pick p.note:not([role=status])').first().waitFor(); };
const merged = async (t) => {
  await apps(t);
  if (await t.p.locator('#list li:has(.open[data-app$="Editor"]) .who small').count()) return;
  await menu(t, 'Editor', 'merge');
  await t.p.locator('dialog.merge [data-fk="pick:editor 2"]').click();
  await press(t.p, 'merge');
  await t.p.locator('#list li:has(.open[data-app$="Editor"]) .who small').waitFor();
};

/** The background says something of itself that the stand-in cannot be brought to. */
const says = async (t, patch) => {
  const [{ epoch, generation }, status] = [await t.host.api('conn'), await t.host.status()];
  await t.p.evaluate((m) => window.gate.push(m), { kind: 'evt', data: { epoch, generation, n: 'status.changed', p: { ...status, ...patch, statusRev: status.statusRev + 100 } } });
};
/** 应用 in one of its lists, from whichever page; and whether an app is in it. */
const listed = async (t, id, name) => { await tab(id)(t); return (await t.p.locator(`#list li:has([data-app$="${name}"])`).count()) > 0; };
/** Stopped, with the offer to take it back left standing. */
const stopped = async (t) => {
  // What an earlier look did is taken back first: the background stays the same.
  if (await listed(t, 'off', 'Reader')) { await t.p.locator('#list li:has([data-app$="Reader"]) [data-act=restore]').click(); await t.p.locator('#list li:has([data-app$="Reader"])').waitFor({ state: 'detached' }); }
  await t.keepOffers();
  await tab('all')(t);
  await menu(t, 'Reader', 'exclude');
  await t.p.locator('.toast.show button').waitFor();
};
/** A category made to be removed again, so that each look finds the same. */
const removed = async (t) => {
  await apps(t);
  await t.keepOffers();
  await press(t.p, 'new-cat');
  await t.p.fill('[data-fk=name]', 'Errands');
  await press(t.p, 'save-name');
  await t.p.locator('.shelves button', { hasText: 'Errands' }).click();
  await press(t.p, 'edit-cat');
  await press(t.p, 'remove-cat');
  await t.p.locator('.toast.show button').waitFor();
};
/** A merged app that is not recorded, and the question before it is again. */
const resume = async (t) => {
  if (!(await listed(t, 'off', 'Editor'))) {
    await tab('all')(t);
    await merged(t);
    await menu(t, 'Editor', 'exclude');
    await t.p.locator('#list li:has([data-app$="Editor"])').waitFor({ state: 'detached' });
    await tab('off')(t);
  }
  await t.p.locator('#list li:has([data-app$="Editor"]) [data-act=restore]').click();
  await t.p.locator('dialog [data-fk=resume]').waitFor();
};
const backedUp = async (t) => {
  await settings(t);
  const file = `${t.host.data}.otbak`;
  await t.host.api('choose', file);
  await press(t.p, 'data:backup');
  await t.p.locator('.data progress').first().waitFor({ state: 'hidden' });
  await t.p.locator('.data-say:visible').first().waitFor();
  await t.p.locator('[data-fk="data:backup"]:enabled').waitFor();
  rmSync(file, { force: true });
};
/** The settings are asked for anew and do not come. */
const unread = async (t) => {
  await t.p.locator('[data-page=apps]').waitFor();
  await t.go('apps');
  await t.p.evaluate(() => { window.gate.spoil['settings.get'] = (a) => { delete a.result; a.error = { code: 'unavailable', retry: true }; }; });
  const { settingsRev } = await t.host.status();
  await says(t, { settingsRev: settingsRev + 1 });
  await t.p.locator('[data-dact=reload-settings]').waitFor();
};

const banners = (patch) => async (t) => { await settings(t); await says(t, patch); await t.p.locator('.banner').first().waitFor(); };
const phase = (name, code) => async (t) => { await t.p.locator('[data-page=settings]').waitFor(); await says(t, { phase: name, ...(code ? { code } : {}) }); await t.p.locator(`[data-phase="${name}"]`).first().waitFor(); };

/** The stand-in cannot put an extension into a browser: what it would answer. */
const web = (more = {}) => async (t) => {
  const view = { rev: 7, enabled: true, folder: 'C:\\Users\\you\\AppData\\Local\\OhMyTai\\extension', browsers: [{ id: 'chrome', connected: false }, { id: 'edge', connected: false }], omit: ['example.com'], ...more };
  await t.p.evaluate((view) => { window.gate.spoil['websites.get'] = (a) => { delete a.error; a.result = view; }; }, view);
  await settings(t);
  await t.p.locator('li.web:not([hidden])').waitFor();
};
/** 网站's dialog, opened from its row. */
const webOpen = (more) => async (t) => {
  await web(more)(t);
  await press(t.p, 'web:open');
  await dialog(t);
};
const guide = (browser, step) => async (t) => {
  await web()(t);
  // An earlier build, compared with, has the button on the row itself.
  if (await fk(t.p, 'web:open').count()) { await press(t.p, 'web:open'); await dialog(t); }
  await press(t.p, `web:guide:${browser}`);
  await t.p.locator('dialog.guide').waitFor();
  for (let i = 0; i < step; i++) await t.p.click('[data-guide=next]');
};

const TROUBLE = { file: 'reset', failed: true, browsers: [{ id: 'chrome', connected: true }, { id: 'edge', connected: false, taken: true }] };

/** There and back while 设置 is up: what is built only once words itself again. */
const switched = async (t) => {
  await web()(t);
  await press(t.p, 'tint:day-own');
  const now = await t.p.evaluate(() => (document.documentElement.lang === 'en' ? 'en' : 'zh'));
  for (const id of [now === 'en' ? 'zh' : 'en', now]) {
    await t.p.click(`[data-language="${id}"]`);
    await t.p.waitForFunction((lang) => document.documentElement.lang === lang, id === 'en' ? 'en' : 'zh-CN');
    await t.p.locator(`[data-language="${id}"][aria-pressed=true]`).waitFor();
  }
};

const firstRun = async (t) => { await t.p.locator('main.consent:not([data-wait])').waitFor(); };

export default [
  { name: 'b apps', reach: apps },
  { name: 'b apps not recorded', reach: tab('off') },
  { name: 'b apps uncategorized', reach: tab('Uncategorized') },
  { name: 'b search finds nothing', reach: async (t) => { await apps(t); await t.p.fill('[data-fk=search]', 'zzzz'); await t.p.locator('#list h2[role=status]').waitFor(); } },
  { name: 'b suggestions', reach: async (t) => { await apps(t); await press(t.p, 'offer'); await dialog(t); } },
  { name: 'b sort many', reach: async (t) => { await tab('Uncategorized')(t); await press(t.p, 'sort'); await dialog(t); await t.p.locator('dialog.sort li input').first().check(); } },
  { name: 'b fill a category', reach: async (t) => { await tab('Work')(t); await press(t.p, 'fill'); await dialog(t); await t.p.locator('dialog li input').first().check(); } },
  { name: 'b new category refused', reach: async (t) => { await apps(t); await press(t.p, 'new-cat'); await dialog(t); await t.p.fill('[data-fk=name]', 'not recorded'); await press(t.p, 'save-name'); } },
  { name: 'b edit category', reach: async (t) => { await tab('Work')(t); await press(t.p, 'edit-cat'); await dialog(t); } },
  { name: 'b rename refused', reach: async (t) => { await apps(t); await menu(t, 'Editor', 'rename'); await dialog(t); await t.p.fill('[data-fk=name]', 'x'.repeat(100)); await press(t.p, 'save-name'); } },
  { name: 'b merge', reach: async (t) => { await apps(t); await menu(t, 'Chat', 'merge'); await dialog(t); await t.p.locator('dialog.merge li input').first().check(); } },
  { name: 'b split', reach: async (t) => { await merged(t); await menu(t, 'Editor', 'split'); await dialog(t); } },
  { name: 'b moved to a category', reach: async (t) => { await apps(t); const s = t.p.locator('#list select[data-name="Chat"]'); await s.selectOption((await s.inputValue()) === 'Study' ? 'Work' : 'Study'); await t.p.locator('.toast.show').waitFor(); } },
  { name: 'b pick an app', host: picking, reach: async (t) => { await apps(t); await press(t.p, 'add'); await running(t); } },
  { name: 'b pick an app to leave out', reach: async (t) => { await tab('off')(t); await press(t.p, 'except'); await running(t); } },
  { name: 'b record everything', host: picking, reach: async (t) => { await settings(t); await press(t.p, 'mode:automatic'); await dialog(t); } },

  { name: 'b settings', reach: settings },
  { name: 'b own colour', reach: async (t) => { await settings(t); await press(t.p, 'tint:day-own'); await press(t.p, 'tint:night-own'); } },
  { name: 'b export', reach: async (t) => { await settings(t); await press(t.p, 'data:export'); await dialog(t); await press(t.p, 'data:custom'); await t.p.locator('.cal').waitFor(); } },
  { name: 'b backup refused', reach: async (t) => { await settings(t); await t.host.api('choose', join(t.host.data, 'inside.otbak')); await press(t.p, 'data:backup'); await t.p.locator('.data-say.bad').first().waitFor(); } },
  { name: 'b restore', reach: async (t) => {
    await settings(t);
    // Beside the profile, not in it; it goes again once the question is up.
    const file = `${t.host.data}.otbak`;
    await t.host.api('choose', file);
    await press(t.p, 'data:backup');
    await t.p.locator('.data-say:visible').first().waitFor();
    await t.p.locator('[data-fk="data:restore"]:enabled').waitFor();
    await t.host.api('choose', file);
    await press(t.p, 'data:restore');
    await t.p.locator('dialog.restore').waitFor();
    rmSync(file, { force: true });
  } },

  { name: 'b stopped recording', reach: stopped },
  { name: 'b category removed', reach: removed },
  { name: 'b record again', reach: resume },
  { name: 'b backed up', reach: backedUp },
  { name: 'b settings unread', reach: unread },

  { name: 'b websites', reach: web() },
  { name: 'b websites in trouble', reach: web(TROUBLE) },
  { name: 'b websites dialog', reach: webOpen(), chinese: false },
  { name: 'b websites dialog in trouble', reach: webOpen(TROUBLE), chinese: false },
  { name: 'b language switched', reach: switched, chinese: false },
  { name: 'b guide address', reach: guide('chrome', 0) },
  { name: 'b guide developer mode', reach: guide('edge', 1) },
  { name: 'b guide load', reach: guide('chrome', 2) },
  // The sketch shows as much of a long folder as its field holds; the path is copied, or shown to select.
  { name: 'b guide folder', reach: guide('chrome', 3), long: 'span.sk-hit' },

  { name: 'b banners after a bad run', reach: banners({ autostartState: 'mismatch', tray: 'unavailable', lastExit: 'source_failed', lastLost: 40, lastUnconfirmed: 5, write: { state: 'failed', lost: 12, unconfirmed: 3, near: true, delayed: true, class: 'full' } }) },
  { name: 'b banners of files', reach: banners({ settings: 'reset', names: 'reset', corrections: 'reset', read: 'stalled', zone: 'fallback', settled: 'first' }) },
  { name: 'b banners of newer files', reach: banners({ names: 'newer', corrections: 'newer', settings: 'unsaved', ipc: 'failed', tray: 'retrying', phase: 'source_retry', autostartState: 'unknown', settled: 'update' }) },
  { name: 'b banner no background', reach: async (t) => { await settings(t); const ref = await t.host.api('conn'); await t.p.evaluate((ref) => window.gate.push({ kind: 'conn', data: { ...ref, state: 'disconnected', sinceMs: Date.now(), canStart: true, stopping: false } }), ref); await t.p.locator('.banner').first().waitFor(); } },
  { name: 'b status standby', reach: phase('standby') },
  { name: 'b status recovery', reach: phase('recovery_needed', 'recovery_needed') },
  { name: 'b status storage', reach: phase('storage_error', 'datadir') },
  { name: 'b status app list', reach: phase('config_error', 'settings_io') },
  { name: 'b status tracking', reach: phase('source_error') },

  { name: 'b first run', host: {}, reach: firstRun },
  { name: 'b first run picked apps', host: {}, reach: async (t) => { await firstRun(t); await t.p.locator('label:has([data-mode=selected])').click(); await t.p.locator('[data-fk=add]').waitFor(); } },
  { name: 'b first run picker', host: {}, reach: async (t) => { await firstRun(t); await t.p.locator('label:has([data-mode=selected])').click(); await press(t.p, 'add'); await running(t); } },
// Names of apps are cut short where there is no room, and told in full on the row.
].map((s) => ({ host, data: DATA, long: '.name', ...s }));
