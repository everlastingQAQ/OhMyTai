// Names of civil dates ("YYYY-MM-DD"). Only names: which days make a week, and
// that a week begins on Monday, is data/'s and the same in every language.
// The clock is the 24-hour one in both, `clock` in ui/format.ts.

import { monthDay, weekday } from '../data/time.ts';
import { language } from './lang.ts';

const SHORT = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
const LONG = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];

const year = (date: string): string => date.slice(0, 4);

/** "周二", "Tue". */
export function weekdayName(date: string): string {
  return language() === 'en' ? ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'][weekday(date)]! : `周${'日一二三四五六'[weekday(date)]}`;
}

/** The heads of a calendar's columns, Monday first. */
export function weekdayHeads(): readonly string[] {
  return language() === 'en' ? ['Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa', 'Su'] : ['一', '二', '三', '四', '五', '六', '日'];
}

/** "12月22日", "Dec 22", with the year when it is not `today`'s. */
export function dayName(date: string, today: string): string {
  const { month, day } = monthDay(date), here = year(date) === year(today);
  if (language() === 'en') return `${SHORT[month - 1]} ${day}${here ? '' : `, ${year(date)}`}`;
  return `${here ? '' : `${year(date)}年`}${month}月${day}日`;
}

/** "12月", "Dec": short, for the foot of a chart. */
export function monthName(date: string): string {
  const { month } = monthDay(date);
  return language() === 'en' ? SHORT[month - 1]! : `${month}月`;
}

/** "2026年12月", "December 2026". */
export function monthOfYear(date: string): string {
  const { month } = monthDay(date);
  return language() === 'en' ? `${LONG[month - 1]} ${year(date)}` : `${year(date)}年${month}月`;
}

/** "2026年", "2026". */
export function yearName(date: string): string {
  return language() === 'en' ? year(date) : `${year(date)}年`;
}
