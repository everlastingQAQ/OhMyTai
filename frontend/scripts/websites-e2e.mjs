// Website statistics end to end on Linux: a real Chromium with the unpacked
// extension as OhMyTai writes it, the helper's Linux build started by the
// browser over Native Messaging, and the development bridge with the real
// background, probe and Store. The foreground is what X says has the focus.
//
// Needs an X server with a window manager in DISPLAY and xdotool (XDOTOOL).
// Headless Chromium does not move window focus, so this cannot run headless.
//
//   (cd desktop && go build -tags devbridge -o /tmp/devbridge ./cmd/devbridge)
//   (cd desktop && go build -o /tmp/browserhost ./cmd/browserhost)
//   node scripts/websites-e2e.mjs --bridge /tmp/devbridge --helper /tmp/browserhost --out /tmp/out
import { execFile, spawn } from 'node:child_process';
import { createServer } from 'node:http';
import { existsSync, mkdirSync, readFileSync, readdirSync, readlinkSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { homedir } from 'node:os';
import { join, basename } from 'node:path';
import { parseArgs, promisify } from 'node:util';
import { crc32, deflateSync } from 'node:zlib';
import { chromium } from 'playwright-core';
import { guideChecks } from './websites-guide.mjs';

const { values: opt } = parseArgs({ options: { bridge: { type: 'string' }, helper: { type: 'string' }, out: { type: 'string' }, port: { type: 'string', default: '5391' }, dist: { type: 'string' } } });
if (!opt.bridge || !opt.helper || !opt.out || !process.env.DISPLAY) throw new Error('need --bridge, --helper, --out and DISPLAY');
// The data directory has a space and another script in its name, as a user name may.
const out = opt.out, data = join(out, 'data 数据'), profile = join(out, 'chrome'), base = `http://127.0.0.1:${opt.port}`;
const xdotool = process.env.XDOTOOL || 'xdotool';
/** CHROME_PATH, or the newest Chromium in the Playwright cache. */
function browserPath() {
  const cache = join(process.env.PLAYWRIGHT_BROWSERS_PATH ?? join(homedir(), '.cache', 'ms-playwright'));
  const dir = readdirSync(cache).filter((d) => /^chromium-\d+$/.test(d)).sort().pop();
  return join(cache, dir, 'chrome-linux64', 'chrome');
}
const chrome = process.env.CHROME_PATH || browserPath();
rmSync(out, { recursive: true, force: true });
mkdirSync(data, { recursive: true, mode: 0o700 });
mkdirSync(join(profile, 'Default'), { recursive: true });
// Unpacked extensions work only while developer mode is on.
writeFileSync(join(profile, 'Default', 'Preferences'), JSON.stringify({ extensions: { ui: { developer_mode: true } } }));

const run = promisify(execFile);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const results = [];
const check = (name, ok, detail = '') => { results.push({ name, ok, detail }); console.log(`${ok ? 'ok  ' : 'FAIL'} ${name}${detail ? `  (${detail})` : ''}`); };
async function until(what, test, ms = 15000) {
  const end = Date.now() + ms;
  for (;;) {
    let v; try { v = await test(); } catch { v = false; }
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${what}`);
    await sleep(100);
  }
}

// ---------- the sites ----------
// Some have an icon of their own, drawn here: a colour in a shape on nothing,
// some of them dark, one white. linked.test has none.
const SHAPES = { square: (x, y) => Math.max(Math.abs(x), Math.abs(y)) < 13, disc: (x, y) => x * x + y * y < 196,
  ring: (x, y) => x * x + y * y < 225 && x * x + y * y > 49, diamond: (x, y) => Math.abs(x) + Math.abs(y) < 15 };
const ICONS = { 'alpha.test': [232, 115, 26, 'square'], 'beta.test': [17, 20, 24, 'disc'], 'gamma.test': [255, 255, 255, 'ring'], 'delta.test': [20, 28, 60, 'diamond'],
  'hidden.test': [200, 0, 0, 'square'], 'private.test': [0, 150, 0, 'square'], 'second.test': [150, 0, 150, 'square'] };
function drawn([r, g, b, shape]) {
  const side = 32, row = 1 + side * 4, raw = Buffer.alloc(side * row);
  for (let y = 0; y < side; y++) for (let x = 0; x < side; x++) if (SHAPES[shape](x - 15.5, y - 15.5)) raw.set([r, g, b, 255], y * row + 1 + x * 4);
  const chunk = (type, held) => {
    const body = Buffer.concat([Buffer.from(type), held]), whole = Buffer.alloc(body.length + 8);
    whole.writeUInt32BE(held.length);
    body.copy(whole, 4);
    whole.writeUInt32BE(crc32(body), body.length + 4);
    return whole;
  };
  const head = Buffer.alloc(13);
  head.writeUInt32BE(side, 0);
  head.writeUInt32BE(side, 4);
  head.set([8, 6], 8);
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk('IHDR', head), chunk('IDAT', deflateSync(raw)), chunk('IEND', Buffer.alloc(0))]);
}
/** Every request a site got: its name and the path. */
const requests = [];
const sites = createServer((req, res) => {
  const host = req.headers.host.split(':')[0].toLowerCase().replace(/^www\./, ''), icon = ICONS[host];
  requests.push([host, req.url]);
  if (req.url === '/icon.png' && icon) { res.writeHead(200, { 'content-type': 'image/png' }); res.end(drawn(icon)); return; }
  if (req.url === '/icon.png' || req.url === '/favicon.ico') { res.writeHead(404); res.end(); return; }
  res.writeHead(200, { 'content-type': 'text/html; charset=utf-8' });
  res.end(`<title>SECRET-TITLE of ${req.headers.host}</title>${icon ? '<link rel="icon" href="/icon.png">' : ''}<a id="on" href="http://linked.test:${sites.address().port}/SECRET-linked?token=SECRET-token">on</a>`);
});
await new Promise((r) => sites.listen(0, '127.0.0.1', r));
const url = (host, path = '/SECRET-path/deeper?token=SECRET-token#SECRET-fragment') => `http://SECRET-user:SECRET-password@${host}:${sites.address().port}${path}`;

// ---------- OhMyTai ----------
let bridge = null, bridgeLog = '';
async function startBridge() {
  const args = ['-data', data, '-addr', `127.0.0.1:${opt.port}`, '-dist', opt.dist || 'dist', '-seed-consent-days', '1', '-web-helper', opt.helper, '-chrome-profile', profile];
  bridge = spawn(opt.bridge, args, { stdio: ['ignore', 'pipe', 'pipe'] });
  for (const s of [bridge.stdout, bridge.stderr]) s.on('data', (b) => { bridgeLog += b; });
  bridge.once('exit', (code, signal) => { if (code !== 0) console.log(`     the bridge ended: code=${code} signal=${signal}`); });
  await until('the bridge', async () => (await (await fetch(`${base}/bridge/status`)).json()).phase === 'recording');
}
async function stopBridge() {
  const old = bridge; // the next one is not for this timer to end
  const gone = new Promise((r) => old.once('exit', r));
  await fetch(`${base}/bridge/exit`, { method: 'POST' }).catch(() => {});
  const late = setTimeout(() => old.kill('SIGKILL'), 8000);
  await gone;
  clearTimeout(late);
}
const post = async (path, body) => (await fetch(base + path, { method: 'POST', body: JSON.stringify(body) })).json();
async function call(method, params = {}) {
  const c = await (await fetch(`${base}/bridge/conn`)).json();
  const r = await post('/bridge/call', { ref: { epoch: c.epoch, generation: c.generation }, method, params });
  if (r.error) throw new Error(`${method}: ${r.error.code}`);
  return r.result;
}
const websites = () => call('websites.get');
const connected = async () => (await websites()).browsers.find((b) => b.id === 'chrome').connected;
const today = () => new Date(Date.now() + 8 * 3600e3).toISOString().slice(0, 10);
async function timeline() {
  const zone = await call('zone.get');
  const r = await call('day.read', { date: today(), zoneRev: zone.zoneRev });
  return (r.day.Snapshot.Unified.Timeline ?? []).map((v) => ({ from: Date.parse(v.Start) / 1000, to: Date.parse(v.End) / 1000, app: v.App, site: v.Domain }));
}

// ---------- the foreground: what X says has the focus ----------
let editor = false, told = '', looking = true;
async function focusLoop() {
  while (looking) {
    let front = { executable: '' };
    if (editor) front = { executable: 'editor.exe', pid: 1, hwnd: 1 };
    else {
      try {
        const id = (await run(xdotool, ['getactivewindow'])).stdout.trim();
        const pid = Number((await run(xdotool, ['getwindowpid', id])).stdout.trim());
        if (basename(readlinkSync(`/proc/${pid}/exe`)) === 'chrome') front = { executable: 'chrome.exe', pid, hwnd: Number(id) };
      } catch { /* nothing has the focus */ }
    }
    const next = JSON.stringify(front);
    if (next !== told) { try { await post('/bridge/front', front); told = next; } catch { told = ''; } }
    await sleep(100);
  }
}
const activeWindow = async () => (await run(xdotool, ['getactivewindow'])).stdout.trim();
const activate = (id) => run(xdotool, ['windowactivate', '--sync', id]);

// ---------- the browser ----------
let ctx = null;
const chromeArgs = () => ['--host-resolver-rules=MAP *.test 127.0.0.1', '--no-proxy-server', '--no-first-run', '--no-default-browser-check'];
async function startChrome() {
  ctx = await chromium.launchPersistentContext(profile, {
    executablePath: chrome, headless: false, viewport: null, ignoreDefaultArgs: ['--disable-extensions', '--enable-automation'],
    args: ['--enable-unsafe-extension-debugging', ...chromeArgs()],
  });
}
/**
 * What "load unpacked" does, into this profile only. The button's extension is
 * kept over a restart of the browser; one loaded this way is not, so it is loaded
 * again after one.
 */
async function loadExtension() {
  const session = await ctx.browser().newBrowserCDPSession();
  await session.send('Extensions.loadUnpacked', { path: join(data, 'browser', 'extension') });
}
const worker = () => until('the extension', async () => ctx.serviceWorkers()[0] ?? await ctx.waitForEvent('serviceworker', { timeout: 1000 }));
/** Another start of the same browser, which hands over to the running one. */
const open = (...args) => { spawn(chrome, ['--no-sandbox', `--user-data-dir=${profile}`, ...chromeArgs(), ...args], { stdio: 'ignore', detached: true }).unref(); return sleep(2500); };
const helpers = () => readdirSync('/proc').filter((p) => /^\d+$/.test(p)).filter((p) => { try { return basename(readlinkSync(`/proc/${p}/exe`)).startsWith('browserhost-'); } catch { return false; } }).map(Number);

// ---------- what each stretch is to be ----------
const steps = [];
/** Does `act`, lets the stretch last, and notes what the record is to say of it. */
async function step(name, want, act, seconds = 4) {
  const at = Date.now() / 1000;
  await act();
  const from = Date.now() / 1000;
  await sleep(seconds * 1000);
  steps.push({ name, want, at, from, to: Date.now() / 1000 });
  console.log(`     … ${name}`);
}
const site = (name) => ({ app: 'Browser', site: name });
const noSite = { app: 'Browser', site: '' };

let failed = null;
try {
  await startBridge();
  check('off at first, and nothing is put anywhere', !(await websites()).enabled && !existsSync(join(data, 'browser')) && !existsSync(join(profile, 'NativeMessagingHosts')));
  focusLoop();
  await call('websites.update', { enabled: true });
  const manifest = JSON.parse(readFileSync(join(profile, 'NativeMessagingHosts', 'ohmytai.sites.json'), 'utf8'));
  await startChrome();
  // The extension goes in by way of the dialog that says how.
  await guideChecks({ executablePath: chrome, base, out, check, until, call, connect: loadExtension, registration: join(profile, 'NativeMessagingHosts', 'ohmytai.sites.json') });
  const sw = await worker();
  const id = new URL(sw.url()).host;
  check('the extension has the ID the registration allows', manifest.allowed_origins.length === 1 && manifest.allowed_origins[0] === `chrome-extension://${id}/`, id);
  await until('connected', connected);
  check('connected', true);

  const page = ctx.pages()[0];
  const cdp = await ctx.newCDPSession(page);
  await step('a page', site('alpha.test'), () => page.goto(url('www.Alpha.test')), 5);
  const w1 = await activeWindow();
  let tab;
  await step('a new tab', site('beta.test'), async () => { tab = await ctx.newPage(); await tab.goto(url('beta.test')); });
  await step('back to the first tab', site('alpha.test'), () => page.bringToFront());
  await step('a link', site('linked.test'), () => page.click('#on'));
  await step('a page with no site', noSite, () => page.goto('chrome://version'));
  await step('an address', noSite, () => page.goto(`http://127.0.0.1:${sites.address().port}/SECRET-local`));
  await step('a local name', noSite, () => page.goto(`http://localhost:${sites.address().port}/SECRET-localhost`));
  await step('a site again', site('alpha.test'), () => page.goto(url('alpha.test')));

  let w2;
  await step('a new window', site('gamma.test'), async () => {
    await cdp.send('Target.createTarget', { url: url('gamma.test'), newWindow: true });
    await sleep(800);
    w2 = await activeWindow();
  });
  await step('the first window again', site('alpha.test'), () => activate(w1));
  await step('the second again', site('gamma.test'), () => activate(w2));
  await step('another program in front', { app: 'Editor', site: '' }, async () => { editor = true; });
  await step('and the browser again', site('gamma.test'), async () => { editor = false; });

  let secret;
  await step('a private window', noSite, async () => { await open('--incognito', url('private.test')); secret = await activeWindow(); });
  await step('out of the private window', site('alpha.test'), () => activate(w1));
  await step('into it again', noSite, () => activate(secret));

  let second;
  await step('a second profile, without the extension', noSite, async () => { await open('--profile-directory=Profile 2', url('second.test')); second = await activeWindow(); });
  await step('the first profile again', site('alpha.test'), () => activate(w1));
  await step('the second again', noSite, () => activate(second));
  await activate(w1);
  // Closed as a person closes them; killing a window would take the browser.
  for (const w of [secret, second]) {
    await activate(w);
    await run(xdotool, ['key', '--clearmodifiers', 'ctrl+shift+w']);
    await sleep(1000);
  }
  await activate(w1);
  await page.bringToFront();
  await sleep(1500);

  // ---------- things that go wrong ----------
  const before = helpers();
  check('one helper for the one profile with the extension', before.length === 1, `${before.length}`);
  for (const pid of before) process.kill(pid, 'SIGKILL');
  await until('the helper again', () => helpers().some((p) => !before.includes(p)), 10000);
  await until('connected again', connected);
  check('helper killed: the extension starts another', true);
  await step('after the helper was killed', site('alpha.test'), () => sleep(500));

  const kept = helpers();
  // The last second or so before a stop is not recorded: the step is to end
  // well before it.
  await sleep(2000);
  await stopBridge();
  await sleep(1500);
  check('OhMyTai gone: the helper waits and does not start it', helpers().length === 1 && helpers()[0] === kept[0]);
  told = '';
  await startBridge();
  await until('connected after the restart', connected);
  check('OhMyTai restarted: the same helper connects', helpers()[0] === kept[0]);
  await step('after OhMyTai restarted', site('alpha.test'), () => sleep(500));

  // The service worker may be stopped by the browser: the next event starts it.
  const target = (await cdp.send('Target.getTargets')).targetInfos.find((t) => t.type === 'service_worker' && t.url.includes(id));
  if (target) await cdp.send('Target.closeTarget', { targetId: target.targetId });
  await sleep(1500);
  await step('after the service worker stopped', site('beta.test'), () => page.goto(url('beta.test')), 5);
  await until('connected after the worker stopped', connected);

  await ctx.close();
  await until('the helper gone with the browser', () => helpers().length === 0, 10000);
  await sleep(500);
  check('browser closed: the helper ends and nothing is said to be connected', !(await connected()));
  await startChrome();
  await loadExtension(); // simulated: the browser keeps the button's one itself
  await until('connected after the browser restarted', connected);
  const again = ctx.pages()[0];
  await step('after the browser restarted', site('gamma.test'), () => again.goto(url('gamma.test')), 5);

  // ---------- a site left out ----------
  await call('websites.update', { omit: 'https://www.hidden.test/some/page' });
  check('a site is left out by its name', JSON.stringify((await websites()).omit) === '["hidden.test"]');
  await step('a site left out', noSite, () => again.goto(url('hidden.test')));
  await step('and what is under it', noSite, () => again.goto(url('deep.hidden.test')));
  await step('others still are recorded', site('alpha.test'), () => again.goto(url('alpha.test')));

  // ---------- off and on ----------
  await call('websites.update', { enabled: false });
  check('switched off: the registration is gone', !existsSync(join(profile, 'NativeMessagingHosts', 'ohmytai.sites.json')));
  await until('the helper ended', () => helpers().length === 0, 5000);
  check('switched off: the helper ends', true);
  const offIcons = Object.keys((await call('websites.icons', { sites: ['alpha.test'] })).icons);
  check('switched off: the icons stay with the history', offIcons.join() === 'alpha.test', offIcons.join(' '));
  await step('switched off', noSite, () => again.goto(url('beta.test')), 5);
  await call('websites.update', { enabled: true });
  await again.goto(url('gamma.test'));
  await until('connected after switching on again', async () => { await again.bringToFront(); await again.goto(url('gamma.test')); return connected(); }, 70000);
  await step('switched on again', site('delta.test'), () => again.goto(url('delta.test')), 5);

  // Someone else's registration of our name is left alone.
  await call('websites.update', { enabled: false });
  writeFileSync(join(profile, 'NativeMessagingHosts', 'ohmytai.sites.json'), '{"name":"ohmytai.sites","path":"/usr/bin/other"}');
  await call('websites.update', { enabled: true });
  const taken = (await websites()).browsers.find((b) => b.id === 'chrome').taken === true;
  await call('websites.update', { enabled: false });
  check('another program\'s registration is neither written over nor removed', taken && readFileSync(join(profile, 'NativeMessagingHosts', 'ohmytai.sites.json'), 'utf8').includes('/usr/bin/other'));
  rmSync(join(profile, 'NativeMessagingHosts', 'ohmytai.sites.json'));
  await call('websites.update', { enabled: true });

  // ---------- an update of OhMyTai brings new files of the extension ----------
  const manifestPath = join(data, 'browser', 'extension', 'manifest.json'), shipped = readFileSync(manifestPath, 'utf8');
  await ctx.close();
  writeFileSync(manifestPath, shipped.replace(/"version": "[^"]+"/, '"version": "0.9.0"'));
  // The browser runs the older files while OhMyTai is not there.
  await stopBridge();
  await startChrome();
  await loadExtension();
  let loaded = await (await worker()).evaluate(() => chrome.runtime.getManifest().version);
  check('the older extension is loaded', loaded === '0.9.0', loaded);
  let starts = 0;
  ctx.on('serviceworker', () => starts++);
  told = '';
  await startBridge(); // writes the files of this build
  const current = JSON.parse(shipped).version;
  loaded = await until('the extension reloaded', async () => { const v = await ctx.serviceWorkers().at(-1)?.evaluate(() => chrome.runtime.getManifest().version); return v === current && v; }, 40000);
  await until('connected after the reload', connected, 40000);
  await sleep(5000);
  check('newer files: the extension reloads itself once', loaded === current && starts <= 1, `version ${loaded}, ${starts} restarts`);

  // Let the last seconds reach the database.
  looking = false;
  await sleep(300);
  await post('/bridge/front', { executable: '' }); // nothing more is counted from here on
  await sleep(17000);
  const line = await timeline();
  writeFileSync(join(out, 'timeline.json'), JSON.stringify({ steps, line }, null, 1));

  for (const s of steps) {
    // Whole seconds that began a moment after the change and ended before the next.
    const first = Math.ceil(s.from + 1.5), last = Math.floor(s.to - 0.5);
    const seen = [];
    for (let t = first; t < last; t++) {
      const v = line.find((x) => x.from <= t && t < x.to);
      seen.push(v ? `${v.app}/${v.site}` : 'nothing');
    }
    const want = `${s.want.app}/${s.want.site}`;
    check(`${s.name}: ${want}`, seen.length > 0 && seen.every((x) => x === want), seen.every((x) => x === want) ? `${seen.length} s` : [...new Set(seen)].join(', '));
  }
  // A change of site shows within about a second.
  const late = steps.filter((s) => s.want.site).map((s) => {
    const v = line.find((x) => x.site === s.want.site && x.to > s.at);
    return v ? v.from - s.at : Infinity;
  });
  check('a new site starts its own piece within two seconds', Math.max(...late) <= 2, `at most ${Math.max(...late).toFixed(1)} s`);
  const names = [...new Set(line.map((v) => v.site).filter(Boolean))].sort();
  check('only the sites that were in front were recorded', names.every((n) => ['alpha.test', 'beta.test', 'linked.test', 'gamma.test', 'delta.test'].includes(n)), names.join(' '));

  // ---------- the sites' own icons ----------
  const shelf = join(data, 'siteicons');
  const stored = () => (existsSync(shelf) ? readdirSync(shelf).sort() : []);
  const icons = async () => (await call('websites.icons', { sites: [...Object.keys(ICONS), 'linked.test'] })).icons;
  let had = await icons();
  check('the icons of the sites that were in front are kept, and of no others', Object.keys(had).sort().join() === 'alpha.test,beta.test,delta.test,gamma.test', Object.keys(had).sort().join(' '));
  check('one PNG each, under a name that does not say the site', stored().length === 4 && stored().every((n) => /^s[0-9a-f]{16}-[0-9a-f]{32}\.png$/.test(n)), stored().join(' '));
  const times = (host, test) => requests.filter(([h, path]) => h === host && test(path)).length;
  const fetched = Object.keys(ICONS).map((h) => [h, times(h, (path) => path === '/icon.png'), times(h, (path) => path.startsWith('/SECRET'))]);
  check('no site was asked for its icon more often than for a page', fetched.every(([, icon, pages]) => icon <= pages), fetched.map((f) => f.join(' ')).join(', '));

  // ---------- what the pages say of a browser with sites ----------
  const spent = line.filter((v) => v.app === 'Browser').reduce((n, v) => n + v.to - v.from, 0);
  const withSite = line.filter((v) => v.app === 'Browser' && v.site).reduce((n, v) => n + v.to - v.from, 0);
  const patch = async (change) => call('settings.update', { rev: (await call('settings.get')).rev, patch: change });
  const reader = await chromium.launch({ executablePath: chrome });
  try {
    const ui = await reader.newPage({ viewport: { width: 1100, height: 900 } }), errors = [];
    ui.on('pageerror', (e) => errors.push(e.message));
    const total = () => ui.locator('#total [data-s]').getAttribute('data-s').then(Number);
    /** The total once it is `want`, or what it stayed at. */
    const shows = (want) => until('a total', async () => (await total()) === want, 8000).then(() => want, () => total());
    const tab = (id) => ui.locator(`.tabs [data-cat="${id}"]`);
    const OWN = 'k0000000a';
    // A change of names, the way an offered category is taken; it can be undone.
    const names = async (change) => call('names.update', { rev: (await call('settings.get')).rev, namesRev: (await call('names.read', { count: false })).namesRev, patch: change });
    // Names go by what the records call an app, not by its program.
    const keyOf = async (name) => (await call('names.read', { count: false })).apps.find((a) => a.name === name).key;
    let offered = 0;
    // As said, which is to whole minutes: "1小时2分", "3分", "40秒" or "—".
    const seconds = (text) => [...text.matchAll(/(\d+)\s*(小时|分|秒)/g)].reduce((n, [, v, u]) => n + Number(v) * { 小时: 3600, 分: 60, 秒: 1 }[u], 0);
    /** The overview with the browser's row open. */
    const opened = async (by) => {
      await ui.goto(`${base}/desktop.html`);
      await ui.click(`[data-by="${by}"]`);
      const row = ui.locator('section.rank button.row[data-sites="app:Browser"]');
      await row.waitFor();
      if ((await row.getAttribute('aria-expanded')) !== 'true') await row.click();
      return row;
    };
    const siteRow = (name) => ui.locator(`section.rank [data-fk="site:app:Browser:site:${name}"]`);
    for (const [when, change, cat, word] of [
      ['in no category', () => patch({ categories: { keys: ['chrome.exe'], category: 'Uncategorized' } }), 'Uncategorized', '未分类'],
      ['in one’s own', () => patch({ category: { action: 'add', id: OWN, name: '查资料', colour: 'indigo', apps: ['chrome.exe'], at: 4 } }), OWN, '查资料'],
      ['moved to another', () => patch({ categories: { keys: ['chrome.exe'], category: 'Study' } }), 'Study', '学习'],
      ['given one as an offer is taken', async () => { offered = (await names({ categorize: { keys: [await keyOf('Browser')], category: 'Entertainment' } })).undo; }, 'Entertainment', '娱乐'],
      ['with that undone', () => names({ undo: offered }), 'Study', '学习'],
    ]) {
      await change();
      await ui.goto(`${base}/desktop.html`);
      for (const by of ['day', 'week']) { // a day is read as it is, a week as sums
        await ui.click(`[data-by="${by}"]`);
        await tab(cat).click();
        const n = await shows(spent);
        check(`browser ${when}: ${by}, ${word} holds all of the browser`, n === spent, `${n} of ${spent} s, ${withSite} with a site`);
        check(`browser ${when}: ${by}, nothing is under 其他`, (await tab('Other').count()) === 0);
        await tab('').click();
      }
      await ui.click('[data-by="day"]');
      const rows = await ui.locator('section.line li .it').evaluateAll((all) => all.map((b) => `${b.querySelector('.name').textContent} ${b.dataset.tip}`));
      check(`browser ${when}: 时间轴 keeps the browser whole`, rows.length === 1 && rows[0].startsWith('Browser') && !rows.join().includes('.test'), `${rows.length} rows`);
      // The browser is one row of the ranking; its sites are under it, and the
      // rest of its time leads to its own page.
      const browser = ui.locator('section.rank button.row[data-sites="app:Browser"]');
      if ((await browser.getAttribute('aria-expanded')) !== 'true') await browser.click();
      const under = ui.locator('section.rank .sites');
      const parts = await under.locator('.row').evaluateAll((all) => all.map((b) => [b.dataset.app.replace(/^.*:/, ''), b.querySelector('.len').textContent]));
      const whole = seconds(await browser.locator('.len').textContent()), sum = parts.reduce((n, [, said]) => n + seconds(said), 0);
      check(`browser ${when}: one row, its sites and 其他 under it add up to it`, parts.length > 1 && parts.at(-1)[0] === 'Browser' && Math.abs(whole - spent) <= 30 && Math.abs(sum - whole) <= 30,
        `${parts.map((p) => p.join(' ')).join(', ')}; ${sum} and ${whole} of ${spent} s`);
      if (when === 'in no category') await ui.screenshot({ path: join(out, 'sites-open.png') });
      await under.locator('[data-fk="other:app:Browser"]').click();
      for (const by of ['day', 'week']) {
        await ui.click(`[data-by="${by}"]`);
        const n = await shows(spent);
        check(`browser ${when}: its page holds all of it (${by})`, n === spent, `${n} of ${spent} s`);
      }
      await ui.click('[data-by="day"]');
      const said = await ui.locator('.self').innerText(), visits = await ui.locator('section.uses li').count();
      check(`browser ${when}: its page names the category and lists one visit`, said.includes(word) && visits === 1, `${visits} visits`);
      await opened('day');
      await siteRow('alpha.test').click();
      const head = await ui.locator('.self').innerText();
      check(`browser ${when}: a site under it is in the same category`, head.includes('alpha.test') && head.includes(word), head.replace(/\s+/g, ' '));
    }
    const appsSay = async (name) => (await call('day.read', { date: today(), zoneRev: (await call('zone.get')).zoneRev })).day.Snapshot.AppsRanking.find((r) => r.Name === name).Seconds;
    check('the list of apps counts the same', (await appsSay('Browser')) === spent);
    await ui.screenshot({ path: join(out, 'browser-page.png') });

    // ---------- time corrected on 时间轴, and the sites under the browser ----------
    {
      const long = (v) => v.to - v.from, fits = (app, site) => line.filter((v) => v.app === app && !!v.site === site && long(v) >= 3 && Number.isInteger(v.from) && Number.isInteger(v.to));
      const [gone, given] = fits('Browser', true), [back] = fits('Editor', false);
      const made = [];
      for (const [v, app] of [[gone, ''], [given, await keyOf('Editor')], [back, await keyOf('Browser')]]) {
        const { rev } = await call('corrections.read');
        made.push((await call('corrections.update', { rev, add: { start: v.from, end: v.to, ...(app ? { app } : {}) } })).id);
      }
      const whole = spent - long(gone) - long(given) + long(back);
      const want = {};
      for (const v of line) if (v.app === 'Browser' && v.site) want[v.site] = (want[v.site] ?? 0) + long(v);
      for (const v of [gone, given]) want[v.site] -= long(v);
      const left = Object.keys(want).filter((n) => want[n] > 0).sort();
      check('corrected: the browser loses what was taken from it and gains what was given', (await appsSay('Browser')) === whole, `${spent} − ${long(gone)} − ${long(given)} + ${long(back)} = ${whole} s`);
      for (const by of ['day', 'week']) {
        await opened(by);
        const under = ui.locator('section.rank .sites .row');
        const listed = (await under.evaluateAll((all) => all.map((b) => b.dataset.fk))).filter((k) => k.startsWith('site:')).map((k) => k.split(':site:')[1]).sort();
        const said = await under.locator('.len').allTextContents(), head = await ui.locator('section.rank button.row[data-sites="app:Browser"] .len').textContent();
        const got = {};
        for (const name of listed) {
          await opened(by);
          await siteRow(name).click();
          got[name] = await shows(want[name]);
        }
        await opened(by);
        await ui.locator('section.rank [data-fk="other:app:Browser"]').click();
        const own = await shows(whole), parts = Object.values(got).reduce((n, v) => n + v, 0);
        check(`corrected: ${by}, each site has lost what was taken from it`, listed.join() === left.join() && listed.every((n) => got[n] === want[n]), listed.map((n) => `${n} ${got[n]}/${want[n]}`).join(', '));
        check(`corrected: ${by}, the sites together are no more than their browser`, own === whole && parts <= own, `${parts} of ${own} s; given from another app it has no site`);
        check(`corrected: ${by}, the times said under the browser add up to its own`, Math.abs(said.reduce((n, t) => n + seconds(t), 0) - seconds(head)) <= 30, `${said.join(' ')} of ${head}`);
      }
      await opened('day');
      await ui.screenshot({ path: join(out, 'sites-corrected.png') });
      for (const id of made.reverse()) await call('corrections.update', { rev: (await call('corrections.read')).rev, undo: id });
      check('corrections undone: the browser has all of it again', (await appsSay('Browser')) === spent);
    }
    // ---------- their icons on the pages ----------
    const middles = await ui.evaluate(async (all) => {
      const out = {};
      for (const [site, png] of Object.entries(all)) {
        const img = new Image();
        img.src = `data:image/png;base64,${png}`;
        await img.decode();
        const canvas = document.createElement('canvas').getContext('2d');
        canvas.drawImage(img, 0, 0);
        out[site] = [img.width, img.height, ...canvas.getImageData(16, 5, 1, 1).data.slice(0, 3)].join();
      }
      return out;
    }, had);
    check('each is the icon its site has', Object.entries(middles).every(([site, seen]) => seen === [32, 32, ...ICONS[site].slice(0, 3)].join()), JSON.stringify(middles));
    const under = ui.locator('section.rank .sites');
    const unfold = async () => {
      const browser = ui.locator('section.rank button.row[data-sites="app:Browser"]');
      await browser.waitFor();
      if ((await browser.getAttribute('aria-expanded')) !== 'true') await browser.click();
      await under.locator('.tile.real.web img').first().waitFor();
    };
    /** The sites listed: which show a picture and which their letter. */
    const faces = () => under.locator('.row[data-fk^="site:"]').evaluateAll((all) => all.map((b) => `${b.dataset.app.replace(/^.*:/, '')} ${b.querySelector('.tile').matches('.real.web') ? 'icon' : 'letter'}`).sort().join(', '));
    for (const look of ['day', 'dusk', 'night']) {
      await ui.goto(`${base}/desktop.html`);
      await ui.click('[data-page=settings]');
      await ui.click(`[data-look="${look}"]`);
      await ui.click('[data-page=time]');
      await unfold();
      const every = under.locator('[data-every]');
      if (await every.count()) await every.click();
      await ui.mouse.move(0, 0);
      await ui.screenshot({ path: join(out, `icons-${look}.png`) });
      const listed = await faces();
      check(`by ${look}, each site under the browser has its icon, or its letter where it has none`, listed === 'alpha.test icon, beta.test icon, delta.test icon, gamma.test icon, linked.test letter', listed);
      const grounds = await under.locator('.row[data-fk^="site:"]:has(.tile.real.web)').evaluateAll((all) => all.map((b) => [b.dataset.app.replace(/^.*:/, ''),
        Math.min(...getComputedStyle(b.querySelector('.tile')).backgroundColor.match(/[\d.]+/g).slice(0, 3).map(Number))]));
      check(`by ${look}, the white icon lies on a dark ground and the others on a light one`,
        grounds.length === 4 && grounds.every(([site, least]) => (site === 'gamma.test' ? least < 100 : least > 200)), grounds.join(' '));
      await under.locator('[data-app$="beta.test"]').click();
      await ui.locator('.self .tile.real.web img').waitFor();
      await ui.mouse.move(0, 0);
      await ui.screenshot({ path: join(out, `icons-site-page-${look}.png`) });
    }
    await ui.goto(`${base}/desktop.html`);
    await unfold();
    const every = under.locator('[data-every]');
    if (await every.count()) await every.click();
    // A correction draws the page anew; the sites under the browser keep their icons.
    {
      const all = await faces();
      const v = line.find((x) => x.app === 'Browser' && x.site === 'alpha.test' && x.to - x.from >= 3);
      const { id } = await call('corrections.update', { rev: (await call('corrections.read')).rev, add: { start: v.from, end: v.to } });
      await ui.locator('section.line .edits').waitFor();
      await unfold();
      const corrected = await faces();
      check('with time corrected, each site still has its icon', corrected === all && all.includes('alpha.test icon'), corrected);
      await call('corrections.update', { rev: (await call('corrections.read')).rev, undo: id });
      await ui.locator('section.line .edits').waitFor({ state: 'detached' });
      const row = ui.locator('section.line li.editable', { hasText: 'Browser' }).first();
      await row.locator('.dots').click();
      await row.locator('.menu button', { hasText: '删掉' }).click();
      await under.locator('[data-fk="site:app:Browser:site:alpha.test"]').waitFor({ state: 'detached' });
      await ui.locator('.toast.show .link').click();
      await under.locator('[data-fk="site:app:Browser:site:alpha.test"]').waitFor();
      await unfold();
      const back = await faces();
      check('taken off 时间轴 and undone, the sites come back with their icons', back === all, back);
    }
    const spoilt = under.locator('[data-app$="delta.test"] .tile');
    await spoilt.locator('img').evaluate((img) => { img.src = 'data:image/png;base64,iVBORw0KGgo='; });
    const gave = await until('the letter', async () => (await faces()).includes('delta.test letter'), 8000).then(() => true, () => false);
    check('a picture that does not load gives way to the letter', gave && (await spoilt.locator('img').count()) === 0 && (await spoilt.innerText()).trim() !== '', await faces());
    await call('websites.update', { omit: 'gamma.test' });
    had = await icons();
    check('a site left out loses its icon', !had['gamma.test'] && Object.keys(had).length === 3 && stored().length === 3, `${Object.keys(had).join(' ')}; ${stored().length} files`);
    const dropped = await until('the picture gone from the page', async () => (await faces()).includes('gamma.test letter'), 8000).then(() => true, () => false);
    check('and the page that was open shows its letter again', dropped, await faces());
    await call('websites.update', { keep: 'gamma.test' });

    // The tray panel: apps only, whatever is known of sites.
    await ui.setViewportSize({ width: 300, height: 420 });
    await ui.goto(`${base}/flyout.html`);
    await ui.locator('.fly .apps li').first().waitFor();
    const rows = await ui.locator('.fly .apps li').evaluateAll((all) => all.map((li) => li.dataset.name));
    check('in the tray panel the browser is one row and no site is named', rows.filter((n) => n === 'Browser').length === 1 && !(await ui.locator('.fly').innerText()).includes('.test'), rows.join(' '));
    const minutes = Math.round(spent / 60), said = (await ui.locator('.fly .apps li[data-name="Browser"] em').innerText()).replace(/\s/g, '');
    check('and holds all of its time', said === (spent < 60 ? `${spent}秒` : `${minutes}分`), `${said} of ${spent} s`);
    check('the pages have no errors', errors.length === 0, errors.join(' '));
  } finally {
    await reader.close();
  }

  // ---------- nothing but names ----------
  const exported = join(out, 'export.csv');
  await post('/bridge/choose', exported);
  const c = await (await fetch(`${base}/bridge/conn`)).json();
  await post('/bridge/data', { method: 'data.export', params: { kind: 'intervals', from: today(), to: today() }, ref: { epoch: c.epoch, generation: c.generation } });
  await until('the export', () => existsSync(exported));
  const backup = join(out, 'all.otbak');
  await post('/bridge/choose', backup);
  await until('the export job done', async () => (await call('data.status')).state !== 'running');
  await post('/bridge/data', { method: 'data.backup', params: {}, ref: { epoch: c.epoch, generation: c.generation } });
  await until('the backup', () => existsSync(backup));
  check('the CSV has the sites', readFileSync(exported, 'utf8').includes('alpha.test'));
  const files = [];
  const walk = (dir) => { for (const n of readdirSync(dir)) { const p = join(dir, n); if (statSync(p).isDirectory()) walk(p); else if (statSync(p).isFile()) files.push(p); } };
  walk(data);
  files.push(exported);
  const leaked = files.filter((p) => !p.includes(join('browser', 'browserhost-')) && readFileSync(p).includes('SECRET'));
  if (bridgeLog.includes('SECRET')) leaked.push('the log of the bridge');
  check('no path, query, user, password or title anywhere OhMyTai writes', leaked.length === 0, leaked.join(' ') || `${files.length} files`);
  const resident = helpers().map((pid) => readFileSync(`/proc/${pid}/status`, 'utf8').match(/VmRSS:\s+(\d+)/)[1]);
  const anon = helpers().map((pid) => readFileSync(`/proc/${pid}/status`, 'utf8').match(/RssAnon:\s+(\d+)/)[1]);
  console.log(`helper memory on Linux: resident ${resident} kB, of its own ${anon} kB`);

  // ---------- 设置's row, against the real background ----------
  const window = await chromium.launch({ executablePath: chrome });
  try {
    const ui = await window.newPage({ viewport: { width: 1100, height: 760 } }), errors = [];
    ui.on('pageerror', (e) => errors.push(e.message));
    await ui.goto(`${base}/desktop.html`);
    await ui.click('[data-page=settings]');
    const row = ui.locator('li.web'), dialog = ui.locator('dialog.web-dialog'), box = dialog.locator('[data-fk="web:typed"]'), opener = row.locator('[data-fk="web:open"]');
    const focused = () => ui.evaluate(() => document.activeElement?.dataset.fk ?? document.activeElement?.tagName);
    await opener.waitFor();
    const spaced = async (l) => (await l.allInnerTexts()).map((t) => t.replace(/\s+/g, ' ')).join('; ');
    check('the row says which browser is connected', (await spaced(row.locator('.web-state .br'))) === 'Chrome 已连接; Edge 没连上', await spaced(row.locator('.web-state .br')));
    await opener.click();
    await dialog.waitFor();
    check('and its dialog says the same, with 装扩展 for the other one', (await spaced(dialog.locator('.browsers > li'))) === 'Chrome 已连接; Edge 没连上 装扩展', await spaced(dialog.locator('.browsers > li')));
    for (const [typed, listed] of [['https://bank.test/account?n=1', 'bank.test'], ['mail.test', 'mail.test']]) {
      await box.fill(typed);
      await box.press('Enter');
      await dialog.locator('.omitted li', { hasText: listed }).waitFor();
      await until(`the box emptied after ${listed}`, async () => (await box.inputValue()) === '', 3000);
    }
    check('a site added is listed by its name alone and the box is empty again', (await dialog.locator('.omitted li span').allInnerTexts()).join() === 'hidden.test,bank.test,mail.test');
    await dialog.locator('[data-fk="web:keep:bank.test"]').click();
    await until('removed', async () => (await websites()).omit.join() === 'hidden.test,mail.test');
    await box.fill('nonsense');
    // Nothing is taken while the removal is still being saved.
    await until('ready', () => dialog.locator('[data-web=omit]').isEnabled());
    await box.press('Enter');
    await dialog.locator('.why', { hasText: '这不是网站的域名' }).waitFor();
    check('what is no site is refused, said in the dialog, and stays in the box', (await box.inputValue()) === 'nonsense');
    // What opens the dialog is the row itself, and as tall as that.
    const tall = await ui.locator('li.web button:not(.web-open), dialog.web-dialog button').evaluateAll((all) => all.filter((b) => b.offsetHeight > 44).map((b) => b.textContent));
    await ui.keyboard.press('Escape');
    await dialog.waitFor({ state: 'detached' });
    check('Escape closes the dialog and the focus is back on the row', (await focused()) === 'web:open', await focused());
    await row.locator('[data-web=switch]').click();
    await until('off from the page', async () => !(await websites()).enabled);
    await opener.waitFor({ state: 'detached' });
    check('the switch opens no dialog, and switched off the row shows no browser', (await ui.locator('dialog[open]').count()) === 0 && (await row.locator('.web-state').count()) === 0);
    check('the switch in the page turns it off', !existsSync(join(profile, 'NativeMessagingHosts', 'ohmytai.sites.json')));
    check('no button of the row or the dialog is stretched, and the page has no errors', tall.length === 0 && errors.length === 0, [...tall, ...errors].join(' '));
    // A damaged sites.json is set aside: the page says so, and the switch is off.
    await stopBridge();
    writeFileSync(join(data, 'sites.json'), '{');
    await startBridge();
    await ui.reload();
    await ui.click('[data-page=settings]');
    await row.locator('.notice').waitFor();
    check('a damaged list is said to be gone, and the switch is off', (await row.locator('.notice').innerText()).includes('已经清空') && !(await row.locator('[data-web=switch]').isChecked()) && !(await websites()).enabled);
    await row.locator('[data-web=switch]').click();
    await opener.click();
    await box.fill('例子.测试');
    await box.press('Enter');
    await dialog.locator('.omitted li', { hasText: 'xn--fsqu00a.xn--0zwm56d' }).waitFor();
    check('a name in another script can be left out', (await websites()).omit.join() === 'xn--fsqu00a.xn--0zwm56d' && (await ui.locator('li.web .notice, dialog.web-dialog .notice').count()) === 0);
    await dialog.locator('[data-fk="web:close"]').click();
    await dialog.waitFor({ state: 'detached' });
    check('the × closes the dialog too, with the focus on the row', (await focused()) === 'web:open', await focused());
  } finally {
    await window.close();
  }
} catch (e) {
  failed = e;
  console.error(e);
} finally {
  looking = false;
  writeFileSync(join(out, 'bridge.log'), bridgeLog);
  await Promise.race([ctx?.close().catch(() => {}), sleep(10000)]);
  if (bridge && bridge.exitCode === null && bridge.signalCode === null) await stopBridge().catch(() => bridge.kill('SIGKILL'));
  for (const pid of helpers()) try { process.kill(pid); } catch { /* gone */ }
  sites.close();
  writeFileSync(join(out, 'bridge.log'), bridgeLog);
}
const bad = results.filter((r) => !r.ok).length;
console.log(`\n${results.length - bad}/${results.length} checks passed`);
process.exit(failed || bad ? 1 : 0);
