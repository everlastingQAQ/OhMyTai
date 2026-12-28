// When the suggested categories are asked for (src/desktop/suggestions.ts):
// only when something they rest on has changed, one question at a time, and
// not over and over after a refusal.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Desktop } from '../src/desktop/host.ts';
import type { Names } from '../src/desktop/names.ts';
import { createSuggestions, suggestedApps } from '../src/desktop/suggestions.ts';

const tick = () => new Promise((done) => setImmediate(done));
const APP = { key: 'OMT-x1', name: 'A', category: 'Study', seconds: 60, row: true };

function rig() {
  const status = { phase: 'recording', storeGen: 1, settingsRev: 1, namesRev: 0, correctionsRev: 0 };
  const names = { counted: true };
  const asked: { answer(apps: unknown[]): void; refuse(): void }[] = [];
  const call = () => new Promise((ok, no) => asked.push({ answer: (apps) => ok({ apps }), refuse: () => no(new Error('no')) }));
  return { status, names, asked, offers: createSuggestions({ status, call } as unknown as Desktop, names as Names) };
}

test('asked once for what it rests on, and only once the list has its times', async () => {
  const { status, names, asked, offers } = rig();
  names.counted = false;
  offers.sync();
  assert.equal(asked.length, 0);
  names.counted = true;
  offers.sync();
  offers.sync();
  assert.equal(asked.length, 1);
  asked[0]!.answer([APP]);
  await tick();
  assert.deepEqual(offers.apps, [{ key: 'OMT-x1', category: 'Study', seconds: 60 }]);
  offers.sync();
  assert.equal(asked.length, 1, 'nothing changed');
  for (const moved of ['settingsRev', 'namesRev', 'storeGen', 'correctionsRev'] as const) {
    status[moved]++;
    offers.sync();
    asked.at(-1)!.answer([APP]);
    await tick();
  }
  assert.equal(asked.length, 5);
});

test('nothing is offered where nothing can be taken', async () => {
  const { status, asked, offers } = rig();
  offers.sync();
  asked[0]!.answer([APP]);
  await tick();
  status.phase = 'source_retry';
  assert.deepEqual(offers.apps, []);
  offers.sync();
  assert.equal(asked.length, 1);
});

test('a refusal offers nothing, and is tried again on the next visit', async () => {
  const { asked, offers } = rig();
  offers.sync();
  asked[0]!.refuse();
  await tick();
  offers.sync();
  assert.deepEqual([offers.apps, asked.length], [[], 1]);
  offers.leave();
  offers.sync();
  assert.equal(asked.length, 2);
});

test('an answer for a connection that is gone is dropped', async () => {
  const { asked, offers } = rig();
  offers.sync();
  offers.reset();
  asked[0]!.answer([APP]);
  await tick();
  assert.deepEqual(offers.apps, []);
});

test('an answer that does not add up is not taken', () => {
  for (const bad of [null, {}, { apps: [{ ...APP, key: '' }] }, { apps: [{ ...APP, seconds: -1 }] }]) assert.throws(() => suggestedApps(bad));
});
