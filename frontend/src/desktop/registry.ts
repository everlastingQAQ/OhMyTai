// The host's application rules and preferences: one copy for every page. It
// is dropped before any read or write starts and only comes back from a read
// that is checked and at least as new as the last accepted write, so nothing
// old is ever shown. A write whose answer got lost is never sent again.

import { both, words } from '../i18n/words.ts';
import { catalogScope, preferences, revision, type CatalogScope, type Patch, type Preferences } from './catalog.ts';
import { ConsentTextVersion, HostError, type Desktop } from './host.ts';

export type Step = 'read' | 'save' | 'grant' | 'ready' | 'error';

const t = words({
  conflict: both('设置刚刚变了，核对一下现在的范围再试。', 'The settings just changed. Check what’s recorded and try again.'),
  noApps: both('先选好要记录的应用。', 'Pick the apps to record first.'),
  invalid: both('这样改不行，检查一下名字和应用范围。', 'That change isn’t allowed. Check the names and what’s recorded.'),
  storage: both('没能保存设置，过一会儿再试。', 'Couldn’t save the settings. Try again later.'),
  unavailable: both('现在改不了设置，过一会儿再试。', 'Settings can’t be changed now. Try again later.'),
  timeout: both('不确定有没有改成，核对一下现在的设置。', 'Not sure the change was made. Check the current settings.'),
  busy: both('后台正忙，过一会儿再试。', 'OhMyTai is busy. Try again later.'),
  unmade: both('没有改成，核对一下现在的设置。', 'The change wasn’t made. Check the current settings.'),
  unread: both('改好了，但没读到现在的设置。', 'Changed, but the current settings couldn’t be loaded.'),
});

/** Why a write did not go through, or could not be confirmed. */
const WHY: Record<string, () => string> = {
  conflict: () => t.conflict,
  no_apps: () => t.noApps,
  invalid: () => t.invalid,
  storage: () => t.storage,
  unavailable: () => t.unavailable,
  timeout: () => t.timeout,
  busy: () => t.busy,
};
const why = (e: unknown) => (e instanceof HostError && WHY[e.code]?.()) || t.unmade;

export class Registry {
  step: Step = 'read';
  prefs: Preferences | null = null;
  scope: CatalogScope | null = null;
  /** From sending a change until its result was read back. */
  saving = false;
  private readonly host: Desktop;
  private readonly listeners = new Set<() => void>();
  private seq = 0;
  /** Something was asked for and is not answered yet. */
  private asked = false;
  /** No copy older than this revision is accepted. */
  private floor = 0;

  constructor(host: Desktop) { this.host = host; }

  listen(cb: () => void): () => void {
    this.listeners.add(cb);
    return () => this.listeners.delete(cb);
  }

  private turn(step: Step, prefs: Preferences | null = null): void {
    this.step = step;
    this.asked = step !== 'ready' && step !== 'error';
    this.saving = step === 'save' || (this.saving && step === 'read');
    this.prefs = prefs;
    this.scope = prefs && catalogScope(prefs);
    for (const l of [...this.listeners]) l();
  }

  private live(id: number): boolean { return id === this.seq && this.host.ready && !this.host.signal?.aborted; }

  /** Forget everything, e.g. with the connection it came from. */
  reset(): void {
    this.seq++;
    this.floor = 0;
    this.saving = false;
    this.turn('read');
    this.asked = false;
  }

  /** Reads the settings unless they are there or on their way. */
  ensure(): void { if (this.step !== 'ready' && !this.asked) void this.load(); }

  load(): Promise<void> {
    return this.read(++this.seq, this.prefs?.rev ?? 0, !this.prefs);
  }

  private async read(id: number, min: number, fence: boolean): Promise<void> {
    this.turn('read');
    try {
      // After anything that may have been committed, the status says how new
      // the copy has to be, even when its event was merged into another.
      if (fence) await this.host.refreshStatus();
      for (;;) {
        if (!this.live(id)) return;
        const known = this.host.status?.settingsRev ?? 0, raw = await this.host.call('settings.get');
        if (!this.live(id)) return;
        const s = this.host.status;
        if (!s || !Number.isSafeInteger(s.settingsRev) || s.settingsRev < 1) throw new Error('Missing settings revision');
        const p = preferences(raw, Math.max(min, this.floor, known));
        this.floor = p.rev;
        // Something else changed while this was on its way: once more.
        if (p.rev < s.settingsRev) continue;
        if (p.granted !== s.consent || (p.rev === s.settingsRev && (p.paused !== s.paused || p.apps.length !== s.apps))) throw new Error('Inconsistent settings');
        this.turn('ready', p);
        return;
      }
    } catch {
      if (this.live(id)) this.turn('error');
    }
  }

  /** Waits for what is just being read or saved. False: with another connection it no longer matters. */
  private async settled(): Promise<boolean> {
    const life = this.host.signal;
    while (this.asked && !life?.aborted) await new Promise<void>((done) => { const off = this.listen(() => { off(); done(); }); });
    return life === this.host.signal && !life?.aborted;
  }

  /** Null: done. Text: why not, or that it is not known. Undefined: a newer step or connection took over. */
  async save(patch: Patch): Promise<string | null | undefined> {
    // Whoever filled in a form does not know that the settings are being read again right now.
    if (this.asked && !(await this.settled())) return undefined;
    const rev = this.prefs?.rev;
    if (this.step !== 'ready' || !rev) return undefined;
    const id = ++this.seq;
    let min = rev, failed: string | null = null;
    this.turn('save');
    try {
      const answer = await this.host.call('settings.update', { rev, patch });
      if (!this.live(id)) return undefined;
      this.floor = min = revision(answer, rev + 1);
    } catch (e) {
      if (!this.live(id)) return undefined;
      failed = why(e);
    }
    await this.read(id, min, true);
    if (!this.live(id)) return undefined;
    return failed ?? (this.step === 'ready' ? null : t.unread);
  }

  /** The user agreed to what this copy shows. */
  async grant(): Promise<string | null | undefined> {
    const rev = this.prefs?.rev;
    if (this.step !== 'ready' || !rev) return undefined;
    const id = ++this.seq;
    let failed: string | null = null;
    this.turn('grant');
    try {
      const s = await this.host.refreshStatus();
      if (!this.live(id)) return undefined;
      if (!s || s.phase !== 'consent_needed' || s.settingsRev !== rev) throw new HostError({ code: 'conflict' });
      await this.host.call('consent.grant', { statusRev: s.statusRev, textVersion: ConsentTextVersion });
    } catch (e) { failed = why(e); }
    if (!this.live(id)) return undefined;
    await this.read(id, 0, true);
    return this.live(id) ? failed : undefined;
  }

  /** A status arrived: when the host has moved on, so must this copy. */
  follow(): void {
    const s = this.host.status, p = this.prefs;
    if (this.step === 'ready' && p && s && (s.settingsRev > p.rev || s.paused !== p.paused || s.apps !== p.apps.length)) void this.load();
  }
}
