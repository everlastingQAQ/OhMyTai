// What 网站 says, in the row of 设置 and in its dialog, and what both read of
// what the background answers.

import { both, words } from '../i18n/words.ts';
import { h } from '../ui/dom.ts';
import { icon } from '../ui/icons.ts';

export const t = words({
  omitted: both('不记的网站', 'Sites not recorded'),
  failed: both('没改成，再试一次', 'Couldn’t change it. Try again'),
  notDomain: both('这不是网站的域名', 'That isn’t a site’s domain'),
  connected: both('已连接', 'Connected'),
  taken: both('被别的程序占用了', 'In use by another program'),
  notConnected: both('没连上', 'Not connected'),
  install: both('装扩展', 'Install extension'),
  installIn: both((name: string) => `在 ${name} 里装扩展`, (name: string) => `Install the extension in ${name}`),
  recordAgain: both((site: string) => `重新记录 ${site}`, (site: string) => `Record ${site} again`),
  add: both('添加', 'Add'),
  websites: both('网站', 'Websites'),
  close: both('关闭', 'Close'),
  // What is recorded of a website: in short on the row, in full in the dialog.
  short: both('只记域名和图标', 'Only domains and icons'),
  only: both('只记域名和网站图标，不记网址和内容', 'Only domains and site icons are recorded, not web addresses or content'),
  newer: both('网站设置来自更新的版本', 'The website settings are from a newer version'),
  unreadable: both('网站设置读不出来', 'Couldn’t read the website settings'),
  reset: both('网站设置读不出来，“不记的网站”已经清空。原来的文件改了名，还留着。', 'Couldn’t read the website settings, so “Sites not recorded” was cleared. The old file was renamed and kept.'),
  notSetUp: both('没装好', 'Setup didn’t finish'),
  notTurnedOff: both('没关干净', 'Turning it off didn’t finish'),
  retry: both('再试一次', 'Try again'),
});

/** What websites.get and websites.update answer. */
export interface WebsitesView {
  rev: number;
  enabled: boolean;
  /** What became of the file of these settings, when it could not be used. */
  file?: string;
  /** The switch is on but the computer could not be set up. */
  failed?: boolean;
  folder: string;
  browsers: { id: string; connected: boolean; taken?: boolean }[];
  omit: string[];
}

/** How one browser stands, in a few words. */
export const stateOf = (b: WebsitesView['browsers'][number]): string => (b.connected ? t.connected : b.taken ? t.taken : t.notConnected);

/** What has gone wrong, and what to do about it; the row and the dialog both say it. */
export function notices(v: WebsitesView, mayRetry: boolean): HTMLElement[] {
  const notice = (text: string, ...more: Node[]) => h('p', { class: 'notice' }, icon('warn'), h('span', null, text), more);
  return [
    v.file === 'newer' || v.file === 'unread' ? notice(v.file === 'newer' ? t.newer : t.unreadable) : null,
    v.file === 'reset' ? notice(t.reset) : null,
    v.failed ? notice(v.enabled ? t.notSetUp : t.notTurnedOff,
      h('button', { class: 'btn', type: 'button', 'data-web': 'retry', 'data-fk': 'web:retry', disabled: !mayRetry }, t.retry)) : null,
  ].filter((x): x is HTMLParagraphElement => x !== null);
}
