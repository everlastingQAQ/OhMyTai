// Entry of desktop.html inside the OhMyTai window (Wails WebView2). All data
// comes from the background over the window process; nothing is stored here.

import { scrollByKeys } from '../ui/dom.ts';
import { follow, readStyle } from '../ui/light.ts';
import { goByKeys } from '../ui/trail.ts';
import { wailsTransport } from './host.ts';
import { message } from './panel.ts';
import { startDesktop } from './shell.ts';

const root = document.getElementById('root')!;
scrollByKeys(root);
goByKeys();
// The window process puts into the address what the user chose before.
const sky = follow(readStyle(new URLSearchParams(location.search).get('look')));
try {
  const host = await wailsTransport();
  sky.tell((top, dark) => host.light?.(top, dark));
  await startDesktop(root, host, { sky });
} catch {
  root.replaceChildren(message('窗口打不开', '关掉它，再重新打开 OhMyTai。'));
}
