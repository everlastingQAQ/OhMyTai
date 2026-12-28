// What a range shows, against what the background itself says of the same days:
// its CSV export, its sums of days and its day views. Three years or more of made-up
// history, in zones with and without daylight saving. The real background of
// desktop/cmd/devbridge answers.
//   npm run build && node scripts/range-e2e.mjs --bridge <devbridge binary> --out <dir> [--dist <dir>] [--only <zone>]
import assert from 'node:assert/strict';
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { before, rangeOf } from '../src/data/stats.ts';
import { addDays } from '../src/data/time.ts';
import { dayName, fmtDur, spanName } from '../src/ui/format.ts';
import { suite, until } from './lab.mjs';

const { scene, run, out } = suite('range-e2e');
const DAY = 86400;

/** Days on which a zone's clocks were moved, within the history. */
const ZONES = {
  'Asia/Shanghai': [],
  'Europe/London': ['2025-10-26', '2026-03-29', '2026-10-25'],
  // Moved at midnight: a day without one, and one with two.
  'America/Havana': ['2025-11-02', '2026-03-08', '2026-11-01'],
  // By half an hour.
  'Australia/Lord_Howe': ['2025-10-05', '2026-04-05', '2026-10-04'],
};
/** Three weeks ago: what ends before it is past in every zone. */
const RECENT = new Date(Date.now() - 21 * DAY * 1000).toISOString().slice(0, 10);
/** The dates the checks name go with the year this runs in: the last whole one, and the last leap day passed. */
const YEAR = Number(RECENT.slice(0, 4)), LAST = YEAR - 1;
const LEAP = Array.from({ length: 9 }, (_, n) => YEAR - n).find((y) => new Date(Date.UTC(y, 1, 29)).getUTCMonth() === 1 && `${y}-03-05` <= RECENT);
/** The first week of June that lies wholly in June, as Monday and Sunday. */
const JUNE = addDays(`${LAST}-06-01`, (8 - new Date(`${LAST}-06-01T00:00:00Z`).getUTCDay()) % 7);
/** The history reaches back past the earliest of them, with room for the days it is compared with. */
const EARLIEST = [`${LEAP}-02-20`, `${LAST}-01-01`, ...Object.values(ZONES).flat()].sort()[0];
const DAYS = Math.max(1100, Math.ceil((Date.now() - Date.parse(`${EARLIEST}T00:00:00Z`)) / (DAY * 1000)) + 40);
/** The days of the history around those, which have a record on whatever day and at whatever hour this runs. */
const FILLED = new Set([...Object.values(ZONES).flat(), `${LEAP}-02-29`, `${LEAP}-03-01`].flatMap((d) => [addDays(d, -1), d, addDays(d, 1)]));

/**
 * A few stretches a day, the same on every run. None within two hours of the
 * present time of day: what is cut at this moment does not depend on when,
 * to the second, somebody looks.
 */
function history() {
  let seed = 20261224;
  const rnd = (n) => (seed = (seed * 48271) % 2147483647) % n;
  const now = Math.floor(Date.now() / 1000), midnight = now - (now % DAY), records = [];
  const apps = [['Code Studio', 'work'], ['chrome', 'study'], ['Google Chrome', 'other'], ['Chatter', 'communication'], ['Player', 'entertainment'], ['Notes', 'work'], ['画图', 'other']];
  for (let back = DAYS; back >= 0; back--) {
    // Every so often a day has nothing, but never one that a check names.
    const filled = FILLED.has(new Date((midnight - back * DAY) * 1000).toISOString().slice(0, 10));
    if (back % 17 === 3 && !filled) continue;
    // One tool was given up, another is new.
    const own = [...apps, ...(back > 200 && back < 420 ? [['Old Tool', 'work']] : []), ...(back < 40 ? [['New Tool', 'study']] : [])];
    for (const hour of [1, 4, 7, 10, 13, 16, 19, 22]) {
      // All that chance decides, before the time of day drops any: the other stretches are the same at any hour.
      const start = midnight - back * DAY + hour * 3600 + rnd(600), seconds = 60 + rnd(5400), skipped = rnd(3) === 0, [app, category] = own[rnd(own.length)];
      const away = Math.abs((((start - now) % DAY) + DAY + DAY / 2) % DAY - DAY / 2);
      if (skipped && !filled || start > now - 7200 || away < 2 * 3600 + 5400) continue;
      records.push({ app, category, ago: now - start, seconds });
    }
  }
  return records;
}
const HISTORY = history();

/** A name as the page reads here: without its spaces. */
const plainName = (s) => s.replace(/\s/g, '');
const say = (s) => fmtDur(s).replace(/\s/g, '').replace('分钟', '分');
/** As the headline has it: whole hours only from a thousand on. */
const big = (s) => { const m = Math.round(s / 60), h = m >= 60000 ? Math.round(m / 60) : Math.floor(m / 60); return `${h ? `${h}小时` : ''}${m < 60000 && (m % 60 || !h) ? `${m % 60}分` : ''}`; };
const sumBy = (rows, key) => rows.reduce((m, r) => m.set(r[key], (m.get(r[key]) ?? 0) + r.seconds), new Map());
const total = (rows) => rows.reduce((n, r) => n + r.seconds, 0);
/** As the ranking is ordered: the most first, equals by name. */
const byTime = ([a, m], [z, n]) => n - m || (a < z ? -1 : 1);

/**
 * The host's date and the seconds its clock reads since midnight, from the
 * background's own answers, as the page has them. Node carries time zone data
 * of its own, which may be of another release than the background's: they then
 * differ on what hour it is in some zone, and near midnight on what day.
 */
async function hostClock(host) {
  const ask = async (method, params) => {
    const { epoch, generation } = await host.api('conn');
    const { result, error } = await host.api('call', { method, params, ref: { epoch, generation } });
    assert.ok(result, `${method}: ${JSON.stringify(error)}`);
    return result;
  };
  const now = Math.floor(Date.now() / 1000), within = (from, to) => now >= from && now < to;
  const { zoneRev, runs } = await ask('zone.get', {});
  const { date } = runs.find((r) => within(r.start, r.end));
  const { Zone } = (await ask('day.read', { date, zoneRev })).day;
  const { Offset } = Zone.find((z) => within(z.Start, z.End));
  return { date, wall: now + Offset - Date.parse(`${date}T00:00:00Z`) / 1000 };
}

/** The background's own answers, and what the page shows of a stretch of days. */
function asking({ p, host }, today) {
  // A directory of its own: an export found there is the one just asked for.
  const exports = mkdtempSync(join(tmpdir(), 'ohmytai-range-csv-'));
  let files = 0;
  /** app,category,seconds for each day of a stretch, as the CSV export writes it. */
  async function csv(from, to) {
    const path = join(exports, `${++files}.csv`);
    await host.api('choose', path);
    await until(async () => {
      const { epoch, generation } = await host.api('conn');
      const r = await host.api('data', { method: 'data.export', params: { kind: 'daily', from, to }, ref: { epoch, generation } });
      if (r?.error) await host.api('choose', path);
      return r && !r.error;
    }, `export ${from} ${to}`);
    await until(async () => existsSync(path) && (await host.status()).data?.state !== 'running', `written ${from} ${to}`, 60000);
    return readFileSync(path, 'utf8').split('\r\n').slice(1).filter(Boolean).map((line) => {
      const [date, app, category, seconds] = line.split(',');
      return { date, app, category, seconds: Number(seconds) };
    });
  }
  /** Read with the page's own code: every day of a stretch, and what one day adds up to until a time of day. */
  const inside = (work, arg) => p.evaluate(async ([work, arg]) => {
    const { epoch, generation } = await (await fetch('/bridge/conn')).json(), ref = { epoch, generation };
    const ask = async (method, params) => (await (await fetch('/bridge/call', { method: 'POST', body: JSON.stringify({ ref, method, params }) })).json()).result;
    const [{ daySum, parseSums }, { parseSnapshot }, { buildDay }, { addDays }] = await Promise.all(['sums', 'contract', 'model', 'time'].map((f) => import(`/data/${f}.js`)));
    const { zoneRev } = await ask('zone.get', {});
    if (work === 'sums') {
      const rows = [];
      for (let to = arg.to; to >= arg.from;) {
        const part = parseSums(await ask('days.read', { from: arg.from, to, zoneRev }), arg.from, to);
        for (const d of part.days) for (const u of d.uses) rows.push({ date: d.date, app: u.target.name, seconds: u.seconds });
        to = addDays(part.from, -1);
      }
      return rows;
    }
    const day = buildDay(parseSnapshot((await ask('day.read', { date: arg.date, zoneRev })).day, arg.date, { v2: true }), Infinity);
    return daySum(day, arg.until).uses.map((u) => ({ app: u.target.name, category: u.category, seconds: u.seconds }));
  }, [work, arg]);

  /** The page at this address, every row of its ranking shown; `compared`: once its total is held against that before. */
  async function page(hash, name, compared = false) {
    await p.evaluate((h) => { location.hash = h; }, hash);
    await p.waitForFunction(([h, name]) => location.hash === h && [...(document.querySelector('.which')?.children ?? [])].some((x) => x.textContent === name)
      && !document.querySelector('[aria-busy=true], main[data-wait], .cells .sq[data-tip$="正在读取"]'), [hash, name], { timeout: 30000 });
    // The days before may arrive after those shown.
    if (compared) await p.locator('.delta').waitFor({ timeout: 30000 });
    // The comparison arriving does not move the total again, but a count may still be on its way.
    await p.waitForFunction(() => !document.querySelector('h1 [data-counting]'));
    // The rest of a long list first: the row of the brief apps may be in it.
    for (const fold of ['all', 'brief']) {
      const closed = p.locator(`.rank [data-fk=${fold}][aria-expanded=false]`);
      if (await closed.count()) await closed.click();
    }
    return p.evaluate(() => {
      const t = (e) => e?.textContent.replace(/\s/g, '') ?? null;
      const word = (e) => { const c = e.cloneNode(true); for (const x of c.querySelectorAll('[aria-hidden=true]')) x.remove(); return t(c).replace(/<?\d+%$/, ''); };
      return {
        total: t(document.querySelector('#total strong')), delta: t(document.querySelector('.delta')),
        rows: [...document.querySelectorAll('.rank:not(.uses) .row')].map((r) => [t(r.querySelector('.name')), t(r.querySelector('.len'))]),
        cats: [...document.querySelectorAll('.tabs button:not([data-cat=""])')].map(word),
      };
    });
  }
  const spoken = (from, to) => spanName(rangeOf(from, to, today), today).name;
  return { done: () => rmSync(exports, { recursive: true, force: true }), csv, inside, page, range: (from, to, compared) => page(`#/range/${from}_${to}`, spoken(from, to), compared) };
}

for (const [zoneName, moved] of Object.entries(ZONES)) {
  scene(zoneName, { host: { consentDays: 3, history: HISTORY, zoneName } }, async (w) => {
    const { p, host, check } = w;
    // A day is read for it, which needs the store open.
    await host.phase('recording');
    const { date: today } = await hostClock(host);
    const q = asking(w, today), ago = (n) => addDays(today, -n);
    let first, all;

    await check('the export and the sums of days tell the same of three years, to the second', async () => {
      all = await q.csv(ago(DAYS + 5), today);
      first = all[0].date;
      assert.ok(first <= ago(DAYS - 3), first);
      const sums = await q.inside('sums', { from: first, to: today });
      const each = (rows) => [...rows.reduce((m, r) => m.set(`${r.date} ${r.app}`, (m.get(`${r.date} ${r.app}`) ?? 0) + r.seconds), new Map())].sort();
      assert.deepEqual(each(sums), each(all));
    });

    /** Every figure of a range, and of how it compares, from the export alone. */
    async function holds(from, to, why) {
      const mine = await q.csv(from, to), b = before(rangeOf(from, to, today)), what = `${zoneName}, ${why}: ${from} to ${to}`;
      const apps = sumBy(mine, 'app'), kinds = sumBy(mine, 'category');
      let was = [];
      // Nothing that began before the records is compared with.
      const compared = from === to ? b.from > first : b.from >= first;
      if (compared) {
        was = b.from <= (b.cut ? addDays(b.to, -1) : b.to) ? await q.csv(b.from, b.cut ? addDays(b.to, -1) : b.to) : [];
        if (b.cut) {
          const names = new Map(mine.concat(all).map((r) => [r.app, r.category]));
          was = was.concat((await q.inside('cut', { date: b.to, until: (await hostClock(host)).wall })).map((r) => ({ ...r, category: names.get(r.app) })));
        }
      }
      const diff = total(mine) - total(was), then = spanName(rangeOf(from, to, today), today).then;
      const delta = !total(mine) ? null : total(was) && Math.abs(diff) >= 300 ? `比${then}${to === today ? '这时候' : ''}${diff > 0 ? '多' : '少'}${fmtDur(Math.abs(diff)).replace(/\s/g, '')}`
        : !compared ? (from !== to ? `记录从${dayName(first, today)}开始，没法比` : null)
          : !total(was) ? `${then}${to === today ? '这时候' : ''}没有记录` : null;
      const seen = await q.range(from, to, delta !== null);
      assert.equal(seen.total, total(mine) ? big(total(mine)) : seen.total, what);
      // The apps under a minute follow the others, after a row of their sum, where there are several beside others.
      const line = ([a, n]) => [plainName(a), say(n)], ranked = [...apps].sort(byTime), brief = ranked.filter(([, n]) => n < 60);
      const rows = brief.length < 2 || brief.length === ranked.length ? ranked.map(line)
        : [...ranked.filter(([, n]) => n >= 60).map(line), [`不到1分钟的${brief.length}个应用`, say(brief.reduce((x, [, n]) => x + n, 0))], ...brief.map(line)];
      assert.deepEqual(seen.rows, rows, what);
      // One category alone is not set out as a choice.
      assert.deepEqual(seen.cats.slice().sort(), (kinds.size < 2 ? [] : [...kinds.keys()]).sort(), what);
      assert.equal(seen.delta, delta, what);
      return { seen, mine };
    }

    await check('total, ranking, categories and the comparison of the total: ending today, a year change, a leap day', async () => {
      await holds(ago(29), today, 'ends today');
      await holds(ago(60), ago(30), 'a month past');
      await holds(`${LAST}-12-20`, `${YEAR}-01-10`, 'a year change');
      await holds(`${LEAP}-02-20`, `${LEAP}-03-05`, 'a leap day');
      await holds(`${LEAP}-02-29`, `${LEAP}-03-01`, 'from a leap day');
      // A tool given up and one that is new.
      const { seen } = await holds(ago(150), today, 'gone and new');
      assert.ok(seen.rows.some(([a]) => a === 'NewTool') && !seen.rows.some(([a]) => a === 'OldTool'), JSON.stringify(seen.rows));
    });

    if (moved.length) {
      await check('over the days the clocks were moved', async () => {
        for (const d of moved) {
          await holds(addDays(d, -5), addDays(d, 5), `clocks moved on ${d}`);
          await holds(d, d, 'that day alone');
          await holds(addDays(d, 1), addDays(d, 10), 'compared with them');
        }
      });
    }

    await check('the first recorded day inside the days before, after them, and at their start', async () => {
      await holds(addDays(first, 5), addDays(first, 14), 'recording began within the days before');
      await holds(first, addDays(first, 9), 'it began after them');
      await holds(addDays(first, 10), addDays(first, 19), 'it began with them');
    });

    await check('one day is 日; exactly a week, a month or a year is that', async () => {
      const same = async (from, to, by, at) => {
        const range = await q.range(from, to), span = await q.page(`#/${by}/${at}`, spanName({ by, from, to, end: to, now: false }, today).name);
        assert.deepEqual(range.total, span.total, `${by} of ${at}`);
        assert.deepEqual(range.rows, span.rows, `${by} of ${at}`);
      };
      const d = ago(9), { seen: one } = await holds(d, d, 'that day as a range'), own = await q.page(`#/day/${d}`, spanName(rangeOf(d, d, today), today).name, one.delta !== null);
      assert.deepEqual(one, own);
      await same(JUNE, addDays(JUNE, 6), 'week', addDays(JUNE, 6));
      await same(`${LAST}-03-01`, `${LAST}-03-31`, 'month', `${LAST}-03-31`);
      await same(`${LAST}-01-01`, `${LAST}-12-31`, 'year', `${LAST}-12-31`);
    });

    await check('all of it at once', async () => {
      const { seen } = await holds(first, today, 'everything');
      assert.equal(seen.delta, `记录从${dayName(first, today)}开始，没法比`);
      writeFileSync(join(out, `${zoneName.replace('/', '-')}.txt`), `${first} to ${today}: ${seen.total}, ${seen.rows.length} apps\n`);
      await p.screenshot({ path: join(out, `${zoneName.replace('/', '-')}.png`) });
    });

    await check('merged names and a category chosen for one hold in a range as everywhere', async () => {
      await p.evaluate(async () => {
        const { epoch, generation } = await (await fetch('/bridge/conn')).json(), ref = { epoch, generation };
        const ask = async (method, params) => {
          const { result, error } = await (await fetch('/bridge/call', { method: 'POST', body: JSON.stringify({ ref, method, params }) })).json();
          if (error) throw new Error(`${method}: ${JSON.stringify(error)}`);
          return result;
        };
        for (const patch of [{ merge: { head: 'Google Chrome', names: ['chrome'] } }, { categorize: { keys: ['Player'], category: 'Work' } }]) {
          const { namesRev } = await ask('names.read', { count: false }), { rev } = await ask('settings.get', {});
          await ask('names.update', { rev, namesRev, patch });
        }
      });
      // A window of its own reads everything under the new names.
      await p.reload();
      await p.locator('main.time:not([data-wait])').waitFor();
      all = await q.csv(first, today);
      assert.ok(!all.some((r) => r.app === 'chrome') && all.filter((r) => r.app === 'Player').every((r) => r.category === '工作'), 'the export has them so');
      for (const [from, to] of [[ago(29), today], [ago(400), ago(300)]]) {
        const { seen } = await holds(from, to, 'merged and sorted');
        assert.ok(seen.rows.some(([a]) => a === 'GoogleChrome') && !seen.rows.some(([a]) => a === 'chrome'), JSON.stringify(seen.rows));
      }
    });
    q.done();
  });
}

await run();
