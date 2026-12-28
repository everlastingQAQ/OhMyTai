import assert from 'node:assert/strict';
import { test } from 'node:test';
import { BRIEF, gathered } from '../src/data/brief.ts';

const rows = (...seconds: number[]) => seconds.map((s, i) => ({ key: `app:${i}`, seconds: s }));
const parted = (...seconds: number[]) => {
  const { listed, brief } = gathered(rows(...seconds));
  return [listed.map((r) => r.seconds), brief.map((r) => r.seconds)];
};

test('no app under a minute, or only one, leaves every row where it is', () => {
  assert.deepEqual(parted(), [[], []]);
  assert.deepEqual(parted(600, 61), [[600, 61], []]);
  assert.deepEqual(parted(600, 90, 12), [[600, 90, 12], []]);
});

test('several apps under a minute are gathered, in their order', () => {
  const { listed, brief } = gathered(rows(600, 120, 45, 30, 1));
  assert.deepEqual([listed.map((r) => r.key), brief.map((r) => r.key)], [['app:0', 'app:1'], ['app:2', 'app:3', 'app:4']]);
});

test('59 seconds are under a minute, 60 are not', () => {
  assert.equal(BRIEF, 60);
  assert.deepEqual(parted(600, 60, 59, 59), [[600, 60], [59, 59]]);
  assert.deepEqual(parted(600, 60, 60), [[600, 60, 60], []]);
});

test('where every app is under a minute they are all listed', () => {
  assert.deepEqual(parted(59, 30), [[59, 30], []]);
  assert.deepEqual(parted(12), [[12], []]);
});
