// Lane A's pages: 概览 and the pages of single apps, what hangs open over them,
// and the tray panel.
import { createHash } from 'node:crypto';
import { APPS, history } from './i18n-data.mjs';

const host = { consentDays: 16, history: history() };
const day = async ({ p }) => { await p.locator('.rank button.row').first().waitFor(); await p.locator('section.line li').first().waitFor(); };
const turnTo = (length) => async (t) => { await t.p.click(`[data-by="${length}"]`); await t.p.locator(`[data-by="${length}"][aria-pressed=true]`).waitFor(); await t.p.locator('[aria-busy=true]').waitFor({ state: 'detached' }); };
const by = (length) => async (t) => { await day(t); await turnTo(length)(t); };
const app = async (t) => { await day(t); await t.p.locator('.rank button.row[data-app="app:Editor"]').click(); await t.p.locator('.self').waitFor(); await t.p.locator('[aria-busy=true]').waitFor({ state: 'detached' }); };

const quiet = (t) => t.p.locator('[aria-busy=true]').waitFor({ state: 'detached' });
const rowMenu = async (t) => { await day(t); await t.p.locator('section.line li .dots').first().click(); await t.p.locator('section.line .menu:popover-open').waitFor(); };
const edit = (act) => async (t) => { await rowMenu(t); await t.p.click(`section.line .menu:popover-open [data-edit="${act}"]`); };
/** The background stays as it is from one look to the next, so what is already done is not done again. */
const pause = async (t, at) => {
  const button = t.p.locator(`${at} [data-fk="pause"]`);
  await button.waitFor();
  if (await button.getAttribute('popovertarget')) {
    await button.click();
    await t.p.click('[data-for="1h"]');
  }
  await t.p.locator(at === '.rec' ? '.rec[data-state=paused]' : `${at} [data-act="resume"]`).first().waitFor();
};
/**
 * Records kept from before the apps in the settings: each app has an old one of
 * the same name, which the background tells apart with a word after it. What it
 * puts there has to pass the page's name check, or nothing of the day is shown.
 */
const ROWS = APPS.map((name) => {
  const exe = `${name.toLowerCase()}.exe`;
  return { id: `x${createHash('sha256').update(exe).digest('hex').slice(0, 32)}`, name, exe, category: 'Work', policy: 'Standard', source: 'catalog' };
});
const colliding = { settings: { apps: ROWS }, history: [...history(70), { app: `OMT-${ROWS[0].id}`, category: 'work', ago: 6 * 3600, fromHour: true, seconds: 600 }] };
/** The old Editor as it is called in the language the page is in now, and no other. */
const oldName = async ({ p }) => ((await p.getAttribute('html', 'lang')) === 'en' ? 'Editor - old' : 'Editor 历史');
const oldRow = async (t) => { await t.p.locator('.rank button.row', { hasText: await oldName(t) }).first().waitFor(); };
const oldBy = (length) => async (t) => { await by(length)(t); await oldRow(t); };
const periods = async (t) => { for (const length of ['day', 'week', 'month', 'year']) { await turnTo(length)(t); await oldRow(t); } };
const oldApp = async (t) => {
  await t.p.locator('.rank button.row', { hasText: await oldName(t) }).first().click();
  await t.p.locator('.self strong', { hasText: await oldName(t) }).waitFor();
  await quiet(t);
};
/** Every period and an app seen, the other language taken, all seen again, and back. */
const switchedOld = async (t) => {
  await day(t);
  const first = await t.p.getAttribute('html', 'lang'), other = first === 'en' ? 'zh-CN' : 'en';
  await periods(t);
  for (const lang of [other, first]) {
    await t.go('settings');
    await t.p.click(`[data-language="${lang === 'en' ? 'en' : 'zh'}"]`);
    await t.p.waitForFunction((l) => document.documentElement.lang === l, lang);
    await t.go('time');
    await periods(t);
    await oldApp(t);
    await t.p.click('[data-act="back"]');
    await oldRow(t);
  }
};
const panel = async (t) => { await t.p.locator('.fly .apps li').first().waitFor(); await t.p.locator('.fly .foot button').first().waitFor(); };
const tray = { page: 'flyout.html', widths: [300] };

export default [
  { name: 'a day', reach: day },
  { name: 'a category picked', reach: async (t) => { await day(t); await t.p.click('[data-cat="Work"]'); await t.p.locator('[data-cat="Work"][aria-pressed=true]').waitFor(); } },
  { name: 'a week', reach: by('week') },
  { name: 'a month', reach: by('month') },
  { name: 'a year', reach: by('year') },
  { name: 'the page of an app', reach: app },
  { name: 'the page of an app by the day', reach: async (t) => { await app(t); await t.p.click('[data-by="day"]'); await t.p.locator('[aria-busy=true]').waitFor({ state: 'detached' }); } },
  { name: 'an hour picked', reach: async (t) => { await day(t); await t.p.click('.bar[data-hour="9"]'); await t.p.locator('[data-fk="hour"]').waitFor(); } },
  { name: 'a day zoomed into', reach: async (t) => { await day(t); await t.p.locator('[data-fk="chart"]').focus(); await t.p.keyboard.press('+'); await t.p.locator('.hours.zoomed').waitFor(); } },
  { name: 'the dates of a range', reach: async (t) => { await day(t); await t.p.click('[data-by="range"]'); await t.p.locator('dialog.range-pick[open]').waitFor(); } },
  { name: 'a range', reach: async (t) => { await day(t); await t.p.click('[data-by="range"]'); await t.p.click('[data-fk="take-range"]'); await t.p.locator('[data-fk="pick"]').waitFor(); await quiet(t); } },
  { name: 'the categories of an app', reach: async (t) => { await app(t); await t.p.click('.self select.cat'); } },
  { name: 'the menu of an app', reach: async (t) => { await app(t); await t.p.click('.self .dots'); await t.p.locator('.self .menu:popover-open, .menu:popover-open').first().waitFor(); } },
  { name: 'the menu of a row', reach: rowMenu },
  { name: 'a part of a row', reach: async (t) => { await edit('part')(t); await t.p.locator('.part-edit').waitFor(); } },
  { name: 'the app to change to', reach: async (t) => { await edit('to')(t); await t.p.locator('dialog.take[open]').waitFor(); } },
  { name: 'the changes of a day', reach: async (t) => {
    await day(t);
    // Pressed without the pointer: over the rows that move up it would call up one tooltip or another.
    const press = (act) => t.p.locator(`section.line [data-edit="${act}"]`).first().evaluate((b) => b.click());
    if (!await t.p.locator('[data-edit="log"]').count()) await press('remove');
    await t.p.locator('[data-edit="log"]').waitFor();
    await press('log');
    await t.p.locator('dialog.changed[open]').waitFor();
  } },
  { name: 'the choices of a pause', reach: async (t) => { await day(t); await t.p.click('[data-fk="pause"]'); await t.p.locator('#pause-for:popover-open').waitFor(); } },
  { name: 'paused', reach: async (t) => { await day(t); await pause(t, '.rec'); } },
  { name: 'a day with nothing', host: { consentDays: 16 }, data: [], reach: async (t) => { await t.p.locator('#total:not([aria-busy])').waitFor(); await quiet(t); } },
  // The background's samples have no websites; the sample page has.
  { name: 'the sites of a browser', page: 'index.html?demo&v=2&now=2026-12-25T14:00', long: '.rank.split button.row', reach: async (t) => { await t.p.locator('.rank button.row[data-sites]').first().click(); await t.p.locator('.rank .sites li').first().waitFor(); } },
  { name: 'the tray panel', ...tray, reach: panel },
  { name: 'the tray panel, choices of a pause', ...tray, reach: async (t) => { await panel(t); await t.p.click('[data-fk="pause"]'); await t.p.locator('#pause-for:popover-open').waitFor(); } },
  { name: 'the tray panel, paused', ...tray, reach: async (t) => { await panel(t); await pause(t, '.foot'); await t.p.locator('.fly[data-state=paused]').waitFor(); } },
  { name: 'old names, a day', host: colliding, reach: async (t) => { await day(t); await oldRow(t); } },
  { name: 'old names, a week', host: colliding, reach: oldBy('week') },
  { name: 'old names, a month', host: colliding, reach: oldBy('month') },
  { name: 'old names, a year', host: colliding, reach: oldBy('year') },
  // A name too long for the head of its page is cut there, in either language.
  { name: 'old names, the page of an app', host: colliding, long: '.self > strong', reach: async (t) => { await day(t); await oldApp(t); } },
  // The build compared with in Chinese has no 语言 to take.
  { name: 'old names, after a switch', host: colliding, chinese: false, reach: switchedOld },
  { name: 'old names, the tray panel', ...tray, host: colliding, reach: async (t) => { await panel(t); await t.p.locator('.fly .apps li', { hasText: await oldName(t) }).first().waitFor(); } },
  { name: 'the tray panel with nothing', ...tray, host: { consentDays: 16 }, data: [], reach: async (t) => { await t.p.locator('.fly .word:not([hidden])').waitFor(); await t.p.locator('.fly .foot button').nth(1).waitFor(); } },
].map((s) => ({ host, data: APPS, ...s }));
