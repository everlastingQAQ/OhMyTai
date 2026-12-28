// Bootstrap for the static page. Without parameters no data source is
// connected. Preview and test modes:
//   ?demo                 synthetic sample data (labelled as such)
//   ?data=<same-origin dir> DaySnapshot files named <YYYY-MM-DD>.json
//   &now=YYYY-MM-DDTHH:MM  frozen viewing time (demo/data only)
//   &first=YYYY-MM-DD      earliest date the page offers or reads (UI limit only;
//                          what may be read is up to the source)
//   &delay=<ms>            artificial latency (demo only)
//   &days=<n>              how many days the V1 demo reaches back (default 14)
//   &v=2                   V2 days: ?demo becomes a dynamic V2 host (today and a
//                          zone rule marker from the source); ?data requires
//                          every file to be V2 (a missing one is an error).
//                          Without it, ?data reads V1 and V2 files alike.
//   &zone=<IANA zone>      zone of the V2 demo host (default Asia/Shanghai);
//                          &now is then read in that zone, not the viewer's.
//   &look=<style>          when it is light and in which colours (ui/light.ts),
//                          for example night.222-100.350-80
//   &lang=en               the English interface
// The desktop has its own entry (desktop/main.ts).

import { setLanguage } from './i18n/lang.ts';
import { startPage } from './page.ts';
import { demoSource } from './demo/synthetic.ts';
import { demoSourceV2, knownZone, zoneTime } from './demo/v2.ts';
import { staticFileSource, type DaySource } from './data/source.ts';
import { isDate } from './data/time.ts';
import { scrollByKeys } from './ui/dom.ts';
import { follow, readStyle } from './ui/light.ts';
import { goByKeys } from './ui/trail.ts';

const q = new URLSearchParams(location.search);
let source: DaySource | null = null;
let clock: (() => number) | undefined;

const v2 = q.get('v') === '2';
const zoneParam = q.get('zone');
const zone = zoneParam && knownZone(zoneParam) ? zoneParam : 'Asia/Shanghai';
const now = q.get('now');
const wall = now && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(:\d{2})?$/.test(now) ? now : null;
const frozen = wall === null ? NaN : v2 && q.has('demo') ? zoneTime(zone, wall.length === 16 ? `${wall}:00` : wall) : new Date(wall).getTime();
if ((q.has('demo') || q.has('data')) && Number.isFinite(frozen)) clock = () => frozen;

const firstParam = q.get('first');
const first = firstParam && isDate(firstParam) ? firstParam : undefined;
if (q.has('demo')) {
  const delay = Math.min(Math.max(Number(q.get('delay')) || 0, 0), 10000);
  source = v2 ? demoSourceV2(clock ?? (() => Date.now()), zone, delay, first) : demoSource(clock ?? (() => Date.now()), delay, first, Math.min(Math.max(Number(q.get('days')) || 14, 1), 2000));
} else if (q.get('data')) {
  try {
    source = staticFileSource(q.get('data')!, location.href, first, v2);
  } catch (err) {
    console.warn('OhMyTai:', err);
  }
}

setLanguage(q.get('lang'));
// The page's own title is written in Chinese.
if (q.get('lang') === 'en') document.title = 'OhMyTai · Today';
const root = document.getElementById('root')!;
scrollByKeys(root);
goByKeys();
follow(readStyle(q.get('look')), clock, v2 && q.has('demo') ? zone : undefined);
startPage(root, { source, ...(clock ? { clock } : {}) });
