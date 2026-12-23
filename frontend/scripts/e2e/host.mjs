// A page on one of the made-up hosts (test/harness/host.js), and how a check moves it.
import { origin, page, settled } from './lab.mjs';

/** `kind`: files, zones, v2 or past, with what that takes. Unless something is held back it is returned once read. */
export async function host(kind, options = {}, { width = 1280, height = 800, hash = '', tz = 'UTC', ...extra } = {}) {
  const p = await page(width, height, { timezoneId: tz, ...extra });
  await p.goto(`${origin}/harness/${hash}`);
  await p.evaluate(async ([kind, options]) => { await (await import('/harness/host.js'))[kind](options); }, [kind, options]);
  if (!options.hold) await settled(p);
  return p;
}
/** Changes the host and has it looked at again, as when the window comes to the front; `quiet`: nobody looks. */
export const move = (p, change = {}, quiet = false) => p.evaluate(([c, q]) => window.move(c, q), [change, quiet]);
/** Lets go of answers held back for a date, or of all; `good`: whether they are any good. */
export const free = async (p, what = null, good = undefined, which = 'all') => { await p.evaluate(([a, b, c]) => window.free(a, b ?? undefined, c), [what, good ?? null, which]); await p.waitForTimeout(60); };
export const reads = (p) => p.evaluate(() => z.reads.slice().sort());
export const held = (p) => p.evaluate(() => z.queue.map((q) => q.what));

/**
 * A short history whose sums can be made in the head. Recording began on
 * Tuesday, 1 December 2026; it is looked at on Friday the 25th, at 16:00.
 */
export const HISTORY = {
  '2026-12-02': ['08:00-12:00 Editor work'],
  '2026-12-14': ['09:00-12:00 Editor work'],
  '2026-12-18': ['15:00-17:00 Editor work'],
  '2026-12-20': ['10:00-11:00 Player entertainment'],
  '2026-12-21': ['09:00-11:00 Editor work', '11:10-11:30 Chat communication'],
  '2026-12-23': ['10:00-11:00 Editor work', '22:00-24:00 Player entertainment'],
  '2026-12-24': ['00:00-00:30 Player entertainment', '14:00-15:00 Browser study docs.example.com'],
  '2026-12-25': ['08:00-09:00 Editor work', '15:50-17:00 Chat communication'],
};
export async function past(hash = '', { iso = '2026-12-25T16:00:00+08:00', first = '2026-12-01', days = HISTORY, ...options } = {}, look = {}) {
  const p = await host('past', { iso, first, days, ...options }, { hash, tz: 'Asia/Shanghai', reducedMotion: 'reduce', ...look });
  if (!options.hold) await still(p);
  return p;
}
/** Until everything asked for has been answered and drawn. */
export const still = (p) => p.waitForFunction(() => !z.queue.length && !document.querySelector('[aria-busy=true], .cells .sq[data-tip$="正在读取"]'));

/** Fifty-seven weeks of made-up use: `long` hours on most days, shorter weekends, a day off now and then. */
export const filled = (long) => Object.fromEntries(Array.from({ length: 400 }, (_, i) => [new Date(Date.UTC(2027, 0, 3 - i)).toISOString().slice(0, 10), i])
  .filter(([, i]) => i % 13 !== 6).map(([d, i]) => {
    const at = (t) => `${String(Math.floor(t / 60)).padStart(2, '0')}:${String(t % 60).padStart(2, '0')}`, n = Math.max(20, Math.round(long * 60 * (i % 7 > 4 ? 0.4 : 1 - (i % 5) * 0.09))), from = Math.min(9 * 60 + (i % 4) * 12, 1440 - n);
    const cut = [0, 0.45, 0.62, 0.8, 0.94, 1].map((x) => from + Math.round(n * x));
    return [d, ['Code-Studio work', 'Browser entertainment video.example.net', 'Chatter communication', 'An-Application-With-A-Name-Nobody-Would-Choose study', 'Player entertainment'].map((what, j) => `${at(cut[j])}-${cut[j + 1] === 1440 ? '24:00' : at(cut[j + 1])} ${what}`)];
  }));
