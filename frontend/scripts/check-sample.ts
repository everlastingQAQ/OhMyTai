// Validate day files (V1 DaySnapshot or V2 dayview) against the frontend
// contract and list every aggregate that disagrees (the app refuses such a day
// at the first one). Both go through the app's own parser.
// Usage: npm run check-sample -- [--v2] <file.json | dir>...
// --v2: every file must be V2, as for a source that declares V2.
// A directory stands for its *.json files; each must end in YYYY-MM-DD.json and
// that date must equal Unified.Date. One that cannot be listed fails the run. A file argument is checked the same way
// when its name ends in a date.
// Output names files by position (#1, #2, ...) and shows only validated values
// and fixed diagnostics: never input text, raw exceptions or file paths.
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { diagnostic, parseShape, reconcile } from '../src/data/contract.ts';
import { isDate } from '../src/data/time.ts';

const all = process.argv.slice(2);
const requireV2 = all.includes('--v2');
const args = all.filter((a) => a !== '--v2');
if (!args.length) {
  console.error('usage: check-sample [--v2] <file.json | dir>...');
  process.exit(2);
}

const DATED = /(\d{4}-\d{2}-\d{2})\.json$/;
/** In argument order; a directory that cannot be listed keeps its position as `path: null`. */
const items: { path: string | null; named: boolean }[] = [];
let dirs = 0;
for (const a of args) {
  let dir = false;
  try { dir = statSync(a).isDirectory(); } catch { /* reported as unreadable below */ }
  if (!dir) { items.push({ path: a, named: DATED.test(a) }); continue; }
  dirs++;
  let names: string[];
  try { names = readdirSync(a); } catch { items.push({ path: null, named: false }); continue; }
  for (const f of names.filter((f) => f.endsWith('.json')).sort()) items.push({ path: join(a, f), named: true });
}

const n = { files: items.filter((x) => x.path !== null).length, unlisted: 0, accepted: 0, rejected: 0, v2: 0 };

let failed = false;
for (const [i, file] of items.entries()) {
  const id = `#${i + 1}`;
  if (file.path === null) { failed = true; n.unlisted++; console.log(`${id}: REJECTED cannot read directory`); continue; }
  const reject = (why: string) => { failed = true; n.rejected++; console.log(`${id}: REJECTED ${why}`); };
  const named = file.named ? DATED.exec(file.path)?.[1] ?? '' : null;
  if (named !== null && !isDate(named)) { reject('file name does not end in a date'); continue; }
  let text: string;
  try { text = readFileSync(file.path, 'utf8'); } catch { reject('cannot read file'); continue; }
  let raw: unknown;
  try { raw = JSON.parse(text); } catch { reject('not valid JSON'); continue; }
  try {
    // The contract validates the date itself; it is compared with the file name, else with what the file claims.
    type Claim = { Unified?: { Date?: unknown }; Snapshot?: { Unified?: { Date?: unknown } } } | null;
    const claimed = (raw as Claim)?.Unified?.Date ?? (raw as Claim)?.Snapshot?.Unified?.Date;
    const s = parseShape(raw, named ?? (typeof claimed === 'string' ? claimed : ''), { v2: requireV2 });
    const issues = reconcile(s);
    if (s.version === 2) n.v2++;
    const span = s.details.length ? (s.details.at(-1)!.end.t - s.details[0]!.start.t) / 3600 : 0;
    console.log(`${id}: ${s.date} total=${s.total}s timeline=${s.timeline.length} details=${s.details.length} ` +
      `ranking=${s.ranking.length} apps=${s.appsRanking.length} span=${span}h${s.zone ? ` v2 zone=${s.zone.length}` : ''}`);
    if (issues.length) { failed = true; n.rejected++; for (const x of issues) console.log(`  MISMATCH ${x}`); }
    else { n.accepted++; console.log('  reconciled'); }
  } catch (err) {
    reject(diagnostic(err));
  }
}
if (dirs) {
  console.log(`summary: files=${n.files} accepted=${n.accepted} rejected=${n.rejected} unreadableDirs=${n.unlisted}${n.v2 ? ` v2=${n.v2}` : ''}`);
}
process.exit(failed ? 1 : 0);
