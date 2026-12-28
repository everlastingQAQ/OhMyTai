// What the shared views say in English, and that names kept in lists are read
// when they are shown.
import assert from 'node:assert/strict';
import { afterEach, test } from 'node:test';
import { rangeOf, spanOf, type Unit } from '../src/data/stats.ts';
import { safeText } from '../src/data/text.ts';
import { setLanguage } from '../src/i18n/lang.ts';
import { datedDay, fmtDur, fromTo, spanName } from '../src/ui/format.ts';
import { resumeWord } from '../src/ui/menu.ts';
import { HUES } from '../src/ui/tile.ts';
import { PRESETS } from '../src/ui/tint.ts';

afterEach(() => { setLanguage('zh'); });

test('spans are called by their English names, the month told once where two days share it', () => {
  setLanguage('en');
  const today = '2026-12-25';
  const name = (by: Unit, at: string) => { const n = spanName(spanOf(by, at, today), today); return [n.name, n.more, n.then].join('|'); };
  assert.equal(name('day', today), 'Today|Fri, Dec 25|yesterday');
  assert.equal(name('day', '2026-12-24'), 'Yesterday|Thu, Dec 24|the day before');
  assert.equal(name('week', today), 'This week|Dec 21–27|last week');
  assert.equal(name('week', '2025-12-10'), 'Dec 8–14, 2025||the week before');
  assert.equal(name('month', today), 'This month|December 2026|last month');
  assert.equal(name('year', '2025-06-01'), 'Last year|2025|the year before');
  const range = (from: string, to: string) => { const n = spanName(rangeOf(from, to, today), today); return [n.name, n.more, n.then].join('|'); };
  assert.equal(range('2026-12-01', '2026-12-05'), 'Dec 1–5|5 days|the 5 days before');
  assert.equal(range('2025-12-28', '2026-01-03'), 'Dec 28, 2025 – Jan 3, 2026|7 days|the 7 days before');
  // Over a turn of month within an earlier year, the year is told once, at the end.
  assert.equal(name('week', '2025-10-29'), 'Oct 27 – Nov 2, 2025||the week before');
  assert.equal(range('2025-10-27', '2025-11-02'), 'Oct 27 – Nov 2, 2025|7 days|the 7 days before');
  assert.equal(range('2026-10-26', '2026-11-01'), 'Oct 26 – Nov 1|7 days|the 7 days before');
  assert.equal(fromTo('2025-10-27', '2025-11-02', today, today), 'Oct 27 – Nov 2, 2025');
  assert.equal(datedDay('2025-01-06', today), 'Mon, Jan 6, 2025');
  assert.equal(fmtDur(11460), '3 h 11 min');
});

test('the Chinese of the same is as it was', () => {
  const today = '2026-12-25';
  const n = spanName(rangeOf('2026-12-01', '2026-12-05', today), today);
  assert.deepEqual([n.name, n.more, n.then], ['12月1日到5日', '5天', '前5天']);
  assert.equal(datedDay(today, today), '12月25日 周五');
  assert.equal(spanName(spanOf('week', '2025-10-29', today), today).name, '2025年10月27日到11月2日');
  assert.equal(fromTo('2025-10-27', '2025-11-02', today, today), '2025年10月27日到2025年11月2日');
});

test('names that lie in lists are in the language of the moment they are read', () => {
  const read = () => [HUES.find(([id]) => id === 'grey')![1], PRESETS[0]![0], resumeWord('记录'), resumeWord('恢复记录'), safeText('  ')];
  assert.deepEqual(read(), ['灰', '湖蓝', '记录', '恢复记录', '（未命名）']);
  setLanguage('en');
  assert.deepEqual(read(), ['Gray', 'Lake', 'Record', 'Record again', '(unnamed)']);
});
