// What moves when something else is chosen and what never does, and the keys of
// the page: on the short history of host.mjs, looked at on Friday,
// 25 December 2026 at 16:00.
import { HISTORY, move, past, still } from './host.mjs';
import { assert, check, focusKey, view } from './lab.mjs';

const moving = (options = {}) => past(options.hash ?? '#/week', { days: HISTORY, ...options.data }, { reducedMotion: 'no-preference', ...options.look });
/** Every movement of the page in the air: of what, how long, and from where. */
const moves = (p) => p.evaluate(() => document.getAnimations().filter((a) => a.effect?.target?.closest('.bars, .below, .usual, .hills')).map((a) => {
  const t = a.effect.target, first = a.effect.getKeyframes()[0];
  return { what: t.matches('.fill') ? 'bar' : t.matches('svg') ? 'curve' : t.matches('.bars, .below') ? 'slide' : t.tagName, lasts: a.effect.getTiming().duration, from: first.transform ?? first.height };
}));
/** Clicks and looks again in the same turn, before anything has moved on. */
const clicked = (p, key) => p.evaluate((key) => {
  document.querySelector(`[data-fk="${key}"]`).click();
  return document.getAnimations().filter((a) => a.effect?.target?.closest('.bars, .below, .usual, .hills')).length;
}, key);
/** Clicks and tells what moves, once the new is read and drawn. */
const moved = (p, key) => p.evaluate(async (key) => {
  document.querySelector(`[data-fk="${key}"]`).click();
  const moving = () => document.getAnimations().filter((a) => a.effect?.target?.closest('.bars, .below, .usual, .hills'));
  for (let i = 0; i < 120 && !moving().length; i++) await new Promise(requestAnimationFrame);
  return moving().map((a) => {
    const t = a.effect.target, first = a.effect.getKeyframes()[0];
    return { what: t.matches('.fill') ? 'bar' : t.matches('svg') ? 'curve' : t.matches('.bars, .below') ? 'slide' : t.tagName, lasts: a.effect.getTiming().duration, from: first.transform ?? first.height };
  });
}, key);
const rested = (p) => p.waitForFunction(() => !document.getAnimations().some((a) => a.effect?.target?.closest('#app')) && !document.querySelector('[data-counting]'));
/** Heights, numbers and names: what a page says once it stands. */
const stood = async (p) => { await rested(p); const v = await view(p); return [v.name, v.head, v.heights, v.rows, v.strips]; };

check('switching, turning and opening a day move to the new in a fifth of a second', async () => {
  const p = await moving();
  await rested(p);
  let all = await moved(p, 'by:month');
  assert.ok(all.some((m) => m.what === 'bar') && all.some((m) => m.what === 'curve'), JSON.stringify(all));
  assert.ok(all.every((m) => m.lasts >= 150 && m.lasts <= 250), JSON.stringify(all));
  await rested(p);
  // A step back comes from the left, and bars go on from where they stood.
  await p.click('[data-fk="by:week"]');
  await rested(p);
  const before = (await view(p)).heights;
  all = await moved(p, 'prev');
  const slides = all.filter((m) => m.what === 'slide');
  assert.ok(slides.length === 2 && slides.every((m) => m.from === 'translateX(-24px)'), JSON.stringify(all));
  assert.ok(all.some((m) => m.what === 'bar' && Math.abs(parseFloat(m.from) - before[0]) < 1), `${JSON.stringify(all)} from ${before}`);
  await rested(p);
  assert.ok((await moved(p, 'next')).filter((m) => m.what === 'slide').every((m) => m.from === 'translateX(24px)'));
  await rested(p);
  // Opening a day from its bar: its hours rise from the ground.
  all = await moved(p, 'bar:2026-12-21');
  assert.ok(all.length && all.filter((m) => m.what === 'bar').every((m) => m.from === '0px') && !all.some((m) => m.what === 'slide'), JSON.stringify(all));
  // Drawn again in the middle of it, it goes on: still moving, and done in its time.
  await rested(p);
  assert.ok((await moved(p, 'by:week')).length);
  await p.evaluate(() => window.refresh());
  assert.ok((await moves(p)).length, 'still under way');
  await p.waitForTimeout(350);
  assert.deepEqual(await moves(p), []);
});

check('the total counts from the one that stood there to the new one', async () => {
  const p = await moving();
  await rested(p);
  const seen = await p.evaluate(async () => {
    const out = [], total = () => document.querySelector('h1 strong'), minutes = (s) => Number(/(\d+)小时/.exec(s)?.[1] ?? 0) * 60 + Number(/(\d+)分/.exec(s)?.[1] ?? 0);
    const begun = performance.now();
    document.querySelector('[data-fk=prev]').click();
    for (;;) {
      out.push([performance.now() - begun, minutes(total().textContent.replace(/\s/g, '')), total().hasAttribute('data-counting')]);
      if (!total().hasAttribute('data-counting')) return out;
      await new Promise(requestAnimationFrame);
    }
  });
  // This week has 8 hours, the one before 6: only between the two, and always downwards.
  const values = seen.map((x) => x[1]);
  assert.ok(values[0] <= 480 && values[0] > 420 && values.at(-1) === 360, JSON.stringify(seen));
  assert.ok(values.length > 3 && values.every((v, i) => !i || v <= values[i - 1]), values.join());
  assert.ok(seen.at(-1)[0] < 500, `${seen.at(-1)[0]} ms`);
});

check('a quick second choice goes straight to its target, from any point of the first', async () => {
  const p = await moving();
  await rested(p);
  const straight = {};
  for (const by of ['month', 'year', 'week']) {
    await p.click(`[data-fk="by:${by}"]`);
    straight[by] = await stood(p);
  }
  for (const wait of [0, 40, 120]) {
    await p.evaluate(async (wait) => {
      const pause = () => new Promise((r) => setTimeout(r, wait));
      for (const key of ['by:month', 'prev', 'by:week', 'by:year']) {
        document.querySelector(`[data-fk="${key}"]`).click();
        await pause();
      }
    }, wait);
    assert.deepEqual(await stood(p), straight.year, `${wait} ms apart`);
    await p.click('[data-fk="by:week"]');
    assert.deepEqual(await stood(p), straight.week, `back after ${wait}`);
  }
});

check('newer data of the same choice never moves, also while nothing else does', async () => {
  const p = await moving();
  await rested(p);
  const head = (await view(p)).head;
  await move(p, { days: { '2026-12-25': ['08:00-09:00 Editor work', '13:00-15:30 Editor work'] } });
  await still(p);
  await p.waitForFunction((was) => document.querySelector('h1 strong').textContent.replace(/\s/g, '') !== was, head);
  assert.deepEqual([await moves(p), await p.locator('[data-counting]').count()], [[], 0]);
  // Nor what is picked out of the same span.
  await p.click('[data-cat="Work"]');
  assert.deepEqual(await moves(p), []);
});

check('where less motion is asked for, nothing moves', async () => {
  const p = await moving({ look: { reducedMotion: 'reduce' } });
  for (const key of ['by:month', 'by:week', 'prev', 'next', 'by:day', 'by:year']) assert.equal(await clicked(p, key), 0, key);
  await p.click('[data-fk="by:week"]');
  await p.click('[data-fk=prev]');
  assert.equal(await p.locator('[data-counting]').count(), 0);
});

// ---------- the keys ----------

const where = async (p) => { await still(p); const v = await view(p); return `${v.by} ${v.hash}`; };
const press = async (p, key) => { await p.keyboard.press(key); return where(p); };

check('the arrows turn and the digits choose, wherever nothing else wants them', async () => {
  const p = await past('#/week', { days: HISTORY });
  assert.equal(await press(p, 'ArrowLeft'), '周 #/week/2026-12-18');
  assert.equal(await press(p, 'ArrowRight'), '周 #/week');
  assert.equal(await press(p, 'ArrowRight'), '周 #/week', 'no further than today');
  for (const [key, want] of [['1', '日 '], ['2', '周 #/week'], ['3', '月 #/month'], ['4', '年 #/year'], ['2', '周 #/week']]) assert.equal(await press(p, key), want, key);
  // The focus stays where it was: on a row of the list, the keys turn all the same.
  await p.locator('.rank .row').first().focus();
  const row = await focusKey(p);
  await press(p, 'ArrowLeft');
  assert.equal(await focusKey(p), row);
  await press(p, 'ArrowRight');
  // 自选 asks for its days, as its button does; in the month to pick from the keys are its own.
  await p.keyboard.press('5');
  await p.locator('dialog.range-pick[open]').waitFor();
  const asked = await where(p);
  for (const key of ['ArrowLeft', 'ArrowRight', '1', '3']) assert.equal(await press(p, key), asked, `${key} in the dialog`);
  assert.equal(await p.locator('dialog.range-pick[open]').count(), 1);
  await p.keyboard.press('Escape');
  await p.locator('dialog.range-pick').waitFor({ state: 'detached' });
  // With another key held they are the browser's or nobody's; Alt goes through history.
  for (const key of ['Control+ArrowLeft', 'Shift+ArrowLeft', 'Meta+ArrowLeft', 'Control+1', 'Alt+1', 'Shift+3', 'Control+Alt+ArrowLeft']) assert.equal(await press(p, key), '周 #/week', key);
  // The tooltips tell the keys.
  assert.deepEqual(await p.locator('.date .seg button, .date .ico').evaluateAll((xs) => xs.map((x) => x.title)), ['按 1', '按 2', '按 3', '按 4', '按 5', '前一周（←）', '后一周（→）']);
});

check('no key is taken from the squares, a field, a list to choose from or a menu', async () => {
  const p = await past('#/week', { days: HISTORY });
  const at = await where(p);
  await p.locator('.cells .sq[tabindex="0"]').focus();
  for (const key of ['ArrowLeft', 'ArrowRight', '1', '4']) assert.equal(await press(p, key), at, `${key} on a square`);
  assert.equal((await focusKey(p)).slice(0, 3), 'sq:', 'the arrows went over the squares');
  for (const [tag, props] of [['input', { type: 'text' }], ['input', { type: 'range' }], ['textarea', {}], ['select', {}], ['div', { contentEditable: 'true', tabIndex: 0 }], ['div', { role: 'slider', tabIndex: 0 }]]) {
    await p.evaluate(([tag, props]) => {
      const el = Object.assign(document.createElement(tag), props);
      if (props.role) el.setAttribute('role', props.role);
      el.id = 'field';
      document.querySelector('#app').append(el);
      el.focus();
    }, [tag, props]);
    for (const key of ['ArrowLeft', 'ArrowRight', '1', '3']) assert.equal(await press(p, key), at, `${key} in ${tag} ${props.type ?? props.role ?? ''}`);
    await p.evaluate(() => document.querySelector('#field').remove());
  }
  await p.locator('.rank .row').first().click();
  await p.locator('main.app').waitFor();
  const own = await where(p);
  await p.locator('.self .dots, .self .cat').first().focus();
  await p.keyboard.press('Enter');
  if (await p.locator('[popover]:popover-open, select:open').count()) {
    for (const key of ['ArrowLeft', '1']) assert.equal(await press(p, key), own, `${key} with a list open`);
  }
});
