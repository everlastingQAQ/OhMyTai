// Local preview only: serves dist/ on 127.0.0.1. No data API, no writes.
//   npm start                      build, then serve on :5173
//   node scripts/serve.mjs --port 5180 --fixtures test/fixtures/days
// With --fixtures, open /?data=/fixtures/&now=2026-12-17T20:43
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { startServer } from './server.mjs';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const args = process.argv.slice(2);
const opt = (name, def) => { const i = args.indexOf(name); return i >= 0 ? args[i + 1] : def; };
const port = Number(opt('--port', process.env.PORT ?? 5173));
const fixtures = opt('--fixtures', null);
const mounts = [...(fixtures ? [['/fixtures/', fixtures]] : []), ['/', join(root, 'dist')]];
await startServer(port, mounts);
console.log(`http://127.0.0.1:${port}/          not connected`);
console.log(`http://127.0.0.1:${port}/?demo     synthetic sample`);
