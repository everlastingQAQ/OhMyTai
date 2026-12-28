// The light that fills the window from top to foot (ui/light.ts), on every
// kind of page: by day, at dusk and by night. Every word stays readable in it.
import { noOverflow, readable, seen } from '../lab.mjs';
import { move, past } from './host.mjs';
import { assert, at, check, focusKey, origin, page, press, scrolled, settled, shot } from './lab.mjs';

/** A winter's day of the sample: the sun rises at 7:03 and sets at 16:57. */
async function winter(p, time, look = '') {
  await p.goto('about:blank');
  await p.goto(`${origin}/?demo&days=400&now=2026-12-22T${time}${look && `&look=${look}`}`);
  await settled(p);
  await p.evaluate(() => document.fonts.ready);
}
/** Every page in turn, and each at rest and scrolled so far. */
async function through(p, scroll, look) {
  for (const where of ['day', 'week', 'month', 'year', 'app']) {
    if (where !== 'day') await press(p, `by:${where === 'app' ? 'week' : where}`);
    if (where === 'app') { await p.locator('.rank .row[data-app]').first().click(); await at(p, 'app'); }
    // Out of the way: what lies under the mouse has a look of its own.
    await p.mouse.move(3, 300);
    for (const y of [0, scroll]) {
      await p.evaluate((y) => { document.querySelector('#root').scrollTop = y; }, y);
      await look(`${where}, scrolled ${y}`);
    }
  }
}

for (const [name, times] of [['in the morning', ['00:10', '06:58', '07:08']], ['by day', ['09:30', '12:00', '16:52']], ['in the evening', ['17:02', '19:30', '23:50']]]) {
  check(`one light fills the window from top to foot on every page: ${name}`, async () => {
    const p = await page(1280, 769, { reducedMotion: 'reduce' });
    for (const time of times) {
      const dark = time < '07:00' || time > '17:00';
      await winter(p, time);
      const look = await p.evaluate(() => { const s = getComputedStyle(document.documentElement); return [document.documentElement.className, s.colorScheme, s.getPropertyValue('--top')]; });
      assert.deepEqual(look.slice(0, 2), dark ? ['dark', 'dark'] : ['light', 'light'], time);
      await through(p, 260, async (where) => {
        // Down the edge of the window, where nothing stands: no line where one colour meets another.
        const { least, most, jump, first } = await seen(p, () => {
          const { pixels, width, height, bright } = window.seen, col = Array.from({ length: height }, (_, y) => [0, 1, 2].map((c) => { let n = 0; for (let x = 0; x < 6; x++) n += pixels[(y * width + x) * 4 + c]; return n / 6; }));
          return {
            least: Math.min(...col.map((c) => bright(...c))), most: Math.max(...col.map((c) => bright(...c))), jump: Math.max(...col.slice(6).map((c, i) => Math.max(...c.map((v, k) => Math.abs(v - col[i][k]))))),
            first: `#${col[0].map((v) => Math.round(v).toString(16).padStart(2, '0')).join('')}`,
          };
        }), what = `${where}, at ${time}: ${JSON.stringify({ least, most, jump })}`;
        assert.ok(dark ? most < 0.1 : least > 0.42, what);
        assert.ok(jump < 5, what);
        assert.equal(first, look[2], 'the title bar can go on in the colour at the top');
      });
    }
  });
}

for (const [name, times] of [['in the small hours', ['00:20', '05:40']], ['at dawn', ['06:58', '07:06', '07:40']], ['by day', ['09:10', '12:00', '14:40', '16:00']], ['at dusk', ['16:35', '16:54', '17:00', '17:40']], ['at night', ['19:00', '21:30', '23:50']]]) {
  for (const [w, h] of [[1280, 769], [720, 560]]) check(`every word can be read ${name}, on every page: ${w}`, async () => {
    const p = await page(w, h, { reducedMotion: 'reduce' });
    for (const time of times) {
      await winter(p, time);
      await through(p, 330, (where) => readable(p, `${where}, at ${time}`));
    }
  });
}

// Whichever colours were chosen: test/tint.test.ts goes through all of them, here are the ones furthest off.
for (const tint of ['60-150', '125-100', '265-150', '350-150', '0-0']) check(`every word can be read in other colours, on every page: ${tint}`, async () => {
  const p = await page(1280, 769, { reducedMotion: 'reduce' });
  for (const [time, mode] of [['07:06', 'sky'], ['12:00', 'day'], ['03:00', 'dusk'], ['17:00', 'sky'], ['23:50', 'night']]) {
    await winter(p, time, `${mode}.${tint}.${tint}`);
    await through(p, 330, (where) => readable(p, `${where}, ${mode} at ${time}`));
  }
});

for (const time of ['00:20', '07:06', '12:00', '16:54', '17:00', '21:30']) check(`what the mouse is over can be read as well, also at the top of the window: ${time}`, async () => {
  const p = await page(900, 560, { reducedMotion: 'reduce' });
  await winter(p, time);
  await press(p, 'by:week');
  for (const what of ['.to', '.brand', '#rec', '.seg [aria-pressed=true]', '.seg button', '.date .ico', '.tabs button', '.tabs [aria-pressed=true]', '.rank .row', '.uses .row']) {
    if (what === '.uses .row') { await p.locator('.rank .row[data-app]').first().click(); await at(p, 'app'); }
    const spot = p.locator(what).first();
    await spot.evaluate((e) => { const r = document.querySelector('#root'); r.scrollTop += e.getBoundingClientRect().top - 12; });
    await spot.hover({ force: true });
    await p.waitForFunction((s) => document.querySelector(s).matches(':hover'), what);
    await readable(p, `over ${what}`);
  }
  await p.locator('[data-act=back]').click();
  await press(p, 'by:day');
  if (!(await p.locator('.it').count())) return;
  await p.locator('.it').first().evaluate((e) => { document.querySelector('#root').scrollTop += e.getBoundingClientRect().top - 12; });
  await p.locator('.it').first().hover({ force: true });
  await readable(p, 'over .it');
});

for (const reducedMotion of ['reduce', 'no-preference']) check(`dusk comes to an open window by itself, whatever is on it, and leaves the focus and the page alone: ${reducedMotion}`, async () => {
  const p = await page(1280, 600, { reducedMotion });
  await p.clock.install({ time: new Date('2026-12-22T16:55:00+08:00') });
  await p.goto(`${origin}/?demo`);
  await settled(p);
  await p.locator('.it').first().focus();
  const look = () => p.evaluate(() => [document.documentElement.className, document.documentElement.style.getPropertyValue('--top')]), before = await look(), key = await focusKey(p);
  await p.evaluate(() => { document.querySelector('#root').scrollTop = 120; });
  assert.equal(before[0], 'light');
  await p.clock.runFor(60000);
  const later = await look();
  assert.ok(later[0] === 'light' && later[1] !== before[1], `a minute later a little darker: ${later}`);
  await p.clock.runFor(180000);
  await p.waitForFunction(() => document.documentElement.className === 'dark');
  await p.clock.runFor(3000);
  assert.deepEqual([await focusKey(p), await scrolled(p)], [key, 120]);
  // Clicks go through while the one look fades into the other.
  await press(p, 'by:week');
  await p.locator('.by-week').waitFor();
});

check('a high contrast theme gets no sky and no light, only its own colours', async () => {
  const p = await page(1280, 769, { forcedColors: 'active', reducedMotion: 'reduce' });
  await winter(p, '20:30');
  await through(p, 0, async (where) => {
    const colours = await seen(p, () => { const { pixels, width, height } = window.seen; return new Set(Array.from({ length: height }, (_, y) => pixels.slice((y * width + 6) * 4, (y * width + 6) * 4 + 3).join())).size; });
    assert.equal(colours, 1, `${where}: one plain colour behind the page`);
    await noOverflow(p);
  });
  await shot(p, 'forced-colours-1280.png', false);
});

for (const width of [1280, 900, 720, 420, 320]) check(`the words on the lines of the chart stay clear of the bars, whatever hour the day begins in: ${width}`, async () => {
  const p = await past('', { iso: '2026-12-25T12:00:00+08:00', days: {} }, { width });
  // The window's own styles must leave the chart alone.
  await p.addStyleTag({ url: `${origin}/desktop/desktop.css` });
  for (const from of [0, 5, 6, 7, 8]) {
    await move(p, { days: { '2026-12-25': [`0${from}:00-12:00 Editor work`] } });
    await p.waitForFunction((n) => document.querySelectorAll('.bar').length === n, 12 - from);
    const bad = await p.evaluate(async () => {
      await document.fonts.ready;
      const box = (e) => e.getBoundingClientRect(), words = [...document.querySelectorAll('.rule span')].map(box), over = (a, b) => a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;
      if (words.length !== 2 || words.some((w) => !w.width)) return 'no words';
      if (words.some((w) => w.left < 0)) return 'outside the window';
      if (getComputedStyle(document.querySelector('.bar .tile')).filter !== 'none') return 'a grey icon';
      return words.some((w) => [...document.querySelectorAll('.bar .fill')].map(box).some((b) => over(w, b))) ? 'under a bar' : null;
    });
    assert.equal(bad, null, `from ${from}`);
  }
});
