// 设置 › 数据: backup, restore and CSV export. The window shows its own save and
// open dialogs; the job runs in the background and is asked after until it
// ends. What the section says belongs to it, not to the page around it, which
// is drawn anew at times.

import { addDays, pad, parseInstant } from '../data/time.ts';
import { dayName } from '../i18n/date.ts';
import { onLanguage } from '../i18n/lang.ts';
import { both, words } from '../i18n/words.ts';
import { calendar } from '../ui/calendar.ts';
import { h, type Child } from '../ui/dom.ts';
import { icon, type IconName } from '../ui/icons.ts';
import { HostError, type ExportAsk, type Ref, type Transport } from './host.ts';

type Op = 'backup' | 'export' | 'inspect' | 'restore';

/** What data.status and the jobs' own answers say. */
export interface Job {
  job: number; op?: Op; state: 'idle' | 'running' | 'done' | 'failed'; code?: string;
  done?: number; total?: number;
  token?: string; from?: string; to?: string; created?: string;
  zone?: string;
  /** The current data cannot be read: restoring keeps its files as they are. */
  unreadable?: boolean;
  /** This restore did keep the current files that way. */
  aside?: boolean;
}

export interface DataDeps {
  /** Where the dialogs go. */
  root: HTMLElement;
  transport: Pick<Transport, 'backup' | 'exportCSV' | 'chooseBackup'>;
  call(method: 'data.status' | 'data.restore' | 'data.discard', params: object): Promise<unknown>;
  ref(): Ref | null;
  today(): string;
  first(): string | undefined;
  /** A backup has taken the place of all data. */
  restored(): void;
}

export interface DataSection {
  readonly el: HTMLElement;
  /** 设置 is being shown. */
  enter(): void;
  /** Whether the background is in a state for these jobs. */
  allow(yes: boolean): void;
  /** 设置 is put away; a job goes on. */
  leave(): void;
  /** Another background answers. */
  reset(): void;
  /** For a page that says recording stopped on the data: restoring over it. */
  readonly rescue: { button: HTMLButtonElement; below: HTMLElement };
  /** A job is going on. */
  busy(): boolean;
  /** A page that stopped on the data has just come up: an earlier success is no news of it. */
  arrive(): void;
}

const t = words({
  runBackup: both('正在备份…', 'Backing up…'),
  runExport: both('正在导出…', 'Exporting…'),
  runInspect: both('正在检查备份…', 'Checking the backup…'),
  runRestore: both('正在恢复…', 'Restoring…'),
  exportDays: both((done: number, total: number) => ` ${done}/${total} 天`, (done: number, total: number) => ` ${done}/${total} ${total === 1 ? 'day' : 'days'}`),
  doneBackup: both('备份好了', 'Backed up'),
  doneExport: both('导出好了', 'Exported'),
  doneRestore: both('恢复好了。换下来的数据在数据目录的 backups 里', 'Restored. The replaced data is in “backups” in the data folder'),
  doneAside: both('恢复好了。原来的文件在数据目录的 unreadable 里', 'Restored. The old files are in “unreadable” in the data folder'),
  failBackup: both((why: string) => `备份失败：${why}`, (why: string) => `Backup failed. ${why}`),
  failExport: both((why: string) => `导出失败：${why}`, (why: string) => `Export failed. ${why}`),
  failInspect: both((why: string) => `打开备份失败：${why}`, (why: string) => `Couldn’t open the backup. ${why}`),
  failRestore: both((why: string) => `恢复失败：${why}`, (why: string) => `Restore failed. ${why}`),
  unchanged: both('。现在的数据没有变', '. Your current data is unchanged'),
  foreign: both('这不是 OhMyTai 的备份', 'This isn’t an OhMyTai backup'),
  damaged: both('备份文件损坏了', 'The backup file is damaged'),
  newer: both('备份来自更新的版本，请先更新 OhMyTai', 'The backup is from a newer version. Update OhMyTai first'),
  tooLarge: both('文件太大了', 'The file is too large'),
  diskFull: both('磁盘空间不够', 'Not enough disk space'),
  locked: both('文件被别的程序占用', 'Another program is using the file'),
  inside: both('请放到 OhMyTai 数据目录以外的地方', 'Choose a place outside the OhMyTai data folder'),
  badPath: both('这个位置不能用', 'This location can’t be used'),
  missing: both('找不到文件', 'File not found'),
  currentDamaged: both('现在的数据读不出来', 'The current data can’t be read'),
  currentNewer: both('现在的数据来自更新的版本', 'The current data is from a newer version'),
  currentSettings: both('现在的设置读不出来', 'The current settings can’t be read'),
  currentUnsaved: both('现在的数据没能自动备份', 'The current data couldn’t be backed up first'),
  expired: both('请重新选一次备份', 'Choose the backup again'),
  unfinished: both('上次的替换还没做完，请重新打开 OhMyTai', 'The last replacement isn’t finished. Reopen OhMyTai'),
  canceled: both('中途停下了', 'Stopped partway'),
  busy: both('正忙，稍后再试', 'Busy. Try again later'),
  unavailable: both('现在做不了，稍后再试', 'Can’t do this now. Try again later'),
  disconnected: both('和后台断开了', 'Disconnected from OhMyTai'),
  io: both('读写文件出错', 'Couldn’t read or write the file'),

  data: both('数据', 'Data'),
  // The row: what it is for, and its three buttons.
  keeping: both('备份与导出', 'Backup and export'),
  backup: both('备份', 'Back up'),
  restore: both('恢复', 'Restore'),
  // In English the row has room for one word; the button is still named in full.
  table: both('导出表格', 'Export'),
  tableName: both('导出表格', 'Export table'),
  rescue: both('从备份恢复…', 'Restore from backup…'),
  export: both('导出…', 'Export…'),
  progress: both('进度', 'Progress'),

  cancel: both('取消', 'Cancel'),
  replace: both('替换', 'Replace'),
  replaceAsk: both('用备份替换现在的数据？', 'Replace your data with this backup?'),
  made: both('备份时间', 'Backup made'),
  records: both('记录日期', 'Records'),
  noRecords: both('没有使用记录', 'No usage records'),
  asideFirst: both('现在的数据读不出来，原始文件会另存一份。', 'The current data can’t be read. The original files will be saved separately.'),
  backedFirst: both('现在的数据会先自动备份。', 'Your current data is backed up first.'),
  csvTitle: both('导出 CSV 表格', 'Export CSV'),
  content: both('内容', 'Content'),
  intervals: both('明细', 'Sessions'),
  daily: both('每日合计', 'Daily totals'),
  dates: both('日期', 'Dates'),
  last7: both('最近 7 天', 'Last 7 days'),
  last30: both('最近 30 天', 'Last 30 days'),
  thisYear: both('今年', 'This year'),
  all: both('全部', 'All'),
  custom: both('自选', 'Custom'),
  zone: both((zone: string) => `时区 ${zone}`, (zone: string) => `Time zone: ${zone}`),
  span: both(
    (from: string, to: string, oneYear: boolean) => `${dayName(from, '')} 至 ${dayName(to, oneYear ? from : '')}`,
    (from: string, to: string, oneYear: boolean) => `${dayName(from, oneYear ? from : '')} – ${dayName(to, '')}`,
  ),
  stamp: both((day: string, time: string) => `${day} ${time}`, (day: string, time: string) => `${day}, ${time}`),
});

const RUNNING: Record<Op, () => string> = { backup: () => t.runBackup, export: () => t.runExport, inspect: () => t.runInspect, restore: () => t.runRestore };
const DONE: Partial<Record<Op, () => string>> = { backup: () => t.doneBackup, export: () => t.doneExport, restore: () => t.doneRestore };
const FAILED: Record<Op, () => (why: string) => string> = { backup: () => t.failBackup, export: () => t.failExport, inspect: () => t.failInspect, restore: () => t.failRestore };
const WHY: Record<string, () => string> = {
  foreign: () => t.foreign, damaged: () => t.damaged, newer: () => t.newer, too_large: () => t.tooLarge,
  disk_full: () => t.diskFull, locked: () => t.locked, inside: () => t.inside, bad_path: () => t.badPath, missing: () => t.missing,
  current_damaged: () => t.currentDamaged, current_newer: () => t.currentNewer, current_settings: () => t.currentSettings, current_unsaved: () => t.currentUnsaved,
  expired: () => t.expired, unfinished: () => t.unfinished, canceled: () => t.canceled,
  busy: () => t.busy, unavailable: () => t.unavailable, not_closed: () => t.unavailable, disconnected: () => t.disconnected,
};
const failure = (op: Op, code: string) => FAILED[op]()(WHY[code]?.() ?? t.io);
const POLL = 300;

const fullDay = (date: string) => dayName(date, '');
const span = (from: string, to: string) => (from === to ? fullDay(from) : t.span(from, to, from.slice(0, 4) === to.slice(0, 4)));

/** An RFC 3339 instant on the clock it was written with: the background's zone. */
function stamp(instant: string): string {
  const at = parseInstant(instant);
  return at ? t.stamp(fullDay(at.date), `${pad(Math.floor(at.wall / 3600))}:${pad(Math.floor(at.wall / 60) % 60)}`) : '';
}

export function createData(deps: DataDeps): DataSection {
  let job: Job | null = null, failed: { op: Op; code: string } | null = null;
  /** The job whose progress and end are told here, and the last one acted on. */
  let mine = 0, handled = 0;
  let asking = false, shown = false, allowed = false, timer = 0, life = 0;
  let dialog: HTMLDialogElement | null = null;
  let zone = '';
  /** The button that started the job, to have the keyboard back after it. */
  let opener: HTMLButtonElement | null = null;

  const running = () => asking || job?.state === 'running';

  // ---------- the section ----------
  const button = (op: string, label: string, act: () => void) => {
    const b = h('button', { class: 'btn', type: 'button', 'data-fk': `data:${op}` }, label);
    b.addEventListener('click', act);
    return b;
  };
  /** One of the three of the row: a picture and a word. */
  const rowButton = (op: string, art: IconName, act: () => void) => {
    const b = button(op, '', act), name = h('span', null);
    b.replaceChildren(icon(art), name);
    return { b, name };
  };
  const three = [
    rowButton('backup', 'download', () => void start('backup', (ref) => deps.transport.backup!(ref))),
    rowButton('restore', 'restore', () => choose()),
    rowButton('export', 'table', () => askExport()),
  ] as const;
  const [backup, restore, csv] = [three[0].b, three[1].b, three[2].b];
  const choose = () => void start('inspect', (ref) => deps.transport.chooseBackup!(ref));
  const over = button('rescue', '', choose);
  /** Where the job's course and end are told: in 设置, and under the other button. */
  const told = () => {
    const say = h('span', null), mark = h('span', { class: 'data-mark' }), bar = h('progress', null);
    const line = h('p', { class: 'data-say', role: 'status', 'aria-live': 'polite' }, mark, say);
    const paint = (text: string, bad: boolean, progress: boolean, of?: [done: number, total: number]) => {
      if (say.textContent !== text) say.textContent = text;
      if (bad !== mark.hasChildNodes()) mark.replaceChildren(...(bad ? [icon('warn')] : []));
      line.classList.toggle('bad', bad);
      line.hidden = !text;
      bar.hidden = !progress;
      if (of) { bar.max = of[1]; bar.value = of[0]; } else bar.removeAttribute('value');
    };
    return { line, bar, paint };
  };
  const here = told(), there = told();
  const below = h('div', { class: 'rescue' }, there.line, there.bar);
  const title = h('h2', { id: 'data-h' }), keeping = h('span', { id: 'data-row' });
  const el = h('section', { class: 'group data', 'aria-labelledby': 'data-h' },
    title,
    h('div', { class: 'pane' }, keeping, h('div', { class: 'jobs', role: 'group', 'aria-labelledby': 'data-row' }, three.map((x) => x.b))),
    h('div', { class: 'data-state' }, here.line, here.bar));

  /** The section is built once; its words follow the language. */
  function label(): void {
    title.textContent = t.data;
    keeping.textContent = t.keeping;
    [t.backup, t.restore, t.table].forEach((name, i) => { three[i]!.name.textContent = name; });
    csv.setAttribute('aria-label', t.tableName);
    over.textContent = t.rescue;
    for (const { bar } of [here, there]) bar.setAttribute('aria-label', t.progress);
  }

  function draw(): void {
    for (const b of [backup, restore, csv, over]) b.disabled = !allowed || running();
    // A disabled button gives the keyboard up; it gets it back when it can be pressed again.
    if (opener && !running() && allowed && opener.isConnected) {
      if (!document.activeElement || document.activeElement === document.body) opener.focus({ preventScroll: true });
      opener = null;
    }
    let text = '', bad = false, progress = false, of: [number, number] | undefined;
    const at = job && job.job === mine && job.op ? job : null;
    if (failed) { text = failure(failed.op, failed.code); bad = true; }
    else if (at?.state === 'running') {
      text = RUNNING[at.op!]() + (at.op === 'export' && at.total ? t.exportDays(at.done ?? 0, at.total) : '');
      progress = true;
      if (at.op === 'export' && at.total) of = [at.done ?? 0, at.total];
    } else if (at?.state === 'done') text = at.op === 'restore' && at.aside ? t.doneAside : DONE[at.op!]?.() ?? '';
    // A restore that has to ask first has not failed: the question says it.
    else if (at?.state === 'failed' && !(at.op === 'restore' && at.code === 'current_damaged')) {
      text = failure(at.op!, at.code ?? '') + (at.op === 'restore' && at.code !== 'unfinished' ? t.unchanged : '');
      bad = true;
    }
    here.paint(text, bad, progress, of);
    there.paint(text, bad, progress, of);
  }

  // ---------- jobs ----------
  async function start(op: Op, ask: (ref: Ref) => Promise<unknown>): Promise<void> {
    const ref = deps.ref(), now = life;
    if (!ref || running()) return;
    opener = op === 'backup' ? backup : op === 'export' ? csv : over.isConnected ? over : restore;
    asking = true;
    failed = null;
    mine = 0;
    draw();
    try {
      const answer = await ask(ref) as Job | null;
      if (now !== life) return;
      asking = false;
      // Null: nothing was picked in the dialog.
      if (answer) { job = answer; mine = answer.job; }
    } catch (e) {
      if (now !== life) return;
      asking = false;
      failed = { op, code: e instanceof HostError ? e.code : 'io' };
    }
    follow();
    // Another job may be the reason; show it.
    if (failed?.code === 'busy') void poll();
  }

  /** Waits for a running job, and acts once on the end of one started here. */
  function follow(): void {
    clearTimeout(timer);
    draw();
    if (job?.state === 'running') { timer = window.setTimeout(() => void poll(), POLL); return; }
    if (!job || job.job !== mine || handled === mine) return;
    const onScreen = shown || over.isConnected;
    // The data turned out to be unreadable: ask again, saying so.
    if (job.op === 'restore' && job.state === 'failed' && job.code === 'current_damaged') {
      handled = mine;
      if (onScreen) askRestore(job);
      return;
    }
    if (job.state !== 'done') return;
    handled = mine;
    if (job.op === 'inspect' && onScreen) askRestore(job);
    if (job.op === 'restore') deps.restored();
  }

  async function poll(): Promise<void> {
    clearTimeout(timer);
    const now = life;
    let next: Job;
    try {
      next = await deps.call('data.status', {}) as Job;
    } catch {
      if (now === life && job?.state === 'running') timer = window.setTimeout(() => void poll(), 1000);
      return;
    }
    if (now !== life) return;
    job = next;
    zone = next.zone ?? zone;
    // One that was started before this page was there.
    if (next.state === 'running') { mine = next.job; failed = null; }
    follow();
  }

  // ---------- dialogs ----------
  function close(): void {
    const box = dialog;
    dialog = null;
    box?.close();
    box?.remove();
  }
  function open(kind: string, title: string, ...inside: Child[]): void {
    close();
    const box = dialog = h('dialog', { class: `ask ${kind}`, 'aria-labelledby': 'data-ask' }, h('h2', { id: 'data-ask' }, title), inside);
    // Escape, too, puts it away without doing anything.
    box.addEventListener('close', () => { box.remove(); if (dialog === box) dialog = null; });
    deps.root.append(box);
    box.showModal();
  }
  function acts(go: string, done: () => void): [HTMLElement, HTMLButtonElement] {
    const cancel = button('cancel', t.cancel, close), ok = button('go', go, () => { close(); done(); });
    ok.classList.add('solid');
    return [h('div', { class: 'acts' }, cancel, ok), cancel];
  }

  function askRestore(at: Job): void {
    let go = false;
    const [foot, cancel] = acts(t.replace, () => {
      go = true;
      void start('restore', () => deps.call('data.restore', { token: at.token }));
    });
    open('restore', t.replaceAsk,
      h('dl', null, h('dt', null, t.made), h('dd', null, stamp(at.created ?? '')), h('dt', null, t.records), h('dd', null, at.from && at.to ? span(at.from, at.to) : t.noRecords)),
      h('p', null, at.unreadable ? t.asideFirst : t.backedFirst), foot);
    // Put away any other way than by 替换, the backup is not kept ready.
    dialog!.addEventListener('close', () => { if (!go) void deps.call('data.discard', { token: at.token }).catch(() => {}); });
    cancel.focus();
  }

  function askExport(): void {
    if (running()) return;
    const today = deps.today(), first = deps.first(), start0 = first && first < today ? first : today;
    let kind: ExportAsk['kind'] = 'intervals', preset = '30', from = addDays(today, -29), to = today;

    const choices = <T extends string>(label: string, list: [T, string][], is: () => T, pick: (id: T) => void) => {
      const box = h('div', { class: 'seg solid', role: 'group', 'aria-label': label }, list.map(([id, name]) => h('button', { type: 'button', 'data-id': id, 'data-fk': `data:${id}` }, name)));
      const press = () => { for (const b of box.children) b.setAttribute('aria-pressed', String((b as HTMLElement).dataset.id === is())); };
      box.addEventListener('click', (e) => {
        const id = (e.target as Element).closest<HTMLElement>('button')?.dataset.id as T | undefined;
        if (id === undefined) return;
        pick(id);
        press();
      });
      press();
      return box;
    };
    const range = (): [string, string] => (preset === 'all' ? [start0, today] : preset === 'year' ? [`${today.slice(0, 4)}-01-01`, today]
      : preset === 'custom' ? [from, to] : [addDays(today, 1 - Number(preset)), today]);

    const said = h('p', { class: 'data-range', role: 'status' }), days = h('div', null);
    const paint = () => {
      said.textContent = span(...range());
      days.hidden = preset !== 'custom';
    };

    const [foot] = acts(t.export, () => {
      const [a, b] = range();
      void start('export', (ref) => deps.transport.exportCSV!({ kind, from: a, to: b }, ref));
    });
    open('export', t.csvTitle,
      choices<ExportAsk['kind']>(t.content, [['intervals', t.intervals], ['daily', t.daily]], () => kind, (id) => { kind = id; }),
      choices<string>(t.dates, [['7', t.last7], ['30', t.last30], ['year', t.thisYear], ['all', t.all], ['custom', t.custom]], () => preset, (id) => {
        if (id === 'custom' && preset !== 'custom') {
          // The calendar offers no day before the first recorded one.
          const [a, b] = range(), cal = calendar({ from: a, to: b, first: start0, today, changed: (x, y) => { [from, to] = [x, y]; paint(); } });
          [from, to] = cal.range;
          days.replaceChildren(cal.el);
        }
        preset = id;
        paint();
      }),
      days, said, zone ? h('p', { class: 'note' }, t.zone(zone)) : null, foot);
    paint();
  }

  label();
  draw();
  onLanguage(() => { label(); draw(); });
  return {
    el,
    rescue: { button: over, below },
    busy: running,
    arrive() { if (job?.state === 'done') mine = 0; },
    enter() {
      shown = true;
      void poll();
    },
    allow(yes) { allowed = yes; draw(); },
    leave() {
      shown = false;
      close();
      failed = null;
      // What has ended has been seen; an unanswered question is not asked later.
      if (job?.state !== 'running') mine = 0;
      else if (job.op === 'inspect') handled = job.job;
      draw();
    },
    reset() {
      life++;
      clearTimeout(timer);
      job = failed = opener = null;
      mine = handled = 0;
      asking = shown = false;
      close();
      draw();
    },
  };
}
