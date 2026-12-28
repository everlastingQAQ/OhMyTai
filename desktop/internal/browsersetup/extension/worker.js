// Tells OhMyTai on this computer the host name of the page in front, or that
// there is none, and the icon of such a site when OhMyTai asks for it. Nothing
// else about any page leaves this file: no address, path, query, title, or any
// other tab. It talks only to the helper on this computer.

const HELPER = 'ohmytai.sites';
const RETRY_FIRST = 1000;
const RETRY_LAST = 60000;
// Icons: the size asked of the browser, how large one may be, and how many
// sites are waited for.
const ICON_SIZE = '32';
const ICON_MOST = 8 * 1024;
const WANTED_MOST = 32;
// A page no browser has been to: what it answers for it is its picture for
// "no icon".
const NOWHERE = 'http://no-site.invalid/';

/** The host name of an address, "" where there is none to tell. */
export function reduce(address) {
  let url;
  try { url = new URL(address); } catch { return ''; }
  if (url.protocol !== 'http:' && url.protocol !== 'https:') return '';
  let host = url.hostname.toLowerCase();
  if (host.endsWith('.')) host = host.slice(0, -1);
  if (host.startsWith('www.')) host = host.slice(4);
  return named(host) ? host : '';
}

// The endings of names that only mean something on one network.
const LOCAL = ['localhost', 'local', 'localdomain', 'lan', 'home', 'corp', 'internal', 'home.arpa'];

// A name of at least two labels: not an address, not a local name.
function named(host) {
  if (host.length > 253 || LOCAL.some((end) => host === end || host.endsWith(`.${end}`))) return false;
  const labels = host.split('.');
  return labels.length > 1 && /^[a-z]/.test(labels[labels.length - 1]) &&
    labels.every((l) => /^[a-z0-9-]{1,63}$/.test(l) && !l.startsWith('-') && !l.endsWith('-'));
}

// The active tab of the window that has the focus: its site and its address. A
// private window, another profile's or another program's window in front leaves
// ours without it.
async function front() {
  const none = { host: '', address: '' };
  try {
    const w = await chrome.windows.getLastFocused({ populate: true });
    if (!w || !w.focused || w.type !== 'normal' || w.incognito) return none;
    const tab = w.tabs.find((t) => t.active);
    if (!tab || tab.incognito) return none;
    const host = reduce(tab.url || '');
    return host ? { host, address: tab.url } : none;
  } catch {
    return none;
  }
}

let port = null;
let told = null; // what this port was last told
let wait = RETRY_FIRST;
let again = 0; // when the next try is due
let queue = Promise.resolve();

// One look at a time, so that a late one never overtakes a newer one.
function look(ask) {
  queue = queue.then(async () => {
    if (!port) return;
    const { host } = await front();
    if (!port || (!ask && host === told)) return;
    told = host;
    port.postMessage(ask ? { ver: chrome.runtime.getManifest().version, host, ask } : { ver: chrome.runtime.getManifest().version, host });
    if (wanted.has(host)) picture();
  }).catch(() => {});
}

// The icon the browser itself has of a page. It is read from what the browser
// keeps; asking does not make it load anything.
async function favicon(page) {
  const url = new URL(chrome.runtime.getURL('/_favicon/'));
  url.searchParams.set('pageUrl', page);
  url.searchParams.set('size', ICON_SIZE);
  const response = await fetch(url.href, { signal: AbortSignal.timeout(2000) });
  return response.ok ? new Uint8Array(await response.arrayBuffer()) : null;
}

let wanted = new Set(); // sites told whose icon OhMyTai has asked for
let drawing = false;
let once = false; // look again when done

// Sends the icon of the site in front if it is wanted and there is one. This is
// outside the queue of the names: a slow or missing icon delays none. Where the
// browser has none yet, the site stays wanted until it says it has one.
async function picture() {
  if (drawing) { once = true; return; }
  drawing = true;
  do {
    once = false;
    try {
      const { host, address } = await front();
      if (!port || !wanted.has(host)) continue;
      const [found, none] = await Promise.all([favicon(address), favicon(NOWHERE)]);
      if (!found || !none || found.length > ICON_MOST) continue;
      if (found.length === none.length && found.every((b, i) => b === none[i])) continue;
      if (port && wanted.delete(host)) {
        port.postMessage({ ver: chrome.runtime.getManifest().version, of: host, png: btoa(String.fromCharCode(...found)) });
      }
    } catch { /* no icon */ }
  } while (once);
  drawing = false;
}

// OhMyTai brings new files with a new version: take them in, once.
async function update(have) {
  const loaded = chrome.runtime.getManifest().version;
  if (have === loaded) return;
  try {
    const response = await fetch(chrome.runtime.getURL('manifest.json'), { cache: 'no-store' });
    if ((await response.json()).version === have) chrome.runtime.reload();
  } catch { /* the files are not all there yet */ }
}

function connect() {
  if (port) return;
  again = Date.now() + wait;
  told = null;
  wanted = new Set();
  try {
    port = chrome.runtime.connectNative(HELPER);
  } catch {
    return;
  }
  port.onMessage.addListener((message) => {
    wait = RETRY_FIRST;
    if (typeof message.have === 'string') update(message.have);
    if (typeof message.ask === 'number') look(message.ask);
    if (typeof message.want === 'string') {
      if (wanted.size >= WANTED_MOST) wanted.delete(wanted.values().next().value);
      wanted.add(message.want);
      picture();
    }
  });
  port.onDisconnect.addListener(() => {
    void chrome.runtime.lastError; // the helper is not there; say nothing
    port = null;
    setTimeout(connect, wait);
    wait = Math.min(wait * 2, RETRY_LAST);
  });
  look(0);
}

function changed() {
  if (port) look(0);
  else if (Date.now() >= again) connect();
}

if (globalThis.chrome?.runtime?.connectNative) {
  chrome.runtime.onStartup.addListener(changed);
  chrome.runtime.onInstalled.addListener(changed);
  chrome.windows.onFocusChanged.addListener(changed);
  chrome.tabs.onActivated.addListener(changed);
  chrome.tabs.onReplaced.addListener(changed);
  chrome.tabs.onUpdated.addListener((id, info) => {
    if (info.url || info.status) changed();
    if (info.favIconUrl && wanted.size) picture();
  });
  connect();
}
