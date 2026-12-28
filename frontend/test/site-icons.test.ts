// The page's end of the sites' icons, run against a background that answers
// when told to.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Desktop } from '../src/desktop/host.ts';
import { createSiteIcons } from '../src/desktop/site-icons.ts';

const PNG = 'iVBORw0KGgoAAAA=';

function background() {
  const state = { rev: 1, ready: true, fail: false, have: {} as Record<string, unknown> };
  const calls: string[][] = [];
  let status: (s: { websitesRev: number }) => void = () => {};
  const d = {
    get status() { return { websitesRev: state.rev }; },
    get ready() { return state.ready; },
    onStatus(cb: typeof status) { status = cb; return () => { status = () => {}; }; },
    async call(method: string, params: { sites: string[] }) {
      assert.equal(method, 'websites.icons');
      calls.push(params.sites);
      if (state.fail) throw new Error('busy');
      return { icons: Object.fromEntries(params.sites.filter((s) => s in state.have).map((s) => [s, state.have[s]])) };
    },
  } as unknown as Desktop;
  const settle = () => new Promise((r) => setTimeout(r, 5));
  return { d, state, calls, settle, change: async () => { state.rev++; status({ websitesRev: state.rev }); await settle(); } };
}

test('icons are asked for once, again after a change, and dropped when they go', async () => {
  const b = background(), sites = createSiteIcons(b.d), heard: [string, string | null][] = [];
  sites.listen((site, src) => heard.push([site, src]));
  b.state.have = { 'a.example': PNG };
  sites.want(['a.example', 'b.example', 'a.example']);
  await b.settle();
  sites.want(['a.example', 'b.example']);
  await b.settle();
  assert.deepEqual(b.calls, [['a.example', 'b.example']]);
  const src = `data:image/png;base64,${PNG}`;
  assert.equal(sites.icon('a.example'), src);
  assert.equal(sites.icon('b.example'), null);
  assert.deepEqual(heard, [['a.example', src]]);
  b.state.have = { 'b.example': PNG };
  await b.change();
  assert.equal(sites.icon('a.example'), null);
  assert.equal(sites.icon('b.example'), src);
  assert.deepEqual(heard.slice(1), [['a.example', null], ['b.example', src]]);
  sites.stop();
  await b.change();
  assert.equal(b.calls.length, 2);
});

test('many sites are asked about a few at a time, and a failed request later', async () => {
  const b = background(), sites = createSiteIcons(b.d);
  b.state.fail = true;
  sites.want(['a.example']);
  await b.settle();
  b.state.fail = false;
  sites.want(Array.from({ length: 150 }, (_, i) => `s${i}.example`).concat('a.example'));
  await b.settle();
  assert.deepEqual(b.calls.map((c) => c.length), [1, 64, 64, 23]);
});

test('what is no small PNG is not shown', async () => {
  const b = background(), sites = createSiteIcons(b.d);
  b.state.have = { 'a.example': 'PHN2Zz4=', 'b.example': 'javascript:alert(1)', 'c.example': PNG + 'A'.repeat(40000), 'd.example': 7 };
  sites.want(['a.example', 'b.example', 'c.example', 'd.example', 'constructor.example']);
  await b.settle();
  for (const site of ['a.example', 'b.example', 'c.example', 'd.example', 'constructor.example']) assert.equal(sites.icon(site), null, site);
});

test('an icon is not shown before its ground is known, and not at all if something changed meanwhile', async () => {
  const b = background(), looked: string[] = [], done: (() => void)[] = [];
  const sites = createSiteIcons(b.d, (src) => { looked.push(src); return new Promise<void>((ok) => { done.push(ok); }); });
  b.state.have = { 'a.example': PNG };
  sites.want(['a.example']);
  await b.settle();
  assert.deepEqual(looked, [`data:image/png;base64,${PNG}`]);
  assert.equal(sites.icon('a.example'), null);
  b.state.have = {};
  await b.change();
  done.shift()!();
  await b.settle();
  assert.equal(sites.icon('a.example'), null);
  assert.equal(b.calls.length, 2);
});
