// The dialog that leads through putting the extension into one browser: four
// steps, one at a time, each with a picture of where to press. It knows the
// browsers by this table, and of OhMyTai only what it is told: the folder to
// load and what has become of that browser's connection.

import { language, onLanguage } from '../i18n/lang.ts';
import { both, words } from '../i18n/words.ts';
import { h, type Child } from '../ui/dom.ts';
import { icon } from '../ui/icons.ts';

const t = words({
  // The browsers' own words for their switch and button.
  chromeDev: both('开发者模式', 'Developer mode'),
  chromeLoad: both('加载未打包的扩展程序', 'Load unpacked'),
  edgeDev: both('开发人员模式', 'Developer mode'),
  edgeLoad: both('加载解压缩的扩展', 'Load unpacked'),

  openPage: both('打开扩展页', 'Open the extensions page'),
  addressFailed: both('没复制上。选中下面的地址复制，', 'Couldn’t copy it. Select the address below and copy it yourself. '),
  addressCopied: both('地址已经复制好了。', 'The address is copied. '),
  goTo: both((name: string) => `到 ${name} 的地址栏`, (name: string) => `Go to ${name}’s address bar, `),
  pasteEnter: both('粘贴，按回车', 'paste and press Enter'),
  stop: both('。', '.'),
  turnOn: both((dev: string) => `打开“${dev}”`, (dev: string) => `Turn on “${dev}”`),
  switchAside: both('开关多半在页面左边。打开以后才会出现下一步要点的按钮，以后也别关。', 'The switch is usually on the left side of the page. The button for the next step appears once it’s on. Leave it on.'),
  switchTop: both('开关在页面右上角。打开以后才会出现下一步要点的按钮，以后也别关。', 'The switch is at the top right of the page. The button for the next step appears once it’s on. Leave it on.'),
  press: both((load: string) => `点“${load}”`, (load: string) => `Select “${load}”`),
  chooser: both('会弹出一个选文件夹的窗口。', 'A window for choosing a folder opens.'),
  pasteFolder: both('粘贴文件夹的位置', 'Paste the folder path'),
  folderFailed: both('没复制上。选中下面的位置复制，', 'Couldn’t copy it. Select the path below and copy it yourself. '),
  folderCopied: both('位置已经复制好了。', 'The path is copied. '),
  pasteInto: both('粘贴到“文件夹”那一格，点', 'Paste it into the “Folder” box and select '),
  selectFolder: both('选择文件夹', 'Select Folder'),
  then: both('。装好后这里会自己变成“已连接”。', '. This changes to “Connected” once it’s installed.'),
  connected: both((name: string) => `${name} 已连接`, (name: string) => `${name} is connected`),
  taken: both((name: string) => `${name} 的连接被别的程序占用了`, (name: string) => `Another program is using ${name}’s connection`),
  takenSay: both('装了扩展也连不上。', 'The extension can’t connect, even if installed.'),
  late: both('还没连上？看看：扩展页上的开关还开着；选的是这个文件夹；装在你正在用的那个个人资料里。', 'Not connected yet? Check that the switch on the extensions page is still on, that you chose this folder, and that it’s installed in the profile you’re using.'),
  copied: both('复制好了', 'Copied'),
  copyFolder: both('再复制一次位置', 'Copy path again'),
  copyAddress: both('再复制一次地址', 'Copy address again'),
  back: both('上一步', 'Back'),
  next: both('下一步', 'Next'),
  done: both('完成', 'Done'),
  close: both('关闭', 'Close'),
  install: both((name: string) => `在 ${name} 里装扩展`, (name: string) => `Install the extension in ${name}`),

  // In the sketch, as the browser's page and Windows' folder window say them.
  extensions: both('扩展', 'Extensions'),
  chooseDir: both('选择扩展目录', 'Select the extension directory'),
  folderField: both('文件夹：', 'Folder:'),
});

export interface Browser {
  name: string;
  address: string;
  /** The switch and the button, as the browser's own Chinese says them. */
  dev: string;
  load: string;
  /** The switch is at the side of its page rather than at the top. */
  aside: boolean;
}

export const BROWSERS: Readonly<Record<string, Browser>> = {
  chrome: { name: 'Chrome', address: 'chrome://extensions', get dev() { return t.chromeDev; }, get load() { return t.chromeLoad; }, aside: false },
  edge: { name: 'Edge', address: 'edge://extensions', get dev() { return t.edgeDev; }, get load() { return t.edgeLoad; }, aside: true },
};

export interface GuideState {
  /** The extension's folder, exactly as it is to be pasted. */
  folder: string;
  connected: boolean;
  /** Another program holds the browser's connection. */
  taken: boolean;
}

export interface Guide {
  /** The browser it is about, while it is open. */
  readonly id: string | null;
  open(id: string, state: GuideState): void;
  update(state: GuideState): void;
  /** Puts it away without a word to anyone. */
  close(): void;
}

const STEPS = 4, ADDRESS = 0, FOLDER = 3;
/** So long on the last step without a connection, and it is said what to look at. */
const PATIENCE = 20_000;
/** A copy asked for again is said to be made for so long. */
const ECHO = 1500;

/** `root`: where it is put; `left`: the person has closed it. */
export function createGuide(root: HTMLElement, left: (id: string) => void): Guide {
  let box: HTMLDialogElement | null = null, id: string | null = null, state: GuideState = { folder: '', connected: false, taken: false };
  /** null until the computer has answered. */
  let copied: boolean | null = null;
  let step = 0, again = false, late = false, wait = 0, echo = 0, turn = 0, drawn = '';

  const button = (act: string, more: Record<string, string> = {}) => h('button', { type: 'button', class: 'btn', 'data-guide': act, ...more });
  // These stay, so that the focus does; what they say and whether they are there changes.
  const said = h('div', { class: 'guide-step', id: 'guide-said', 'aria-live': 'polite', 'aria-atomic': 'true' }), shown = h('div', { 'aria-hidden': 'true' }), hint = h('p', { class: 'guide-late', role: 'status' });
  const copyAgain = button('copy'), back = button('back'), next = button('next', { class: 'btn solid' });

  const browser = () => BROWSERS[id!]!;

  function copy(asked = false): void {
    const mine = ++turn, text = step === FOLDER ? state.folder : browser().address;
    const done = (ok: boolean) => {
      if (mine !== turn) return;
      copied = ok;
      if (ok && asked) {
        again = true;
        echo = window.setTimeout(() => { again = false; paint(); }, ECHO);
      }
      paint();
    };
    const clip = navigator.clipboard;
    if (!clip || typeof clip.writeText !== 'function') { done(false); return; }
    void clip.writeText(text).then(() => done(true), () => done(false));
  }

  /** Forgets what belongs to the step that is left. */
  function leave(): void {
    clearTimeout(wait);
    clearTimeout(echo);
    turn++;
    copied = null;
    again = late = false;
  }

  function go(to: number): void {
    leave();
    step = to;
    if (step === FOLDER) wait = window.setTimeout(() => { late = true; paint(); }, PATIENCE);
    paint();
    if (step === ADDRESS || step === FOLDER) copy();
  }

  /** The text to be selected by hand, when it could not be copied. */
  const byHand = (text: string): Child => (copied === false ? h('code', null, text) : null);

  function told(): Child[] {
    const b = browser();
    const [title, ...body]: [string, ...Child[]] = step === ADDRESS ? [t.openPage,
      h('p', null, copied === false ? t.addressFailed : copied ? t.addressCopied : '', t.goTo(b.name), h('b', null, t.pasteEnter), t.stop),
      byHand(b.address)]
      : step === 1 ? [t.turnOn(b.dev), h('p', null, b.aside ? t.switchAside : t.switchTop)]
        : step === 2 ? [t.press(b.load), h('p', null, t.chooser)]
          : [t.pasteFolder,
            h('p', null, copied === false ? t.folderFailed : copied ? t.folderCopied : '', t.pasteInto, h('b', null, t.selectFolder), t.then),
            byHand(state.folder)];
    return [h('p', { class: 'guide-n' }, `${step + 1} / ${STEPS}`), h('h3', null, title), ...body];
  }

  function paint(): void {
    if (!box) return;
    const b = browser(), done = state.connected, taken = !done && state.taken, going = !done && !taken;
    // Only what has changed is put there anew: a screen reader says it again otherwise.
    const now = JSON.stringify([done, taken, step, copied, state.folder, language()]);
    if (now !== drawn) {
      drawn = now;
      said.classList.toggle('guide-over', !going);
      said.replaceChildren(...(done ? [icon('done'), h('h3', null, t.connected(b.name))]
        : taken ? [icon('warn'), h('h3', null, t.taken(b.name)), h('p', null, t.takenSay)]
          : told()).filter((x): x is Node => x instanceof Node));
      shown.replaceChildren(...(going ? [picture(b, step, state.folder)] : []));
    }
    const tell = late && going ? t.late : '';
    if (hint.textContent !== tell) hint.textContent = tell;
    const held = box.contains(document.activeElement) ? document.activeElement as HTMLElement : null;
    copyAgain.hidden = !going || (step !== ADDRESS && step !== FOLDER);
    copyAgain.textContent = again ? t.copied : step === FOLDER ? t.copyFolder : t.copyAddress;
    back.hidden = !going || step === ADDRESS;
    next.hidden = going && step === STEPS - 1;
    back.textContent = t.back;
    next.textContent = done ? t.done : taken ? t.close : t.next;
    // A button that has gone leaves the focus to one that is there.
    if (!going) { if (held !== next) next.focus(); } else if (held?.hidden) (next.hidden ? copyAgain : next).focus();
  }

  function close(): void {
    const el = box;
    if (!el) return;
    leave();
    box = id = null;
    el.close();
    el.remove();
  }
  /** Closed by the person. */
  function quit(): void {
    const was = id;
    close();
    if (was) left(was);
  }

  // The dialog is modal, but the language of Windows can change under it.
  onLanguage(() => {
    if (!box) return;
    box.querySelector('h2')!.textContent = t.install(browser().name);
    box.querySelector('[data-guide="quit"]')!.setAttribute('aria-label', t.close);
    paint();
  });

  return {
    get id() { return id; },
    open(which, now) {
      close();
      if (!BROWSERS[which]) return;
      [id, state, drawn] = [which, now, ''];
      const x = h('button', { type: 'button', class: 'ico', 'data-guide': 'quit', 'aria-label': t.close }, icon('close'));
      const el = box = h('dialog', { class: 'ask guide', 'aria-labelledby': 'guide-h', 'aria-describedby': 'guide-said' },
        h('header', null, h('h2', { id: 'guide-h' }, t.install(browser().name)), x),
        said, shown, hint, h('div', { class: 'acts' }, copyAgain, h('span', { class: 'guide-gap' }), back, next));
      el.addEventListener('click', (e) => {
        switch ((e.target as Element).closest<HTMLElement>('button[data-guide]')?.dataset.guide) {
          case 'quit': quit(); break;
          case 'copy': copy(true); break;
          case 'back': go(step - 1); break;
          case 'next': if (state.connected || state.taken) quit(); else go(step + 1); break;
        }
      });
      // Escape, too.
      el.addEventListener('close', () => { if (box === el) quit(); });
      root.append(el);
      el.showModal();
      go(0);
      if (!next.hidden) next.focus();
    },
    update(now) { state = now; paint(); },
    close,
  };
}

/** A sketch of the browser with the place to press marked; step by step more of it is there. */
function picture(b: Browser, step: number, folder: string): HTMLElement {
  const bars = (n: number) => Array.from({ length: n }, () => h('div', { class: 'sk-line' }));
  const address = h('div', { class: 'sk-bar' }, '‹ ›', h('span', { class: step === ADDRESS ? 'sk-url sk-hit' : 'sk-url' }, b.address));
  if (step === ADDRESS) return h('div', { class: 'sk' }, address, h('div', { class: 'sk-page' }, h('div', { class: 'sk-main' }, bars(3))));
  const toggle = h('span', { class: `sk-switch${step > 1 ? ' sk-on' : ''}${step === 1 ? ' sk-hit' : ''}` }, b.dev, h('i'));
  return h('div', { class: 'sk' }, address,
    h('div', { class: 'sk-page' },
      h('div', { class: 'sk-side' }, h('b', null, t.extensions), bars(2), b.aside ? h('div', { class: 'sk-low' }, toggle) : null),
      h('div', { class: 'sk-main' }, h('div', { class: 'sk-end' }, b.aside ? null : toggle),
        step > 1 ? h('div', null, h('span', { class: step === 2 ? 'sk-load sk-hit' : 'sk-load' }, b.load)) : null, bars(2))),
    step === FOLDER ? h('div', { class: 'sk-pick' }, h('b', null, t.chooseDir),
      h('div', { class: 'sk-field' }, t.folderField, h('span', { class: 'sk-hit' }, h('bdi', null, folder))), h('em', null, t.selectFolder)) : null);
}
