// Draws the two pictures in src/sky/, which styles.css lays behind the top of every page:
//   node scripts/sky.mjs
// clouds.webp is only a mask, so the clouds take the colour of the hour; stars.svg shows at night.
// Both come out the same every time. Needs a Chromium, like the browser checks.
import { writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { launch } from './lab.mjs';

const out = join(import.meta.dirname, '..', 'src', 'sky');

/** Long thin veils, twice as large on the page as here; the left edge continues the right one. */
const W = 800, H = 210;
const veils = `<svg xmlns="http://www.w3.org/2000/svg" width="${2 * W}" height="${2 * H}"><filter id="c" x="0" y="0" width="100%" height="100%">
  <feTurbulence type="fractalNoise" baseFrequency=".0022 .017" numOctaves="4" seed="23" stitchTiles="stitch"/>
  <feColorMatrix values="0 0 0 0 1 0 0 0 0 1 0 0 0 0 1 3.4 0 0 0 -1.62"/></filter><rect width="100%" height="100%" filter="url(#c)"/></svg>`;

const browser = await launch(), page = await browser.newPage();
const webp = await page.evaluate(async ({ veils, W, H }) => {
  const img = new Image();
  img.src = `data:image/svg+xml,${encodeURIComponent(veils)}`;
  await img.decode();
  const c = Object.assign(document.createElement('canvas'), { width: W, height: H }), g = c.getContext('2d');
  g.imageSmoothingQuality = 'high';
  g.drawImage(img, 0, 0, W, H);
  // 32 shades are more than the eye can part in something this thin, and make the file half as large.
  const d = g.getImageData(0, 0, W, H);
  for (let i = 0; i < d.data.length; i += 4) {
    const a = Math.min(255, Math.round(d.data[i + 3] / 8) * 8);
    d.data.set(a ? [255, 255, 255, a] : [0, 0, 0, 0], i);
  }
  g.putImageData(d, 0, 0);
  return c.toDataURL('image/webp', 0.6).split(',')[1];
}, { veils, W, H });
await browser.close();
writeFileSync(join(out, 'clouds.webp'), Buffer.from(webp, 'base64'));

/** Mulberry32: the same stars every time. */
let seed = 7;
const random = () => {
  seed = (seed + 0x6d2b79f5) | 0;
  let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
  t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
};
const n = (v, digits) => String(Number(v.toFixed(digits))).replace(/^0\./, '.');
// More of them high up; one in twelve is bright, some are a little blue.
const stars = Array.from({ length: 120 }, () => {
  const bright = random() < 0.08, r = bright ? 1 + random() * 0.45 : 0.42 + random() * 0.45;
  const x = random() * 1600, y = random() ** 1.2 * 460, blue = random() < 0.3;
  return `<circle cx="${n(x, 0)}" cy="${n(y, 0)}" r="${n(r, 2)}"${blue ? ' fill="#dfe8ff"' : ''} opacity="${n(bright ? 0.85 : 0.25 + random() * 0.45, 2)}"/>`;
});
writeFileSync(join(out, 'stars.svg'), `<svg xmlns="http://www.w3.org/2000/svg" width="1600" height="460" fill="#fff">${stars.join('')}</svg>\n`);
