// Which ground a site's icon lies on, told by its pixels.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { needsDark } from '../src/ui/ground.ts';

type Pixel = readonly [r: number, g: number, b: number, a: number];
const NONE: Pixel = [0, 0, 0, 0], WHITE: Pixel = [255, 255, 255, 255], DARK: Pixel = [20, 24, 32, 255], BLUE: Pixel = [26, 95, 208, 255];

/** A picture of so many pixels of each colour. */
const picture = (...parts: readonly (readonly [Pixel, number])[]) => new Uint8ClampedArray(parts.flatMap(([px, n]) => Array.from({ length: n }, () => px).flat()));

test('an icon nearly all light needs a dark ground', () => {
  assert.equal(needsDark(picture([WHITE, 60], [NONE, 40])), true, 'all white on nothing');
  assert.equal(needsDark(picture([WHITE, 95], [BLUE, 5], [NONE, 40])), true, 'white with a little colour');
  assert.equal(needsDark(picture([WHITE, 90], [BLUE, 10])), true, 'just enough of it light');
  assert.equal(needsDark(picture([[201, 209, 217, 255], 60], [NONE, 40])), true, 'a light grey');
  assert.equal(needsDark(picture([WHITE, 100])), true, 'an opaque all-white square');
});

test('every other icon keeps the light ground', () => {
  assert.equal(needsDark(picture([WHITE, 89], [BLUE, 11])), false, 'white with more colour');
  assert.equal(needsDark(picture([DARK, 60], [NONE, 40])), false, 'dark');
  assert.equal(needsDark(picture([WHITE, 50], [DARK, 50])), false, 'black and white');
  assert.equal(needsDark(picture([[255, 214, 120, 255], 60], [NONE, 40])), false, 'pale but coloured');
  assert.equal(needsDark(picture([[255, 192, 203, 255], 60], [NONE, 40])), false, 'pale pink');
  assert.equal(needsDark(picture([NONE, 100])), false, 'fully transparent');
  assert.equal(needsDark(picture([WHITE, 80], [DARK, 20])), false, 'an opaque white square with a dark mark');
});

test('a pixel counts as far as it is seen', () => {
  assert.equal(needsDark(picture([WHITE, 40], [[0, 0, 0, 8], 60])), true, 'a faint shadow does not count');
  assert.equal(needsDark(picture([DARK, 40], [[255, 255, 255, 8], 600])), false, 'nor does a faint glow');
});
