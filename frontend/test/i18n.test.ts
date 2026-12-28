import assert from 'node:assert/strict';
import { afterEach, test } from 'node:test';
import { dayName, monthName, monthOfYear, weekdayHeads, weekdayName, yearName } from '../src/i18n/date.ts';
import { duration, durationParts } from '../src/i18n/duration.ts';
import { language, setLanguage } from '../src/i18n/lang.ts';
import { plural } from '../src/i18n/plural.ts';
import { both, words } from '../src/i18n/words.ts';
import { dayName as shownDay, fmtDur, monthName as shownMonth, weekdayName as shownWeekday } from '../src/ui/format.ts';

afterEach(() => setLanguage('zh'));

test('Chinese until the status says otherwise, and a change is told', () => {
  assert.equal(language(), 'zh');
  assert.equal(setLanguage('zh'), false);
  assert.equal(setLanguage('en'), true);
  assert.equal(language(), 'en');
  assert.equal(setLanguage('en'), false);
  for (const said of [undefined, null, 'fr', 7]) {
    setLanguage('en');
    assert.equal(setLanguage(said), true);
    assert.equal(language(), 'zh');
  }
});

test('a catalogue answers in the language in force when it is read', () => {
  const t = words({
    pause: both('暂停', 'Pause'),
    apps: both((n: number) => `${n} 个应用`, (n: number) => plural(n, 'app', 'apps')),
  });
  assert.deepEqual([t.pause, t.apps(1)], ['暂停', '1 个应用']);
  setLanguage('en');
  assert.deepEqual([t.pause, t.apps(0), t.apps(1), t.apps(1240)], ['Pause', '0 apps', '1 app', '1,240 apps']);
});

// Never run: the type check of the tests is what reads it.
export function missingAndMismatched(): void {
  // @ts-expect-error: a language is missing.
  both('暂停');
  // @ts-expect-error: a text and a sentence are not the same entry.
  both('暂停', (n: number) => `${n}`);
  // @ts-expect-error: the English one asks for another value.
  both((n: number) => `${n}`, (name: string) => name);
}

const LENGTHS = [0, 0.4, 1, 59, 60, 90, 59 * 60, 3600, 3660, 11460, 99 * 3600 + 59 * 60, 100 * 3600, 123.6 * 3600];

test('durations in Chinese are those the page shows now', () => {
  for (const sec of [...LENGTHS, ...Array.from({ length: 2000 }, (_, i) => i * 187)]) {
    assert.equal(duration(sec), fmtDur(sec), String(sec));
  }
});

test('durations in English', () => {
  setLanguage('en');
  assert.deepEqual(LENGTHS.map(duration),
    ['0 min', '1 sec', '1 sec', '59 sec', '1 min', '2 min', '59 min', '1 h', '1 h 1 min', '3 h 11 min', '99 h 59 min', '100 h', '124 h']);
  assert.deepEqual([45, 0, 7200, 7260, 124 * 3600].map((s) => durationParts(s)),
    [[[45, 'sec']], [[0, 'min']], [[2, 'h']], [[2, 'h'], [1, 'min']], [[124, 'h']]]);
  setLanguage('zh');
  assert.deepEqual([45, 0, 7260].map((s) => durationParts(s)), [[[45, '秒']], [[0, '分']], [[2, '小时'], [1, '分']]]);
});

test('dates in Chinese are those the page shows now', () => {
  for (const [date, today] of [['2026-12-22', '2026-12-25'], ['2025-01-05', '2026-12-25'], ['2024-02-29', '2024-03-01']] as const) {
    assert.equal(dayName(date, today), shownDay(date, today));
    assert.equal(weekdayName(date), shownWeekday(date));
    assert.equal(monthName(date), shownMonth(date));
  }
  assert.deepEqual([monthOfYear('2026-12-01'), yearName('2026-12-01')], ['2026年12月', '2026年']);
});

test('dates in English', () => {
  setLanguage('en');
  assert.deepEqual([dayName('2026-12-22', '2026-12-25'), dayName('2025-01-05', '2026-12-25')], ['Dec 22', 'Jan 5, 2025']);
  assert.deepEqual(['2026-12-20', '2026-12-21', '2026-12-26'].map(weekdayName), ['Sun', 'Mon', 'Sat']);
  assert.deepEqual([monthName('2026-09-01'), monthOfYear('2026-09-01'), yearName('2026-09-01')], ['Sep', 'September 2026', '2026']);
  // The columns begin on Monday in either language.
  assert.deepEqual([weekdayHeads()[0], weekdayHeads()[6]], ['Mo', 'Su']);
});
