// Entry of flyout.html, the panel beside the tray icon. Like the window it gets
// everything from the background and keeps nothing.

import { setLanguage } from '../i18n/lang.ts';
import { follow, readStyle } from '../ui/light.ts';
import { startFlyout } from './flyout.ts';
import { wailsTransport } from './host.ts';

const root = document.getElementById('fly')!;
const address = new URLSearchParams(location.search);
setLanguage(address.get('lang'));
const sky = follow(readStyle(address.get('look')));
try {
  await startFlyout(root, await wailsTransport(), { sky });
} catch {
  // The window process gives up on a page that says nothing, and the click then
  // opens the main window.
}
