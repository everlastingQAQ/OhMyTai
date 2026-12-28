// The extension for Chrome and Edge, run against a browser that knows far more
// than may ever leave it.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';

const folder = new URL('../../desktop/internal/browsersetup/extension/', import.meta.url);
const cases: [string, string][] = JSON.parse(readFileSync(new URL('../../browserwire/testdata/urls.json', folder), 'utf8'));
const shipped: string = JSON.parse(readFileSync(new URL('manifest.json', folder), 'utf8')).version;

interface Tab { active: boolean; incognito: boolean; url: string; title: string }
interface Win { focused: boolean; type: string; incognito: boolean; tabs: Tab[] }
const SECRET = 'SECRET';
const tab = (url: string, active = true): Tab => ({ active, incognito: false, url, title: `${SECRET} title` });
const page = (host: string) => `https://${SECRET}-user:${SECRET}-password@${host}/${SECRET}-path?q=${SECRET}-query#${SECRET}-fragment`;

class Signal {
  private listeners: ((...args: any[]) => void)[] = [];
  addListener(f: (...args: any[]) => void) { this.listeners.push(f); }
  fire(...args: any[]) { for (const f of this.listeners) f(...args); }
}

const GENERIC = [1, 2, 3, 4];
const icon = (of: string, bytes: number[]) => ({ ver: shipped, of, png: Buffer.from(bytes).toString('base64') });

let runs = 0;
/** A browser with one window, and the worker started in it. */
async function browser(window: Partial<Win> = {}) {
  const ports: { sent: any[]; onMessage: Signal; onDisconnect: Signal; postMessage(m: unknown): void }[] = [];
  // icons: the browser's own, by the name of the site; asked: each address it
  // was asked about; hold: an answer not yet given.
  const state = { window: { focused: true, type: 'normal', incognito: false, tabs: [tab(page('a.example'))], ...window } as Win, disk: shipped, reloads: 0,
    icons: new Map<string, number[]>(), asked: [] as string[], fail: false, hold: null as null | Promise<void> };
  const events = { startup: new Signal(), installed: new Signal(), focus: new Signal(), activated: new Signal(), replaced: new Signal(), updated: new Signal() };
  (globalThis as any).chrome = {
    runtime: {
      connectNative(name: string) {
        assert.equal(name, 'ohmytai.sites');
        const port = { sent: [] as any[], onMessage: new Signal(), onDisconnect: new Signal(), postMessage(m: unknown) { this.sent.push(structuredClone(m)); } };
        ports.push(port);
        return port;
      },
      getManifest: () => ({ version: shipped }),
      getURL: (path: string) => `chrome-extension://id/${path.replace(/^\//, '')}`,
      reload: () => { state.reloads++; },
      onStartup: events.startup, onInstalled: events.installed, lastError: undefined,
    },
    windows: { getLastFocused: async () => structuredClone(state.window), onFocusChanged: events.focus },
    tabs: { onActivated: events.activated, onReplaced: events.replaced, onUpdated: events.updated },
  };
  (globalThis as any).fetch = async (address: string) => {
    const url = new URL(address);
    if (url.pathname !== '/_favicon/') return { json: async () => ({ version: state.disk }) };
    assert.equal(url.protocol, 'chrome-extension:');
    assert.equal(url.searchParams.get('size'), '32');
    const pageUrl = url.searchParams.get('pageUrl')!;
    state.asked.push(pageUrl);
    if (state.hold) await state.hold;
    if (state.fail) throw new TypeError('Failed to fetch');
    const bytes = Uint8Array.from(state.icons.get(new URL(pageUrl).hostname) ?? GENERIC);
    return { ok: true, arrayBuffer: async () => bytes.buffer };
  };
  await import(`${new URL('worker.js', folder).href}?run=${++runs}`);
  const settle = () => new Promise((r) => setTimeout(r, 5));
  await settle();
  return { state, events, ports, settle, port: () => ports.at(-1)! };
}

test('an address is cut down to the name of its site', async () => {
  const { reduce } = await import(new URL('worker.js', folder).href);
  for (const [address, want] of cases) assert.equal(reduce(address), want, address);
});

test('nothing but the name of the site in front leaves', async () => {
  const b = await browser({ tabs: [tab(page('other.example'), false), tab(page('www.A.Example'))] });
  assert.deepEqual(b.port().sent, [{ ver: shipped, host: 'a.example' }]);
  b.port().onMessage.fire({ ask: 3 });
  await b.settle();
  assert.deepEqual(b.port().sent.at(-1), { ver: shipped, host: 'a.example', ask: 3 });
  // The same page again says nothing; another one does.
  b.events.updated.fire(1, { url: 'x' });
  await b.settle();
  assert.equal(b.port().sent.length, 2);
  b.events.updated.fire(1, { title: `${SECRET} title` });
  b.state.window.tabs = [tab(page('b.example'))];
  b.events.activated.fire({ tabId: 2 });
  await b.settle();
  assert.deepEqual(b.port().sent.at(-1), { ver: shipped, host: 'b.example' });
  assert.ok(!JSON.stringify(b.ports.map((p) => p.sent)).includes(SECRET));
});

test('no site unless an ordinary window of this profile has the focus', async () => {
  const cases: [string, Partial<Win>][] = [
    ['another window or program in front', { focused: false }],
    ['a private window', { incognito: true }],
    ['a private tab', { tabs: [{ ...tab(page('a.example')), incognito: true }] }],
    ['a popup', { type: 'popup' }],
    ['developer tools', { type: 'devtools' }],
    ['no tab', { tabs: [] }],
    ['a page of the browser', { tabs: [tab('chrome://settings/')] }],
    ['a file', { tabs: [tab(`file:///home/${SECRET}.html`)] }],
  ];
  for (const [name, window] of cases) {
    const b = await browser(window);
    assert.deepEqual(b.port().sent, [{ ver: shipped, host: '' }], name);
  }
});

test('a lost helper is called again, later each time', async () => {
  const b = await browser();
  const waited: number[] = [];
  const real = globalThis.setTimeout;
  const due: (() => void)[] = [];
  (globalThis as any).setTimeout = (f: () => void, ms: number) => { waited.push(ms); due.push(f); return 0; };
  try {
    for (let i = 0; i < 9; i++) {
      b.port().onDisconnect.fire();
      due.shift()!();
    }
  } finally {
    globalThis.setTimeout = real;
  }
  assert.deepEqual(waited, [1000, 2000, 4000, 8000, 16000, 32000, 60000, 60000, 60000]);
  assert.equal(b.ports.length, 10);
  await b.settle();
  assert.equal(b.port().sent.at(-1).host, 'a.example'); // told anew
});

test('newer files are taken in once, and only when they are there', async () => {
  const b = await browser();
  const have = async (version: string, disk: string) => {
    b.state.disk = disk;
    b.port().onMessage.fire({ have: version });
    await b.settle();
    return b.state.reloads;
  };
  assert.equal(await have(shipped, shipped), 0);
  assert.equal(await have('9.0.0', shipped), 0); // not written yet
  assert.equal(await have('9.0.0', '8.0.0'), 0);
  assert.equal(await have('9.0.0', '9.0.0'), 1);
});

test('an icon is sent only when asked for, for a site that was told', async () => {
  const b = await browser({ tabs: [tab(page('www.a.example'))] });
  b.state.icons.set('www.a.example', [9, 8, 7]);
  b.events.updated.fire(1, { favIconUrl: 'x' });
  await b.settle();
  assert.equal(b.port().sent.length, 1);
  assert.deepEqual(b.state.asked, []); // not even the browser is asked
  b.port().onMessage.fire({ want: 'other.example' });
  await b.settle();
  assert.deepEqual(b.state.asked, []);
  b.port().onMessage.fire({ want: 'a.example' });
  await b.settle();
  assert.deepEqual(b.port().sent.at(-1), icon('a.example', [9, 8, 7]));
  // The address goes to the browser's own store and nowhere else.
  assert.deepEqual(b.state.asked, [page('www.a.example'), 'http://no-site.invalid/']);
  assert.ok(!JSON.stringify(b.ports.map((p) => p.sent)).includes(SECRET));
  // Once: the same icon again is not sent.
  b.events.updated.fire(1, { favIconUrl: 'x' });
  await b.settle();
  assert.equal(b.port().sent.length, 2);
});

test("the browser's picture for none is not sent, and an icon that comes later is", async () => {
  const b = await browser();
  b.port().onMessage.fire({ want: 'a.example' });
  await b.settle();
  assert.equal(b.port().sent.length, 1);
  b.state.icons.set('a.example', [5]);
  b.events.updated.fire(1, { favIconUrl: 'x' });
  await b.settle();
  assert.deepEqual(b.port().sent.at(-1), icon('a.example', [5]));
});

test('an icon wanted of a site no longer in front waits for it', async () => {
  const b = await browser();
  b.state.icons.set('a.example', [5]);
  b.state.window.tabs = [tab(page('b.example'))];
  b.events.activated.fire({});
  await b.settle();
  b.port().onMessage.fire({ want: 'a.example' });
  await b.settle();
  assert.deepEqual(b.state.asked, []);
  b.state.window.tabs = [tab(page('a.example'))];
  b.events.activated.fire({});
  await b.settle();
  assert.deepEqual(b.port().sent.slice(-2), [{ ver: shipped, host: 'a.example' }, icon('a.example', [5])]);
});

test('a private or unfocused window gives no icon', async () => {
  for (const window of [{ incognito: true }, { focused: false }, { tabs: [{ ...tab(page('a.example')), incognito: true }] }]) {
    const b = await browser(window);
    b.state.icons.set('a.example', [5]);
    b.port().onMessage.fire({ want: 'a.example' });
    await b.settle();
    assert.deepEqual(b.state.asked, []);
    assert.equal(b.port().sent.length, 1);
  }
});

test('a large, failing or slow icon sends nothing and delays no name', async () => {
  const b = await browser();
  b.state.icons.set('a.example', new Array(8 * 1024 + 1).fill(7));
  b.port().onMessage.fire({ want: 'a.example' });
  await b.settle();
  assert.equal(b.port().sent.length, 1);
  b.state.fail = true;
  b.events.updated.fire(1, { favIconUrl: 'x' });
  await b.settle();
  assert.equal(b.port().sent.length, 1);
  b.state.fail = false;
  let done = () => {};
  b.state.hold = new Promise((r) => { done = r; });
  b.state.icons.set('a.example', new Array(8 * 1024).fill(7));
  b.events.updated.fire(1, { favIconUrl: 'x' });
  await b.settle();
  b.state.window.tabs = [tab(page('b.example'))];
  b.events.activated.fire({});
  await b.settle();
  assert.deepEqual(b.port().sent.at(-1), { ver: shipped, host: 'b.example' });
  done();
  await b.settle();
  assert.deepEqual(b.port().sent.at(-1), icon('a.example', new Array(8 * 1024).fill(7)));
});

test('only so many icons are waited for, and none across a lost helper', async () => {
  const b = await browser();
  b.state.icons.set('a.example', [5]);
  b.state.window.focused = false;
  b.port().onMessage.fire({ want: 'a.example' });
  for (let i = 0; i < 32; i++) b.port().onMessage.fire({ want: `s${i}.example` });
  await b.settle();
  b.state.window.focused = true;
  b.events.updated.fire(1, { favIconUrl: 'x' });
  await b.settle();
  assert.equal(b.port().sent.length, 1); // the oldest was dropped
  b.state.window.focused = false;
  b.port().onMessage.fire({ want: 'a.example' });
  await b.settle();
  const real = globalThis.setTimeout;
  const due: (() => void)[] = [];
  (globalThis as any).setTimeout = (f: () => void) => { due.push(f); return 0; };
  try {
    b.port().onDisconnect.fire();
    due.shift()!();
  } finally {
    globalThis.setTimeout = real;
  }
  b.state.window.focused = true;
  b.events.updated.fire(1, { favIconUrl: 'x' });
  await b.settle();
  assert.deepEqual(b.port().sent.filter((m) => m.of), []);
});
