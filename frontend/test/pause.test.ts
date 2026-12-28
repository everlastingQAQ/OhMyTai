// How a pause is told, and where the panel puts the mark of the present on the
// day's curve.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { valueAt } from '../src/ui/curve.ts';
import { setLanguage } from '../src/i18n/lang.ts';
import { pauses, pausedText } from '../src/ui/pause.ts';

test('a pause says when it goes on, as the tray does (desktop/internal/tray)', () => {
  assert.deepEqual(['', '18:03', '明天', '12月27日'].map(pausedText), ['已暂停', '已暂停，18:03 继续', '已暂停，明天继续', '已暂停，12月27日继续']);
  assert.deepEqual(pauses(), [['30m', '30 分钟'], ['1h', '1 小时'], ['tomorrow', '到明天'], ['', '一直暂停']]);
  setLanguage('en');
  assert.deepEqual(['', '18:03', 'tomorrow', 'Dec 27'].map(pausedText), ['Paused', 'Paused until 18:03', 'Paused until tomorrow', 'Paused until Dec 27']);
  setLanguage('zh');
});

test('a height on the curve: that of its points, between them in between, none outside', () => {
  const points = [[0.5, 10], [1.5, 28], [2.5, 4]] as const;
  for (const [x, y] of points) assert.ok(Math.abs(valueAt(points, x)! - y) < 1e-3, `at ${x}`);
  for (let x = 0.5; x <= 1.5; x += 0.1) assert.ok(valueAt(points, x)! >= 10 - 1e-9 && valueAt(points, x)! <= 28 + 1e-9);
  assert.deepEqual([valueAt(points, 0.4), valueAt(points, 2.6), valueAt([], 1)], [null, null, null]);
});
