// Browser checks and screenshots of the pages, against the built dist/.
//   npm run build && npm run e2e -- --out <dir> [--part <names>] [--only <text>] [--jobs <n>] [--dist <dir>] [--samples <dir>]
// --part: only the checks of these files in scripts/e2e, e.g. days,spans; several runs may go on side by side.
// --only: just the checks whose name contains the text.
// --jobs: checks that run at the same time, each in its own browser context.
// --dist: serve another build (e.g. an older one, to show which checks it fails).
// --samples: directory of backend DaySnapshot files named <YYYY-MM-DD>.json.
// Needs a Chromium: CHROME_PATH, or the Playwright cache (~/.cache/ms-playwright).
import { run } from './e2e/lab.mjs';
import { opt } from './lab.mjs';

for (const part of opt('--part', 'pages,light,days,v2,spans,range,motion,zoom,sites,brief').split(',')) await import(`./e2e/${part}.mjs`);
await run();
