// Entry of desktop.html inside the OhMyTai window (Wails WebView2). All data
// comes from the background over the window process; nothing is stored here.

import { setLanguage } from '../i18n/lang.ts';
import { both, words } from '../i18n/words.ts';
import { scrollByKeys } from '../ui/dom.ts';
import { follow, readStyle } from '../ui/light.ts';
import { goByKeys } from '../ui/trail.ts';
import { wailsTransport } from './host.ts';
import { message } from './panel.ts';
import { startDesktop } from './shell.ts';

const t = words({
  failed: both('窗口打不开', 'This window didn’t open'),
  again: both('关掉它，再重新打开 OhMyTai。', 'Close it, then open OhMyTai again.'),
});

const root = document.getElementById('root')!;
const address = new URLSearchParams(location.search);
// The window process puts into the address what the user chose before.
setLanguage(address.get('lang'));
scrollByKeys(root);
goByKeys();
const sky = follow(readStyle(address.get('look')));
try {
  const host = await wailsTransport();
  sky.tell((top, dark) => host.light?.(top, dark));
  await startDesktop(root, host, { sky });
} catch {
  root.replaceChildren(message(t.failed, t.again));
}
