// What the pages do with the language beyond their own words: the names the
// background makes up, and the names of the categories, which are stored once.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { kinds, FIVE, NONE, type Category } from '../src/data/categories.ts';
import { categoryError } from '../src/desktop/catalog.ts';
import { bare } from '../src/desktop/entries.ts';
import { onLanguage, setLanguage } from '../src/i18n/lang.ts';

const names = (all: readonly Category[]) => all.map((c) => c.name);

test('a built-in category says its shipped name in the language in force', () => {
  const kept: Category[] = [...FIVE.slice(0, 2), { id: 'Communication', name: '聊天', colour: 'violet' }, ...FIVE.slice(3), { id: 'k00000001', name: '工作室', colour: 'teal' }];
  // Kinds made before the language changed follow it.
  const k = kinds(kept);
  assert.deepEqual(names(k.all), ['工作', '学习', '聊天', '娱乐', '其他', '工作室']);
  setLanguage('en');
  assert.deepEqual(names(k.all), ['Work', 'Study', '聊天', 'Entertainment', 'Other', '工作室']);
  assert.deepEqual([k.of('Work').name, k.of(NONE).name, k.of('k00000009').name], ['Work', 'Uncategorized', 'k00000009']);
  // Another is called that already: no two are called the same.
  assert.deepEqual(names(kinds([...FIVE, { id: 'k00000002', name: 'work', colour: 'teal' }]).all).slice(0, 2), ['工作', 'Study']);
  setLanguage('zh');
  assert.deepEqual(names(k.all), ['工作', '学习', '聊天', '娱乐', '其他', '工作室']);
  assert.equal(k.of(NONE).name, '未分类');
});

test('the words of an English page are taken only while it is English', () => {
  const all = kinds().all, taken = (name: string) => categoryError(name, all, null) !== null;
  assert.deepEqual(['All', 'uncategorized', 'Not recorded', '全部'].map(taken), [false, false, false, true]);
  setLanguage('en');
  assert.deepEqual(['All', 'uncategorized', 'Not recorded', '全部', 'Work'].map(taken), [true, true, true, true, false]);
  // The five are now called in English, and nothing else may be called that.
  assert.ok(categoryError('work', kinds().all, null) !== null);
  assert.equal(categoryError('Work', kinds().all, 'Work'), null);
  setLanguage('zh');
});

test('the names the background makes up are told apart in either language', () => {
  assert.equal(bare('未命名应用 1a2b'), '');
  assert.equal(bare('Unnamed app 1a2b'), '');
  assert.equal(bare('Editor - old - old'), bare('Editor'));
  assert.equal(bare('Editor 历史 历史'), bare('Editor'));
});

test('whoever listens hears of another language, and of no other status', () => {
  let heard = 0;
  const off = onLanguage(() => { heard++; });
  assert.equal(setLanguage('zh'), false);
  assert.equal(setLanguage(undefined), false);
  assert.equal(setLanguage('en'), true);
  assert.equal(setLanguage('en'), false);
  off();
  setLanguage('zh');
  assert.equal(heard, 1);
});
