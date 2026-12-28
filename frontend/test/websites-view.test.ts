import assert from 'node:assert/strict';
import { test } from 'node:test';
import { typedSite } from '../src/desktop/websites-view.ts';

test('a name typed in another script is turned into the one the browser uses', () => {
  assert.equal(typedSite(' 例子.测试 '), 'xn--fsqu00a.xn--0zwm56d');
  assert.equal(typedSite('https://Bücher.example/path?q=1'), 'xn--bcher-kva.example');
  assert.equal(typedSite('münchen.de:8080'), 'xn--mnchen-3ya.de');
  // Anything else is the background's to read, as it was typed.
  for (const as of ['example.com', 'https://www.example.com/a', 'two words', 'localhost']) assert.equal(typedSite(as), as);
});
