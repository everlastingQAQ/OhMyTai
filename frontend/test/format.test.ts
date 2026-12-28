import assert from 'node:assert/strict';
import { test } from 'node:test';
import { spanOf, type Unit } from '../src/data/stats.ts';
import { clock, dayName, fmtDur, monogram, percents, safeText, spanName } from '../src/ui/format.ts';

test('durations in words: to the minute, a long sum to the hour', () => {
  assert.deepEqual([0, 1, 59, 60, 59 * 60, 3600, 11460, 99 * 3600 + 59 * 60, 100 * 3600, 123.6 * 3600].map(fmtDur),
    ['0 分钟', '1 秒', '59 秒', '1 分钟', '59 分钟', '1 小时', '3 小时 11 分', '99 小时 59 分', '100 小时', '124 小时']);
});

test('percents always sum to 100', () => {
  for (const v of [[1, 1, 1], [4260, 3180, 1800, 1320, 900], [1, 999999]]) {
    assert.equal(percents(v).reduce((a, b) => a + b, 0), 100);
  }
  assert.deepEqual(percents([0, 0]), [0, 0]);
});

test('safeText strips control and bidi characters and caps length', () => {
  assert.equal(safeText('\u202eexe.txt'), 'exe.txt');
  assert.equal(safeText('a\u0000b\u200bc'), 'abc');
  assert.equal([...safeText('A'.repeat(200))].length, 80);
  assert.equal(safeText('   '), '（未命名）');
});

test('monogram', () => {
  assert.equal(monogram('Code Studio', 'app'), 'CS');
  assert.equal(monogram('www.example.com', 'site'), 'E');
  assert.equal(monogram('docs.example.com', 'site'), 'D');
  assert.equal(monogram('飞书', 'app'), '飞');
});

test('what a day, a week, a month and a year are called', () => {
  const name = (by: Unit, at: string, today = '2026-12-22') => { const n = spanName(spanOf(by, at, today), today); return [n.name, n.more, n.then].join('|'); };
  assert.deepEqual(['2026-12-22', '2026-12-21', '2026-12-20', '2025-12-31'].map((d) => name('day', d)),
    ['今天|12月22日 周二|昨天', '昨天|12月21日 周一|前一天', '12月20日 周日||前一天', '2025年12月31日 周三||前一天']);
  assert.deepEqual(['2026-12-22', '2026-12-20', '2026-12-02', '2026-01-01'].map((d) => name('week', d)),
    ['这周|12月21日到27日|上周', '上周|12月14日到20日|前一周', '11月30日到12月6日||前一周', '2025年12月29日到1月4日||前一周']);
  assert.deepEqual(['2026-12-01', '2026-11-30', '2026-10-31', '2025-12-01'].map((d) => name('month', d)),
    ['这个月|2026年12月|上个月', '上个月|2026年11月|前一个月', '2026年10月||前一个月', '2025年12月||前一个月']);
  assert.deepEqual(['2026-01-01', '2025-12-31', '2024-02-29'].map((d) => name('year', d)), ['今年|2026年|去年', '去年|2025年|前一年', '2024年||前一年']);
  assert.equal(name('month', '2026-12-31', '2027-01-01'), '上个月|2026年12月|前一个月');
  assert.deepEqual([dayName('2026-01-05', '2026-12-22'), dayName('2025-01-05', '2026-12-22')], ['1月5日', '2025年1月5日']);
  assert.deepEqual([0, 9 * 3600 + 6 * 60 + 59, 86400].map(clock), ['00:00', '09:06', '24:00']);
});
